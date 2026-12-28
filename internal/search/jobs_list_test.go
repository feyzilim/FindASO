package search

import (
	"context"
	"slices"
	"testing"

	"findaso/internal/apple"
	"findaso/internal/jobs"
)

func TestJobsListPending(t *testing.T) {
	s, ctx := lookupSearchService(t), t.Context()
	list := func(opts jobs.ListOptions, n int) []jobs.Job {
		t.Helper()
		got, err := jobs.List(ctx, s.pool, opts)
		check(t, err)
		if got == nil || len(got) != n {
			t.Fatalf("expected %d jobs for %+v, got %+v", n, opts, got)
		}
		return got
	}
	list(jobs.ListOptions{}, 0)
	for _, opts := range []jobs.ListOptions{
		{Limit: 201}, {Limit: -1}, {Offset: -1}, {Kind: "other"}, {State: "unknown"}, {Sort: "queue"},
	} {
		if _, err := jobs.List(ctx, s.pool, opts); err == nil {
			t.Fatalf("accepted %+v", opts)
		}
	}
	search, err := s.Start(ctx, query, Options{Lookup: true})
	check(t, err)
	lookup, err := s.Catalog.Start(ctx, apple.LookupQuery{IDs: []int64{91, 72}, Country: "AT"}, false)
	check(t, err)
	got := list(jobs.ListOptions{}, 2)
	a, b := got[0], got[1]
	if a.Kind != "search" || a.RunID != search.RunID || a.Term != query.Term || a.WatchID == nil || *a.WatchID != search.WatchID || a.AutoLookup == nil || !*a.AutoLookup {
		t.Fatalf("search job: %+v", a)
	}
	if b.Kind != "lookup" || b.RunID != lookup[0].RunID || b.Country != "AT" || b.Locale != "de-DE" || !slices.Equal(b.TrackIDs, []int64{72, 91}) || b.WatchID != nil || b.AutoLookup != nil {
		t.Fatalf("lookup job: %+v", b)
	}
	for _, r := range got {
		if r.Queue != "fetch" || r.State != "queued" || r.RiverState != "available" || r.RiverJobID == nil || r.RiverScheduledAt == nil || !r.Cancellable || r.HTTPAttempts != 0 {
			t.Fatalf("fetch job: %+v", r)
		}
	}
	if list(jobs.ListOptions{Limit: 1, Offset: 1}, 1)[0].Kind != "lookup" {
		t.Fatal("incorrect pagination")
	}
	list(jobs.ListOptions{State: "failed"}, 0)
	_, err = s.fetch(ctx, search.RunID)
	check(t, err)
	parsed := list(jobs.ListOptions{Kind: "search"}, 1)[0]
	if parsed.State != "processing" || parsed.Queue != "parse" || !parsed.Cancellable || parsed.HTTPAttempts != 1 || parsed.AttemptID == nil || parsed.HTTPStatus == nil || *parsed.HTTPStatus != 200 || *parsed.RiverJobID == *a.RiverJobID {
		t.Fatalf("parse job: %+v", parsed)
	}
	zero, one := 0, 1
	if list(jobs.ListOptions{Limit: 1, MaxAttempts: &zero}, 1)[0].Kind != "lookup" || list(jobs.ListOptions{MinAttempts: &one, Sort: "-http_attempts"}, 1)[0].Kind != "search" {
		t.Fatal("attempt filter")
	}
	for _, tc := range []struct {
		opt   jobs.ListOptions
		total int64
		kind  string
	}{
		{jobs.ListOptions{Limit: 1, Offset: 1, Sort: "http_attempts"}, 2, "search"},
		{jobs.ListOptions{MaxAttempts: &zero}, 1, "lookup"},
		{jobs.ListOptions{Kind: "lookup", Offset: 1}, 1, ""},
		{jobs.ListOptions{State: "failed"}, 0, ""},
	} {
		page, err := jobs.ListPage(ctx, s.pool, tc.opt)
		check(t, err)
		if page.Total != tc.total || page.Items == nil || tc.kind == "" && len(page.Items) != 0 || tc.kind != "" && (len(page.Items) != 1 || page.Items[0].Kind != tc.kind) {
			t.Fatalf("numbered page for %+v: %+v", tc.opt, page)
		}
	}
	// Count attempts across both job sources before applying LIMIT/OFFSET.
	if list(jobs.ListOptions{Limit: 1, Sort: "http_attempts"}, 1)[0].Kind != "lookup" ||
		list(jobs.ListOptions{Limit: 1, Offset: 1, Sort: "http_attempts"}, 1)[0].Kind != "search" ||
		list(jobs.ListOptions{Limit: 1, Sort: "-http_attempts"}, 1)[0].Kind != "search" {
		t.Fatal("wrong order by attempts")
	}
	// A running job remains visible, but cannot be cancelled. A mismatched
	// River owner or missing job must never be reported as cancellable.
	_, err = s.pool.Exec(ctx, "UPDATE river_job SET state='running',attempted_at=now() WHERE id=$1", *b.RiverJobID)
	check(t, err)
	running := list(jobs.ListOptions{Kind: "lookup"}, 1)[0]
	if running.RiverState != "running" || running.Cancellable {
		t.Fatal(running)
	}
	_, err = s.pool.Exec(ctx, `UPDATE river_job SET args='{"run_id":777}' WHERE id=$1`, *parsed.RiverJobID)
	check(t, err)
	if list(jobs.ListOptions{Kind: "search"}, 1)[0].Cancellable {
		t.Fatal("wrong run ID is cancellable")
	}
	_, err = s.pool.Exec(ctx, "DELETE FROM river_job WHERE id=$1", *parsed.RiverJobID)
	check(t, err)
	orphan := list(jobs.ListOptions{Kind: "search"}, 1)[0]
	if orphan.RiverState != "" || orphan.Cancellable || orphan.AttemptID == nil || *orphan.AttemptID != *parsed.AttemptID {
		t.Fatal(orphan)
	}
}

func TestJobsListHistory(t *testing.T) {
	ctx, p := t.Context(), database(t)
	s, err := New(p, testApple{fetchFunc: func(context.Context, apple.Query) (apple.Response, error) {
		return apple.Response{Status: 200, Body: []byte("malformed")}, nil
	}})
	check(t, err)
	original, err := s.Start(ctx, query, Options{})
	check(t, err)
	_, err = s.fetch(ctx, original.RunID)
	check(t, err)
	check(t, s.Process(ctx, original.RunID))
	child, err := s.Start(ctx, query, Options{})
	check(t, err)
	_, err = p.Exec(ctx, "UPDATE search_runs SET retry_of=$1 WHERE id=$2", original.RunID, child.RunID)
	check(t, err)
	_, err = s.Catalog.Start(ctx, apple.LookupQuery{IDs: []int64{72}, Country: "AT"}, false)
	check(t, err)
	// Simulate cleanup of old River records. The durable history and links
	// between failed measurements and their retries must still be visible.
	_, err = p.Exec(ctx, `UPDATE lookup_runs SET state='failed',error_message='network or response read failure';
		UPDATE search_runs SET state='cancelled',cancelled_at=now() WHERE state='queued';
		DELETE FROM river_job`)
	check(t, err)
	failed, err := jobs.List(ctx, p, jobs.ListOptions{State: "failed"})
	check(t, err)
	if len(failed) != 2 || failed[0].Kind != "lookup" || failed[0].State != "failed" || failed[0].ErrorMessage == "" || failed[1].State != "invalid" || failed[1].RetriedBy == nil || *failed[1].RetriedBy != child.RunID || failed[1].Cancellable {
		t.Fatalf("failed measurements: %+v", failed)
	}
	cancelled, err := jobs.List(ctx, p, jobs.ListOptions{State: "cancelled"})
	check(t, err)
	if len(cancelled) != 1 || cancelled[0].RunID != child.RunID || cancelled[0].CancelledAt == nil || cancelled[0].RetryOf == nil || *cancelled[0].RetryOf != original.RunID || cancelled[0].Cancellable {
		t.Fatalf("cancelled measurement: %+v", cancelled)
	}
	all, err := jobs.List(ctx, p, jobs.ListOptions{State: "all", Kind: "all"})
	check(t, err)
	if len(all) != 3 {
		t.Fatalf("all jobs: %+v", all)
	}
}
