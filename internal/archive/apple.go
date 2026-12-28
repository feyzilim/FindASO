package archive

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"

	"findaso/internal/apple"
)

// MaxAppleAttempts counts physical requests, including attempts interrupted
// before the response was saved. Retrying a database commit uses no quota.
const MaxAppleAttempts = 5

// PersistApple retries only the save transaction, always with the original
// body and receipt time. Give it a bounded chance to finish on worker shutdown.
func PersistApple(ctx context.Context, source string, runID, attemptID int64, resp apple.Response, fetchErr error,
	save func(context.Context, Response, bool, time.Duration) (time.Duration, error)) (time.Duration, error) {
	record := Response{
		ReceivedAt: time.Now().UTC(), Status: resp.Status, Body: resp.Body, ContentType: resp.ContentType,
		CacheControl: resp.CacheControl, ContentLanguage: resp.ContentLanguage,
		FreshUntil: resp.FreshUntil, RetryAfterHeader: resp.RetryAfterHeader,
	}
	transient := fetchErr != nil || resp.Status == 429 || resp.Status == 408 || resp.Status >= 500
	if fetchErr != nil {
		// Transport errors can contain the full URL and the user's search term.
		record.ErrorMessage = "network or response read failure"
		if errors.Is(fetchErr, context.DeadlineExceeded) {
			record.ErrorMessage = "request timed out"
		}
	} else if resp.Status != 200 {
		record.ErrorMessage = fmt.Sprintf("Apple HTTP %d", resp.Status)
	}

	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	for n := 1; ; n++ {
		wait, err := save(saveCtx, record, transient, resp.RetryAfter)
		if err == nil {
			slog.Info(source+" response archived", "run", runID, "attempt", attemptID, "status", resp.Status, "bytes", len(resp.Body), "retry_seconds", wait.Seconds())
			return wait, nil
		}
		if n == 3 {
			return 0, err
		}
		select {
		case <-saveCtx.Done():
			return 0, err
		case <-time.After(time.Duration(n) * 250 * time.Millisecond):
		}
	}
}

// SaveApple runs under the owning run's row lock, in the same transaction as
// the next job. A lost COMMIT acknowledgement must not extend the cooldown
// or enqueue a second job. A zero retry delay means no further HTTP attempt.
func SaveApple(ctx context.Context, tx pgx.Tx, attemptID int64, number int, rec Response,
	transient bool, serverDelay time.Duration) (inserted bool, retry time.Duration, err error) {
	var saved bool
	err = tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM http_responses WHERE attempt_id=$1)", attemptID).Scan(&saved)
	if err != nil || saved {
		return false, 0, err
	}
	if err := Save(ctx, tx, attemptID, rec); err != nil {
		return false, 0, err
	}
	delay := max(serverDelay, 5*time.Second<<uint(number-1))
	if rec.Status == 429 || (rec.Status == 503 && serverDelay > 0) {
		// Apply provider-wide cooldown even when this was the final attempt.
		delay = max(delay, time.Minute)
		if err := apple.Cooldown(ctx, tx, delay); err != nil {
			return false, 0, err
		}
	}
	if transient && number < MaxAppleAttempts {
		return true, delay, nil
	}
	return true, 0, nil
}
