package search

import (
	"testing"
	"time"

	"findaso/internal/apple"
	"findaso/internal/archive"
	"findaso/internal/catalog"
)

func TestLateReplayKeepsLatestRankingAndLongestCooldown(t *testing.T) {
	ctx, s := t.Context(), lookupSearchService(t)
	q := apple.Query{Country: "AT", Term: "notes"}
	now := time.Now().UTC().Truncate(time.Microsecond)
	until := now.Add(46 * time.Hour)
	first, err := s.Start(ctx, q, Options{})
	check(t, err)
	req, _, err := s.begin(ctx, first.RunID)
	check(t, err)
	_, err = s.save(ctx, first.RunID, req, archive.Response{
		ReceivedAt: now.Add(-2 * time.Hour), Status: 200, Body: []byte(page), FreshUntil: &until,
	}, false, 0)
	check(t, err)
	// The older response is durable, but its worker stopped before parsing.
	_, err = s.pool.Exec(ctx, "UPDATE search_runs SET state='failed' WHERE id=$1", first.RunID)
	check(t, err)
	_, err = s.pool.Exec(ctx, "UPDATE apple_budget SET next_at=now()")
	check(t, err)
	second, err := s.Refresh(ctx, first.WatchID)
	check(t, err)
	req, _, err = s.begin(ctx, second.RunID)
	check(t, err)
	_, err = s.save(ctx, second.RunID, req, archive.Response{
		ReceivedAt: now.Add(-time.Hour), Status: 200, Body: []byte(`{"resultCount":1,"results":[{"trackId":99}]}`),
	}, false, 0)
	check(t, err)
	check(t, s.Process(ctx, second.RunID))
	check(t, s.Process(ctx, first.RunID))
	_, err = catalog.TrackApps(ctx, s.pool, []int64{99})
	check(t, err)
	ranks := readTrackedRanks(t, s, 99)
	if len(ranks) != 1 || ranks[0].RunID != second.RunID || string(ranks[0].Position) != "1" {
		t.Fatal(ranks)
	}
	hit, err := s.Start(ctx, q, Options{Lookup: true})
	check(t, err)
	if hit.RunID != ranks[0].RunID || hit.Source != "archive" || !hit.ReuseUntil.Equal(until) {
		t.Fatal(hit)
	}
	assertDB(t, s.pool, "SELECT count(*)=1 AND bool_and(track_id=99) FROM lookup_targets")
	assertDB(t, s.pool, "SELECT reuse_until=$2 FROM search_runs WHERE id=$1", second.RunID, now.Add(23*time.Hour))
	if _, err = s.Start(ctx, q, Options{Every: MinInterval}); err == nil {
		t.Fatal("accepted a tracking interval shorter than the older response's freshness")
	}
	// Once the newest response expires, the older cache rule still blocks
	// another call. It must not restore the older ranking.
	_, err = s.pool.Exec(ctx, "UPDATE search_runs SET reuse_until=now()-interval '1 second' WHERE id=$1", second.RunID)
	check(t, err)
	hit, err = s.Refresh(ctx, first.WatchID)
	check(t, err)
	if hit.RunID != second.RunID || !hit.ReuseUntil.Equal(until) || hit.Source != "archive" {
		t.Fatal(hit)
	}
	assertDB(t, s.pool, `SELECT (SELECT count(*)=2 FROM search_runs)
		AND (SELECT count(*)=2 FROM http_attempts)
		AND (SELECT count(*)=2 FROM river_job WHERE kind='search_fetch')`)
}

func TestCacheOrderUsesReceiptThenAttempt(t *testing.T) {
	ctx, s := t.Context(), lookupSearchService(t)
	q := apple.Query{Country: "AT", Term: "notes"}
	first := trackedSearch(t, s, q, 2, page)
	// A newer attempt at the same receipt time can supersede a positive
	// result. The last run added below has an earlier receipt.
	latest := trackedSearch(t, s, q, 2, `{"resultCount":0,"results":[]}`)
	trackedSearch(t, s, q, 1, page)
	_, err := s.pool.Exec(ctx, `UPDATE search_runs SET reuse_until=now()+
		CASE WHEN id=$1 THEN interval '2 hours' ELSE interval '1 hour' END`, first)
	check(t, err)
	hit, err := s.Start(ctx, q, Options{Lookup: true})
	check(t, err)
	if hit.RunID != latest {
		t.Fatal(hit)
	}
	assertDB(t, s.pool, "SELECT NOT EXISTS (SELECT FROM lookup_runs)")
}
