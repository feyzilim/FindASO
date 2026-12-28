package search

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"findaso/internal/apple"
)

// Use the same cancellation signal as SIGTERM. Even if an Ads call takes
// longer than the Apple request, River must drain without a second fetch.
func TestDrainStopsIntakeBeforeSessionCompletes(t *testing.T) {
	p := database(t)
	deadline, finish := context.WithTimeout(t.Context(), 12*time.Second)
	defer finish()
	ctx, stop := context.WithCancel(deadline)
	defer stop()
	started, release := make(chan struct{}), make(chan struct{})
	adsStarted, releaseAds := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	s, err := New(p, fetchFunc(func(call context.Context, _ apple.Query) (apple.Response, error) {
		if calls.Add(1) == 1 {
			close(started)
			select {
			case <-release:
			case <-deadline.Done():
				return apple.Response{}, deadline.Err()
			}
		}
		return apple.Response{Body: []byte(page), Status: 200}, call.Err()
	}))
	check(t, err)
	client := &sessionClient{answer: func(q apple.KeywordQuery) (apple.AdsResponse, error) {
		close(adsStarted)
		select {
		case <-releaseAds:
			return keywordAnswer(33)(q)
		case <-deadline.Done():
			return apple.AdsResponse{}, deadline.Err()
		}
	}}
	s.AdsClient = client
	s.Ads.SetSessionKey([]byte("fixture-key-0123456789abcdef0123456789"))
	check(t, s.Ads.SaveSession(ctx, 42, testAdsCookie))
	for _, term := range []string{"cores", "selo"} {
		_, err = s.Start(ctx, apple.Query{Country: "BR", Term: term}, Options{})
		check(t, err)
	}
	tick := make(chan time.Time, 1)
	done := make(chan struct{})
	var runErr error
	go func() {
		defer close(done)
		runErr = s.run(ctx, tick)
	}()
	defer func() {
		stop()
		finish()
		select {
		case <-done:
			check(t, runErr)
		case <-time.After(5 * time.Second):
			t.Error("workers failed to exit")
		}
	}()
	wait := func(ch <-chan struct{}) {
		t.Helper()
		select {
		case <-ch:
		case <-deadline.Done():
			t.Fatal("timeout in service drain")
		}
	}
	wait(started)
	tick <- time.Now()
	wait(adsStarted)
	if h := s.WorkerStatus(); !h.Ready || h.RiverStarted == nil || h.LastSchedule == nil {
		t.Fatal(h)
	}
	stopped := s.jobs.Stopped()
	stop()
	close(release)
	wait(stopped)
	select {
	case <-done:
		t.Fatal("service exited while Ads response pending")
	default:
	}
	assertDB(t, p, "SELECT count(*)=1 AND bool_and(status=200 AND error_message='') FROM http_responses")
	assertDB(t, p, "SELECT count(*)=1 FROM search_runs WHERE state='queued'")
	assertDB(t, p, "SELECT count(*)=1 FROM river_job WHERE kind='search_fetch' AND state='available'")
	close(releaseAds)
	wait(done)
	if s.WorkerStatus().Ready {
		t.Fatal("ready after stop")
	}
	assertDB(t, p, "SELECT count(*)=2 AND bool_and(status=200 AND error_message='') FROM http_responses")
	assertDB(t, p, "SELECT count(*)=2 FROM http_attempts")
	if calls.Load() != 1 || client.calls() != 1 {
		t.Fatal("new call while draining")
	}
}

func TestWorkerFreshness(t *testing.T) {
	s := new(Service)
	now := time.Now()
	late := now.Add(-2 * time.Minute)
	if s.WorkerStatus().Ready {
		t.Fatal("ready before scheduler")
	}
	s.lastSchedule.Store(&now)
	if s.WorkerStatus().Ready {
		t.Fatal("ready before River")
	}
	s.riverStarted.Store(&now)
	if !s.WorkerStatus().Ready {
		t.Fatal("not ready")
	}
	s.lastSchedule.Store(&late)
	if s.WorkerStatus().Ready {
		t.Fatal("stale scheduler")
	}
}
