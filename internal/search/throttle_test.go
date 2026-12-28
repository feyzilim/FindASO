package search

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"findaso/internal/apple"
	"findaso/internal/archive"
)

func TestShortRetryAfterDoesNotWakeJobBeforeSharedCooldown(t *testing.T) {
	p := database(t)
	ctx := t.Context()
	const message = "synthetic rate limit"
	svc, err := New(p, fetchFunc(func(context.Context, apple.Query) (apple.Response, error) {
		return apple.Response{Status: 429, RetryAfter: 5 * time.Second, RetryAfterHeader: "5", Body: []byte(message)}, nil
	}))
	check(t, err)
	first, err := svc.Start(ctx, query, Options{})
	check(t, err)
	delay, err := svc.fetch(ctx, first.RunID)
	check(t, err)
	if delay < time.Minute {
		t.Fatalf("early retry after %s", delay)
	}
	var attempt int64
	var aligned bool
	check(t, p.QueryRow(ctx, `SELECT a.id,r.retry_at>=b.next_at
        FROM search_runs r JOIN http_attempts a ON a.run_id=r.id CROSS JOIN apple_budget b
        WHERE r.id=$1 AND b.id=1`, first.RunID).Scan(&attempt, &aligned))
	if !aligned {
		t.Fatal("retry scheduled before shared cooldown")
	}
	saved, err := archive.Load(ctx, p, attempt)
	check(t, err)
	if saved.Status != 429 || saved.RetryAfterHeader != "5" || string(saved.Body) != message {
		t.Fatal("429 details lost")
	}
	var out bytes.Buffer
	check(t, History(ctx, p, &out, first.WatchID, 1))
	var history struct {
		Runs []struct {
			RetryAt  *time.Time `json:"retry_at"`
			Attempts []struct {
				Header string `json:"retry_after"`
			}
		}
	}
	check(t, json.Unmarshal(out.Bytes(), &history))
	if len(history.Runs) != 1 || history.Runs[0].RetryAt == nil || len(history.Runs[0].Attempts) != 1 || history.Runs[0].Attempts[0].Header != "5" {
		t.Fatal(out.String())
	}
	out.Reset()
	check(t, Status(ctx, p, &out))
	var state struct {
		Wait  int        `json:"apple_wait_seconds"`
		Last  *time.Time `json:"apple_last_429_at"`
		Count int        `json:"http_429_24h"`
		RPM   int        `json:"apple_requests_per_minute"`
		Gap   float64    `json:"apple_request_interval_seconds"`
	}
	check(t, json.Unmarshal(out.Bytes(), &state))
	if state.Wait <= 0 || state.Last == nil || state.Count != 1 || state.RPM != 20 || state.Gap != 3 {
		t.Fatal(out.String())
	}
	// A new worker uses the same PostgreSQL gate. The nil fetcher would
	// cause an immediate test failure if it attempted a network request.
	restart, err := New(p, nil)
	check(t, err)
	q := query
	q.Country = "US"
	second, err := restart.Start(ctx, q, Options{})
	check(t, err)
	wait, err := restart.fetch(ctx, second.RunID)
	check(t, err)
	if wait <= 0 {
		t.Fatal("cooldown lost on restart")
	}
}

// Opt in to a wall-clock River run. The provider is in memory and both
// measurements use the real PostgreSQL clock, queue and rate gate.
func TestRiverResumesAfterRealCooldown(t *testing.T) {
	if os.Getenv("FINDASO_TEST_REAL_WAIT") != "1" {
		t.Skip("opt in to a one-minute wall-clock run")
	}
	pool := database(t)
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Second)
	defer cancel()
	var calls atomic.Int32
	started := make(chan time.Time, 3)
	svc, err := New(pool, fetchFunc(func(_ context.Context, q apple.Query) (apple.Response, error) {
		idx := calls.Add(1)
		if idx <= 3 {
			started <- time.Now()
		}
		if idx == 1 {
			return apple.Response{Status: 429, RetryAfterHeader: "60", RetryAfter: time.Minute, Body: []byte("local quota")}, nil
		}
		return apple.Response{Status: 200, Body: []byte(page)}, nil
	}))
	check(t, err)
	first, err := svc.Start(ctx, query, Options{})
	check(t, err)
	other := query
	other.Country = "US"
	second, err := svc.Start(ctx, other, Options{})
	check(t, err)
	stopped := make(chan error, 1)
	go func() { stopped <- svc.Run(ctx) }()
	defer func() { cancel(); check(t, <-stopped) }()
	for _, id := range []int64{first.RunID, second.RunID} {
		state, err := svc.Wait(ctx, id)
		check(t, err)
		if state != "done" {
			t.Fatal(state)
		}
	}
	if calls.Load() != 3 || len(started) != 3 {
		t.Fatalf("got %d attempts, expected 3", calls.Load())
	}
	a, b, c := <-started, <-started, <-started
	var errors, success, ranks int
	check(t, pool.QueryRow(ctx, `SELECT count(*) FILTER(WHERE status=429),count(*) FILTER(WHERE status=200),
        (SELECT count(*) FROM search_results) FROM http_responses`).Scan(&errors, &success, &ranks))
	if b.Sub(a) < time.Minute || c.Sub(b) < apple.RequestInterval-100*time.Millisecond || errors != 1 || success != 2 || ranks != 4 {
		t.Fatalf("unexpected waits %v, %v or archive %d/%d/%d", b.Sub(a), c.Sub(b), errors, success, ranks)
	}
	t.Logf("simulated HTTP 429: shared wait %v, next gap %v, archived %d failures / %d successes, %d ranks", b.Sub(a), c.Sub(b), errors, success, ranks)
}

func TestConcurrentWorkersShareThreeSecondSlot(t *testing.T) {
	ctx := t.Context()
	p := database(t)
	var start time.Time
	var group sync.WaitGroup
	ready := make(chan struct{})
	var allowed atomic.Int32
	for i := range 8 {
		svc, err := New(p, nil)
		check(t, err)
		q := query
		q.Term = fmt.Sprintf("concurrent %d", i)
		ticket, err := svc.Start(ctx, q, Options{})
		check(t, err)
		group.Go(func() {
			<-ready
			req, delay, err := svc.begin(ctx, ticket.RunID)
			if err != nil {
				t.Error(err)
				return
			}
			if req.id != 0 {
				allowed.Add(1)
			} else if delay <= 0 {
				t.Error("neither reserved nor delayed")
			}
		})
	}
	check(t, p.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&start))
	close(ready)
	group.Wait()
	var valid bool
	check(t, p.QueryRow(ctx, `SELECT next_at BETWEEN $1::timestamptz+interval '3 seconds'
        AND clock_timestamp()+interval '3 seconds' FROM apple_budget WHERE id=1`, start).Scan(&valid))
	if !valid || allowed.Load() != 1 {
		t.Fatalf("3s deadline=%t, admitted %d workers", valid, allowed.Load())
	}
}

// Run 20 distinct measurements and one retry through River, without any
// external network access or changes to the PostgreSQL clock.
func TestRiverTwentyPerMinute(t *testing.T) {
	if os.Getenv("FINDASO_TEST_REAL_WAIT") != "1" {
		t.Skip("opt in to a one-minute wall-clock run")
	}
	p := database(t)
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Second)
	defer cancel()
	var calls atomic.Int32
	svc, err := New(p, fetchFunc(func(context.Context, apple.Query) (apple.Response, error) {
		if calls.Add(1) == 1 {
			return apple.Response{Status: 500}, nil
		}
		return apple.Response{Status: 200, Body: []byte(page)}, nil
	}))
	check(t, err)
	var ids []int64
	for i := range 20 {
		q := query
		q.Term = fmt.Sprintf("local rate test %d", i)
		ticket, err := svc.Start(ctx, q, Options{})
		check(t, err)
		ids = append(ids, ticket.RunID)
	}
	done := make(chan error, 1)
	go func() { done <- svc.Run(ctx) }()
	defer func() { cancel(); check(t, <-done) }()
	for _, id := range ids {
		state, err := svc.Wait(ctx, id)
		check(t, err)
		if state != "done" {
			t.Fatal(id, state)
		}
	}
	var inMinute int
	var elapsed float64
	check(t, p.QueryRow(ctx, `SELECT count(*) FILTER (WHERE started_at<first_at+interval '60 seconds'),
        extract(epoch FROM max(started_at)-min(started_at))::float8
        FROM (SELECT started_at,min(started_at) OVER () AS first_at FROM http_attempts) a`).Scan(&inMinute, &elapsed))
	t.Logf("20 completed runs, %d attempts including retry, first 60s: %d, first to last: %.3fs", calls.Load(), inMinute, elapsed)
	if calls.Load() != 21 || inMinute != 20 || elapsed < 60 {
		t.Fatal("unexpected shared rate")
	}
}
