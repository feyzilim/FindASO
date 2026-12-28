package archive

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"time"

	"github.com/riverqueue/river"

	"findaso/internal/apple"
)

// River detaches running jobs from the start context during a soft stop.
// Keep its stop signal so a queued job or a short quota wait cannot start
// another request while already admitted requests finish and are archived.
type drainKey struct{}

func WithDrainSignal(ctx context.Context) context.Context {
	return context.WithValue(ctx, drainKey{}, ctx.Done())
}

func Draining(ctx context.Context) <-chan struct{} {
	done, _ := ctx.Value(drainKey{}).(<-chan struct{})
	return done
}

// ErrDraining rolls back an uncommitted request and its quota reservation.
var ErrDraining = errors.New("request admission stopped during shutdown")

// Check after the INSERT, which may itself have waited on a database lock.
// An already committed attempt still owns its response and must save it.
func checkAttempt(ctx context.Context, id int64, err error) (int64, error) {
	if err != nil {
		return 0, err
	}
	select {
	case <-Draining(ctx):
		return 0, ErrDraining
	default:
		return id, nil
	}
}

// WorkFetch guards disk space on each attempt, including short waits.
func WorkFetch(ctx context.Context, runID int64, fetch func(context.Context, int64) (time.Duration, error)) error {
	stopping := Draining(ctx)
	for waited := false; ; waited = true {
		select {
		case <-stopping:
			return river.JobSnooze(time.Second)
		default:
		}
		if path := os.Getenv("FINDASO_DISK_REPORT"); path != "" {
			if _, err := FreeMiB(path); err != nil {
				slog.Error("Apple requests paused", "error", err)
				return river.JobSnooze(time.Minute)
			}
		}
		delay, err := fetch(ctx, runID)
		if errors.Is(err, apple.ErrYield) || errors.Is(err, ErrDraining) {
			return river.JobSnooze(time.Second)
		}
		if err != nil || delay <= 0 {
			return err
		}
		// Wait at most one short interval outside the transaction, then
		// recheck the DB gate. Leave cooldowns and longer retries to River.
		if waited || delay > apple.RequestInterval+time.Millisecond {
			return river.JobSnooze(delay)
		}
		select {
		case <-stopping:
			return river.JobSnooze(delay)
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
	}
}
