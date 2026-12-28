package archive

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/riverqueue/river"
)

func TestDrainStopsShortQuotaWait(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	job := context.WithoutCancel(WithDrainSignal(ctx))
	calls := 0
	for range 2 {
		err := WorkFetch(job, 1, func(context.Context, int64) (time.Duration, error) {
			calls++
			stop()
			return 50 * time.Millisecond, nil
		})
		var snooze *river.JobSnoozeError
		if !errors.As(err, &snooze) || calls != 1 {
			t.Fatalf("expected a deferred job, got %v with %d calls", err, calls)
		}
	}
}
