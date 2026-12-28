// Package archive preserves each physical request and its original response
// independently of whether the response can be parsed.
package archive

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

type Response struct {
	Status                        int // Zero if no HTTP status was received.
	ContentType                   string
	CacheControl, ContentLanguage string
	RetryAfterHeader              string
	FreshUntil                    *time.Time
	Body                          []byte
	ErrorMessage                  string
	ReceivedAt                    time.Time
}

// Begin records the attempt. The caller commits before starting the network request.
func Begin(ctx context.Context, tx pgx.Tx, runID int64, url string) (int64, error) {
	var id int64
	err := tx.QueryRow(ctx, `
		INSERT INTO http_attempts (run_id, url) VALUES ($1, $2) RETURNING id`,
		runID, url).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("record attempt for run %d: %w", runID, err)
	}
	return checkAttempt(ctx, id, nil)
}

// BeginLookup keeps the physical attempt in the same archive as Search, with
// a distinct parent key even when the two run sequences have matching IDs.
func BeginLookup(ctx context.Context, tx pgx.Tx, runID int64, url string) (int64, error) {
	var id int64
	err := tx.QueryRow(ctx, `
		INSERT INTO http_attempts (lookup_run_id, url) VALUES ($1, $2) RETURNING id`,
		runID, url).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("record attempt for lookup %d: %w", runID, err)
	}
	return checkAttempt(ctx, id, nil)
}

// BeginFinder archives name previews separately from keyword measurements.
func BeginFinder(ctx context.Context, tx pgx.Tx, requestID int64, url string) (int64, error) {
	var id int64
	err := tx.QueryRow(ctx, "INSERT INTO http_attempts(finder_id,url) VALUES ($1,$2) RETURNING id", requestID, url).Scan(&id)
	return checkAttempt(ctx, id, err)
}

func BeginSubtitle(ctx context.Context, tx pgx.Tx, requestID int64, url string) (int64, error) {
	var id int64
	err := tx.QueryRow(ctx, "INSERT INTO http_attempts(subtitle_id,url) VALUES ($1,$2) RETURNING id", requestID, url).Scan(&id)
	return checkAttempt(ctx, id, err)
}

// BeginAds records only the fixed endpoint. Request credentials never enter the archive.
func BeginAds(ctx context.Context, tx pgx.Tx, runID int64, url string) (int64, error) {
	var id int64
	err := tx.QueryRow(ctx, "INSERT INTO http_attempts (ads_run_id,url) VALUES ($1,$2) RETURNING id", runID, url).Scan(&id)
	return checkAttempt(ctx, id, err)
}

// Save shares the caller's transaction with the follow-up job.
func Save(ctx context.Context, tx pgx.Tx, attemptID int64, response Response) error {
	if response.ReceivedAt.IsZero() {
		response.ReceivedAt = time.Now().UTC()
	}
	compressed, err := compress(response.Body)
	if err != nil {
		return fmt.Errorf("compress response %d: %w", attemptID, err)
	}
	sum := sha256.Sum256(response.Body)
	_, err = tx.Exec(ctx, `
		INSERT INTO http_responses
		    (attempt_id, received_at, status, content_type, body_gzip, body_sha256, error_message,cache_control,content_language,fresh_until,retry_after)
		VALUES ($1, $2, $3, $4, $5, $6, $7,nullif($8,''),nullif($9,''),$10,nullif($11,''))`,
		attemptID, response.ReceivedAt, response.Status, metadata(response.ContentType),
		compressed, sum[:], metadata(response.ErrorMessage), metadata(response.CacheControl), metadata(response.ContentLanguage), response.FreshUntil, metadata(response.RetryAfterHeader))
	if err != nil {
		return fmt.Errorf("save response %d: %w", attemptID, err)
	}
	return nil
}

// PostgreSQL text rejects NUL and non-UTF-8. Do not apply this to the body.
func metadata(value string) string {
	return strings.ReplaceAll(strings.ToValidUTF8(value, "�"), "\x00", "�")
}

type Querier interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

// Load returns the original bytes only after verifying both gzip and SHA-256.
func Load(ctx context.Context, q Querier, attemptID int64) (Response, error) {
	var r Response
	var compressed, sum []byte
	err := q.QueryRow(ctx, `
		SELECT received_at, status, content_type, body_gzip, body_sha256, error_message,coalesce(cache_control,''),coalesce(content_language,''),fresh_until,coalesce(retry_after,'')
		FROM http_responses WHERE attempt_id = $1`, attemptID).
		Scan(&r.ReceivedAt, &r.Status, &r.ContentType, &compressed, &sum, &r.ErrorMessage, &r.CacheControl, &r.ContentLanguage, &r.FreshUntil, &r.RetryAfterHeader)
	if err != nil {
		return Response{}, fmt.Errorf("load response %d: %w", attemptID, err)
	}
	r.Body, err = decompress(compressed, sum)
	if err != nil {
		return Response{}, fmt.Errorf("verify response %d: %w", attemptID, err)
	}
	return r, nil
}

func compress(body []byte) ([]byte, error) {
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	if _, err := w.Write(body); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func decompress(compressed, expectedSum []byte) ([]byte, error) {
	r, err := gzip.NewReader(bytes.NewReader(compressed))
	if err != nil {
		return nil, err
	}
	defer r.Close()
	body, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(body)
	if !bytes.Equal(sum[:], expectedSum) {
		return nil, errors.New("SHA-256 mismatch")
	}
	return body, nil
}
