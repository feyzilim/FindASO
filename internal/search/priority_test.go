package search

import (
	"context"
	"testing"
	"time"

	"findaso/internal/apple"
	"findaso/internal/catalog"
)

func TestDiscoveryPrioritySharedJobs(t *testing.T) {
	ctx, s := t.Context(), lookupSearchService(t)
	_, err := catalog.TrackApps(ctx, s.pool, []int64{91})
	check(t, err)
	d := Discovery{TrackID: 91, Country: "US", Locale: "en-US", Limit: 2}
	check(t, s.ConfigureDiscovery(ctx, "once", d))
	check(t, s.Schedule(ctx))
	assertDB(t, s.pool, `SELECT count(*)=1 AND bool_and(priority=4) FROM river_job WHERE kind='lookup_fetch'`)

	// Rebuilding a missing job must retain the priority of its current owner.
	_, err = s.pool.Exec(ctx, "DELETE FROM river_job WHERE kind='lookup_fetch'")
	check(t, err)
	check(t, s.Catalog.Schedule(ctx))
	assertDB(t, s.pool, `SELECT count(*)=1 AND bool_and(j.priority=4 AND t.discovery_only)
		FROM lookup_targets t JOIN lookup_runs r ON r.id=t.run_id JOIN river_job j ON j.id=r.job_id`)

	// A manual lookup joins one pending discovery, then requests another app.
	tickets, err := s.Catalog.Start(ctx, apple.LookupQuery{Country: "US", IDs: []int64{91, 92}}, false)
	check(t, err)
	assertDB(t, s.pool, `SELECT count(*)=2 AND bool_and(priority=2) FROM river_job WHERE kind='lookup_fetch'`)
	_, err = s.pool.Exec(ctx, "DELETE FROM river_job WHERE kind='lookup_fetch'")
	check(t, err)
	check(t, s.Catalog.Schedule(ctx))
	assertDB(t, s.pool, `SELECT count(*)=2 AND bool_and(j.priority=2 AND NOT t.discovery_only)
		FROM lookup_targets t JOIN lookup_runs r ON r.id=t.run_id JOIN river_job j ON j.id=r.job_id`)
	completeDiscoveryLookup(t, s, tickets[0].RunID, `{"resultCount":1,"results":[{"trackId":91,"kind":"software","trackName":"PDF Scanner Pro"}]}`)
	check(t, s.Schedule(ctx))
	assertDB(t, s.pool, `SELECT count(*)=2 AND bool_and(priority=4) FROM river_job WHERE kind='search_fetch'`)

	// Manual and scheduled joins both promote in place. Neither is allowed
	// to bypass an automatic retry's wait or duplicate a request.
	_, err = s.pool.Exec(ctx, `UPDATE river_job SET state='scheduled',scheduled_at=now()+interval '1 hour' WHERE kind='search_fetch'`)
	check(t, err)
	var term string
	check(t, s.pool.QueryRow(ctx, "SELECT term FROM search_watches ORDER BY id LIMIT 1").Scan(&term))
	manual, err := s.Start(ctx, apple.Query{Term: term, Country: "US"}, Options{})
	check(t, err)
	assertDB(t, s.pool, `SELECT count(*)=2 AND bool_and(j.priority=CASE WHEN r.id=$1 THEN 1 ELSE 4 END)
		FROM search_runs r JOIN river_job j ON j.id=r.job_id`, manual.RunID)
	_, err = s.pool.Exec(ctx, "UPDATE search_watches SET active=true,next_at=now(),interval_seconds=86400 WHERE id<>$1", manual.WatchID)
	check(t, err)
	check(t, s.Schedule(ctx))
	assertDB(t, s.pool, `SELECT count(*)=2 AND bool_and(priority=1 AND state='scheduled' AND scheduled_at>now()+interval '59 minutes')
		FROM river_job WHERE kind='search_fetch'`)
	assertDB(t, s.pool, `SELECT (SELECT count(*)=2 FROM search_runs) AND (SELECT count(*)=2 FROM app_discovery_searches)`)
}

func TestRiverManualSearchPrecedesOlderDiscovery(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 16*time.Second)
	defer cancel()
	s, err := New(database(t), testApple{
		fetchFunc: func(context.Context, apple.Query) (apple.Response, error) {
			return apple.Response{Status: 200, Body: []byte(page)}, nil
		},
		lookup: func(context.Context, apple.LookupQuery) (apple.Response, error) {
			return apple.Response{Status: 200, Body: []byte(`{"resultCount":0,"results":[]}`)}, nil
		},
	})
	check(t, err)
	_, err = catalog.TrackApps(ctx, s.pool, []int64{91})
	check(t, err)
	check(t, s.ConfigureDiscovery(ctx, "enable", Discovery{TrackID: 91, Country: "US", Limit: 1}))
	check(t, s.Schedule(ctx))
	ticket, err := s.Start(ctx, query, Options{})
	check(t, err)
	// Both jobs are eligible before the single fetch worker starts.
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx) }()
	defer func() { cancel(); check(t, <-done) }()
	if state, err := s.Catalog.Wait(ctx, 1); err != nil || state != "done" {
		t.Fatalf("lookup state %s, %v", state, err)
	}
	assertDB(t, s.pool, `SELECT a.id<b.id AND b.started_at-a.started_at>interval '2.8 seconds'
		FROM http_attempts a CROSS JOIN http_attempts b WHERE a.run_id=$1 AND b.lookup_run_id=1`, ticket.RunID)
}
