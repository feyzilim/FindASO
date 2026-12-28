package search

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"findaso/internal/apple"
	"findaso/internal/archive"
	"findaso/internal/jobs"
)

func TestCancelSearchPending(t *testing.T) {
	p, ctx := database(t), t.Context()
	s, err := New(p, testApple{fetchFunc: func(context.Context, apple.Query) (apple.Response, error) {
		return apple.Response{Status: 200, Body: []byte(page)}, nil
	}})
	check(t, err)
	tick, err := s.Start(ctx, query, Options{Every: MinInterval, Lookup: true})
	check(t, err)
	// A link to a different run must never cancel the wrong River job.
	_, err = p.Exec(ctx, `UPDATE river_job SET args='{"run_id":9999}' WHERE kind='search_fetch'`)
	check(t, err)
	if _, err = s.Cancel(ctx, tick.RunID); err == nil {
		t.Fatal("mismatched cancellation")
	}
	assertDB(t, p, "SELECT state='queued' AND cancelled_at IS NULL FROM search_runs")
	_, err = p.Exec(ctx, `UPDATE river_job SET args=jsonb_build_object('run_id',$1::bigint) WHERE kind='search_fetch'`, tick.RunID)
	check(t, err)
	_, err = p.Exec(ctx, "UPDATE search_watches SET next_at=now()-interval '1 second'")
	check(t, err)
	for range 2 {
		v, err := s.Cancel(ctx, tick.RunID)
		check(t, err)
		if v.State != "cancelled" || v.Kind != "search" || v.RunID != tick.RunID {
			t.Fatal(v)
		}
	}
	_, err = s.fetch(ctx, tick.RunID)
	check(t, err)
	check(t, s.Schedule(ctx))
	assertDB(t, p, "SELECT count(*)=0 FROM http_attempts")
	assertDB(t, p, `SELECT count(*)=1 AND bool_and(r.state='cancelled' AND j.state='cancelled' AND r.cancelled_at IS NOT NULL)
        FROM search_runs r JOIN river_job j ON j.id=r.job_id`)
	assertDB(t, p, "SELECT active AND auto_lookup AND next_at>now() FROM search_watches")
	if _, err = s.Retry(ctx, tick.RunID); err == nil {
		t.Fatal("retried cancelled job")
	}

	next, err := s.Refresh(ctx, tick.WatchID)
	check(t, err)
	if next.RunID == tick.RunID {
		t.Fatal("reused cancelled run")
	}
	_, err = s.fetch(ctx, next.RunID)
	check(t, err)
	var attempt int64
	check(t, p.QueryRow(ctx, "SELECT attempt_id FROM search_runs WHERE id=$1", next.RunID).Scan(&attempt))
	_, err = s.Cancel(ctx, next.RunID)
	check(t, err)
	_, err = s.process(ctx, next.RunID, liveSearch)
	check(t, err)
	if err = s.Process(ctx, next.RunID); err == nil {
		t.Fatal("replay revived a cancelled run")
	}
	assertDB(t, p, "SELECT count(*)=0 FROM lookup_runs")
	assertDB(t, p, "SELECT count(*)=0 FROM search_results")
	rec, err := archive.Load(ctx, p, attempt)
	check(t, err)
	if string(rec.Body) != page {
		t.Fatal("archive lost")
	}
}

func TestCancelRunningSearchIsRefused(t *testing.T) {
	p := database(t)
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	entered, release := make(chan struct{}), make(chan struct{})
	s, err := New(p, fetchFunc(func(ctx context.Context, _ apple.Query) (apple.Response, error) {
		close(entered)
		select {
		case <-release:
			return apple.Response{Status: 200, Body: []byte(page)}, nil
		case <-ctx.Done():
			return apple.Response{}, ctx.Err()
		}
	}))
	check(t, err)
	ticket, err := s.Start(ctx, query, Options{})
	check(t, err)
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx) }()
	end := sync.OnceFunc(func() { close(release) })
	defer func() { end(); cancel(); check(t, <-done) }()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if _, err = s.Cancel(ctx, ticket.RunID); err == nil {
		t.Fatal("cancelled a running fetch")
	}
	end()
	state, err := s.Wait(ctx, ticket.RunID)
	check(t, err)
	if state != "done" {
		t.Fatal(state)
	}
	if _, err = s.Cancel(ctx, ticket.RunID); err == nil {
		t.Fatal("cancelled a success")
	}
	if _, err = s.Retry(ctx, ticket.RunID); err == nil {
		t.Fatal("retried a success")
	}
	assertDB(t, p, "SELECT count(*)=2 FROM search_results")
}

func TestRetrySearchNetworkOnce(t *testing.T) {
	p, ctx := database(t), t.Context()
	var calls atomic.Int32
	s, err := New(p, testApple{fetchFunc: func(_ context.Context, q apple.Query) (apple.Response, error) {
		if calls.Add(1) == 1 {
			return apple.Response{Status: 400, Body: []byte("rejected")}, nil
		}
		if q.Country != "AT" || q.Locale != "en-GB" || q.Language != "en_gb" {
			t.Error(q)
		}
		return apple.Response{Status: 200, Body: []byte(page)}, nil
	}})
	check(t, err)
	original, err := s.Start(ctx, apple.Query{Term: "notes", Country: "AT", Locale: "en-GB"}, Options{Lookup: true})
	check(t, err)
	_, err = s.fetch(ctx, original.RunID)
	check(t, err)
	_, err = p.Exec(ctx, `DELETE FROM river_job; UPDATE apple_budget SET next_at=now()+interval '5 minutes'`)
	check(t, err)
	var wg sync.WaitGroup
	var created atomic.Int32
	for range 8 {
		wg.Go(func() {
			r, err := s.Retry(ctx, original.RunID)
			if err != nil || r.OriginalRunID != original.RunID || r.RunID == original.RunID || r.State != "queued" {
				t.Errorf("unexpected retry %+v %v", r, err)
			}
			if r.Action == "requeued" {
				created.Add(1)
			} else if r.Action != "existing" {
				t.Error(r.Action)
			}
		})
	}
	wg.Wait()
	if created.Load() != 1 {
		t.Fatal("duplicate network retry")
	}
	assertDB(t, p, `SELECT count(*)=1 AND bool_and(r.auto_lookup AND r.result_limit=200 AND r.language='en_gb'
        AND j.kind='search_fetch') FROM search_runs r JOIN river_job j ON j.id=r.job_id WHERE r.retry_of=$1`, original.RunID)
	var newID int64
	check(t, p.QueryRow(ctx, "SELECT id FROM search_runs WHERE retry_of=$1", original.RunID).Scan(&newID))
	delay, err := s.fetch(ctx, newID)
	check(t, err)
	if delay < 4*time.Minute || calls.Load() != 1 {
		t.Fatal("manual retry bypassed cooldown")
	}
	_, err = p.Exec(ctx, "UPDATE apple_budget SET next_at=now()")
	check(t, err)
	_, err = s.fetch(ctx, newID)
	check(t, err)
	_, err = s.process(ctx, newID, liveSearch)
	check(t, err)
	assertDB(t, p, `SELECT r.state='failed' AND h.status=400 FROM search_runs r JOIN http_responses h ON h.attempt_id=r.attempt_id WHERE r.id=$1`, original.RunID)
	assertDB(t, p, "SELECT count(*)=2 FROM search_results")
	assertDB(t, p, "SELECT count(*)=1 FROM lookup_runs")
	again, err := s.Retry(ctx, original.RunID)
	check(t, err)
	if again.RunID != newID || again.State != "done" || again.Action != "existing" || calls.Load() != 2 {
		t.Fatal(again)
	}
	failed, err := jobs.List(ctx, p, jobs.ListOptions{State: "failed"})
	check(t, err)
	if len(failed) != 1 || failed[0].RetriedBy == nil || *failed[0].RetriedBy != newID {
		t.Fatal(failed)
	}
}

func TestRetrySearchAfterArchive(t *testing.T) {
	for _, invalid := range []bool{false, true} {
		p, ctx := database(t), t.Context()
		body := page
		if invalid {
			body = "{"
		}
		s, err := New(p, fetchFunc(func(context.Context, apple.Query) (apple.Response, error) {
			return apple.Response{Status: 200, Body: []byte(body)}, nil
		}))
		check(t, err)
		tk, err := s.Start(ctx, query, Options{})
		check(t, err)
		_, err = s.fetch(ctx, tk.RunID)
		check(t, err)
		if invalid {
			check(t, s.Process(ctx, tk.RunID))
		}
		_, err = p.Exec(ctx, "DELETE FROM river_job")
		check(t, err)
		check(t, s.Schedule(ctx))
		r, err := s.Retry(ctx, tk.RunID)
		check(t, err)
		if invalid {
			if r.Action != "requeued" || r.RunID == tk.RunID {
				t.Fatal(r)
			}
			assertDB(t, p, "SELECT state='invalid' AND attempt_id IS NOT NULL FROM search_runs WHERE id=$1", tk.RunID)
		} else {
			if r.Action != "reprocess" || r.RunID != tk.RunID {
				t.Fatal(r)
			}
			assertDB(t, p, `SELECT r.state='processing' AND j.kind='search_parse' FROM search_runs r JOIN river_job j ON j.id=r.job_id`)
			_, err = s.process(ctx, r.RunID, liveSearch)
			check(t, err)
			assertDB(t, p, "SELECT count(*)=2 FROM search_results")
		}
		assertDB(t, p, "SELECT count(*)=1 FROM http_attempts")
	}
}

func TestMinimumLegacyRetry(t *testing.T) {
	ctx, p := t.Context(), database(t)
	s, err := New(p, fetchFunc(func(context.Context, apple.Query) (apple.Response, error) {
		return apple.Response{Status: 200, Body: []byte(page)}, nil
	}))
	check(t, err)
	for _, archived := range []bool{false, true} {
		q := apple.Query{Term: "ai", Country: "TR"}
		tk, err := s.Start(ctx, q, Options{})
		check(t, err)
		if archived {
			_, err = s.fetch(ctx, tk.RunID)
			check(t, err)
		}
		short := "a"
		if archived {
			short = "1"
		}
		_, err = p.Exec(ctx, "UPDATE search_watches SET term=$2, keyword_key=$2 WHERE id=$1", tk.WatchID, short)
		check(t, err)
		_, err = p.Exec(ctx, "DELETE FROM river_job")
		check(t, err)
		check(t, s.Schedule(ctx))
		r, err := s.Retry(ctx, tk.RunID)
		if !archived {
			if !errors.Is(err, apple.ErrShortKeyword) {
				t.Fatal(r, err)
			}
			continue
		}
		check(t, err)
		if r.Action != "reprocess" || r.RunID != tk.RunID {
			t.Fatal(r)
		}
		_, err = s.process(ctx, r.RunID, liveSearch)
		check(t, err)
		assertDB(t, p, "SELECT count(*)=2 FROM search_results")
	}
	assertDB(t, p, "SELECT count(*)=1 FROM http_attempts")
}
