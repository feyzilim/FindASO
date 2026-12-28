package search

import (
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"findaso/internal/apple"
)

func TestHideSearchPreservesMarketHistoryAndCache(t *testing.T) {
	s, ctx := lookupSearchService(t), t.Context()
	q := apple.Query{Term: "Notes", Country: "TR", Locale: "tr"}
	w, err := s.Start(ctx, q, Options{})
	check(t, err)
	for _, other := range []apple.Query{
		{Term: q.Term, Country: "TR", Locale: "en-GB"},
		{Term: q.Term, Country: "US", Locale: "en-US"},
	} {
		_, err = s.Start(ctx, other, Options{})
		check(t, err)
	}
	check(t, HideSearch(ctx, s.pool, w.WatchID))
	check(t, HideSearch(ctx, s.pool, w.WatchID))
	_, err = s.fetch(ctx, w.RunID)
	check(t, err)
	_, err = s.process(ctx, w.RunID, liveSearch)
	check(t, err)
	assertDB(t, s.pool, `SELECT count(*)=3 AND count(*) FILTER (WHERE hidden_from_searches)=1
		AND bool_and(hidden_from_searches=(id=$1)) FROM search_watches`, w.WatchID)
	assertDB(t, s.pool, `SELECT state='done' AND (SELECT count(*)=2 FROM search_results WHERE run_id=r.id)
		AND EXISTS (SELECT FROM http_responses WHERE attempt_id=r.attempt_id)
		FROM search_runs r WHERE id=$1`, w.RunID)

	// Updating an independent schedule doesn't restore the listing.
	_, err = s.Start(ctx, q, Options{Every: MinInterval})
	check(t, err)
	assertDB(t, s.pool, `SELECT hidden_from_searches AND active FROM search_watches WHERE id=$1`, w.WatchID)
	q.Term = "NOTES"
	again, err := s.Start(ctx, q, Options{})
	check(t, err)
	if again.RunID != w.RunID || again.WatchID != w.WatchID || again.Source != "cache" {
		t.Fatal(again)
	}
	assertDB(t, s.pool, `SELECT NOT hidden_from_searches AND active AND interval_seconds=86400
		AND (SELECT count(*)=1 FROM search_runs WHERE watch_id=$1)
		FROM search_watches WHERE id=$1`, w.WatchID)
}

func TestUntrackPreservesPendingRunAndHistory(t *testing.T) {
	s, ctx := lookupSearchService(t), t.Context()
	w, err := s.Start(ctx, query, Options{Every: MinInterval, Lookup: true})
	check(t, err)
	check(t, Untrack(ctx, s.pool, w.WatchID))
	assertDB(t, s.pool, `SELECT state='queued' AND auto_lookup AND job_id IS NOT NULL
		FROM search_runs WHERE id=$1`, w.RunID)

	// The job finishing after removal must not restore the calendar.
	_, err = s.fetch(ctx, w.RunID)
	check(t, err)
	_, err = s.process(ctx, w.RunID, liveSearch)
	check(t, err)
	check(t, s.Schedule(ctx))
	assertDB(t, s.pool, `SELECT NOT active AND interval_seconds=0 AND next_at IS NULL AND NOT auto_lookup
		FROM search_watches WHERE id=$1`, w.WatchID)
	assertDB(t, s.pool, `SELECT state='done' AND lookup_planned_at IS NOT NULL AND
		(SELECT count(*)=2 FROM search_results WHERE run_id=$1) AND
		(SELECT count(*)=2 FROM app_observations WHERE watch_id=$2) AND
		EXISTS (SELECT FROM http_responses h WHERE h.attempt_id=r.attempt_id)
		FROM search_runs r WHERE id=$1`, w.RunID, w.WatchID)
	if err := s.SetActive(ctx, w.WatchID, true); err == nil {
		t.Fatal("removed schedule resumed")
	}

	// A new subscription must still share the canonical watch and cache.
	again, err := s.Start(ctx, query, Options{Every: 2 * MinInterval})
	check(t, err)
	if again.WatchID != w.WatchID || again.RunID != w.RunID {
		t.Fatal(again)
	}
	assertDB(t, s.pool, `SELECT active AND interval_seconds=172800 AND next_at>now() AND NOT auto_lookup
		FROM search_watches WHERE id=$1`, w.WatchID)
}

func TestUntrackOnlyRemovesRequestedSchedule(t *testing.T) {
	s, ctx := lookupSearchService(t), t.Context()
	w, err := s.Start(ctx, query, Options{Every: MinInterval, Lookup: true})
	check(t, err)
	check(t, s.SetActive(ctx, w.WatchID, false))
	var alias int64
	check(t, s.pool.QueryRow(ctx, `INSERT INTO search_watches
		(term,country,language,result_limit,interval_seconds,active,keyword_key,locale,scheduled_limit,alias_of)
		SELECT term,country,language,1,interval_seconds,false,keyword_key,locale,1,id
		FROM search_watches WHERE id=$1 RETURNING id`, w.WatchID).Scan(&alias))
	missing := func(id int64) {
		t.Helper()
		if err := Untrack(ctx, s.pool, id); err == nil || !strings.HasPrefix(err.Error(), "recurring watch ") {
			t.Fatalf("expected a missing schedule for %d, got %v", id, err)
		}
	}
	missing(alias)
	missing(9999)
	if err := HideSearch(ctx, s.pool, alias); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("expected merged search to be rejected", err)
	}
	assertDB(t, s.pool, `SELECT NOT active AND interval_seconds=86400 AND auto_lookup
		FROM search_watches WHERE id=$1`, w.WatchID)
	check(t, Untrack(ctx, s.pool, w.WatchID))
	missing(w.WatchID)

	// Refreshing a later measurement no longer opts into Lookup.
	_, err = s.pool.Exec(ctx, "UPDATE search_runs SET state='failed' WHERE id=$1", w.RunID)
	check(t, err)
	fresh, err := s.Refresh(ctx, w.WatchID)
	check(t, err)
	if fresh.RunID == w.RunID || fresh.AutoLookup || fresh.RequestedLookup {
		t.Fatal(fresh)
	}
}

func TestMinimumLegacyKeyword(t *testing.T) {
	s, ctx := lookupSearchService(t), t.Context()
	p := s.pool
	for _, opts := range []Options{{}, {Every: MinInterval}} {
		if _, err := s.Start(ctx, apple.Query{Term: "1", Country: "TR"}, opts); !errors.Is(err, apple.ErrShortKeyword) {
			t.Fatal(err)
		}
	}
	assertDB(t, p, "SELECT count(*)=0 FROM search_watches")
	w, err := s.Start(ctx, apple.Query{Term: "ai", Country: "TR"}, Options{Every: MinInterval})
	check(t, err)
	_, err = p.Exec(ctx, `UPDATE search_watches SET term='a',keyword_key='a',next_at=now() WHERE id=$1`, w.WatchID)
	check(t, err)
	check(t, s.scheduleSearch(ctx))
	assertDB(t, p, "SELECT NOT active AND next_at IS NULL AND interval_seconds=86400 FROM search_watches WHERE id=$1", w.WatchID)
	watchPage(t, p, WatchQuery{View: "search"}, 0)
	watchPage(t, p, WatchQuery{View: "tracking"}, 1)
	targets, err := KeywordTargets(ctx, p, "TR", 0, 10)
	check(t, err)
	if len(targets) != 0 {
		t.Fatal("legacy term offered for automatic popularity", targets)
	}
	if err = s.SetActive(ctx, w.WatchID, true); !errors.Is(err, apple.ErrShortKeyword) {
		t.Fatal(err)
	}
	if _, err = s.Refresh(ctx, w.WatchID); !errors.Is(err, apple.ErrShortKeyword) {
		t.Fatal(err)
	}
	_, err = s.fetch(ctx, w.RunID)
	check(t, err)
	assertDB(t, p, "SELECT count(*)=1 AND bool_and(state='cancelled') FROM search_runs")
	assertDB(t, p, "SELECT count(*)=0 FROM http_attempts")
	check(t, Untrack(ctx, p, w.WatchID))
}

func TestMinimumKeywordUnicodeArchive(t *testing.T) {
	s, ctx := lookupSearchService(t), t.Context()
	for _, term := range []string{"a", "a!", "i\u0307", "🎯🎯", "ß", "१२", "çi", "睡眠", "3D", "a b", "가", "가"} {
		var eligible bool
		check(t, s.pool.QueryRow(ctx, "SELECT "+searchableWatchTerm+" FROM (SELECT $1::text AS term) w", term).Scan(&eligible))
		if eligible != apple.HasMinKeywordLength(term) {
			t.Errorf("SQL mismatch for %q", term)
		}
	}
	q := apple.Query{Country: "DE", Term: "ss"}
	ticket, err := s.Start(ctx, q, Options{Every: MinInterval, Lookup: true})
	check(t, err)
	_, err = s.pool.Exec(ctx, "UPDATE search_watches SET term='ß' WHERE id=$1", ticket.WatchID)
	check(t, err)
	watchPage(t, s.pool, WatchQuery{View: "quick"}, 0)
	again, err := s.Start(ctx, q, Options{})
	check(t, err)
	if ticket.WatchID != again.WatchID || ticket.RunID != again.RunID {
		t.Fatal(again)
	}
	assertDB(t, s.pool, "SELECT NOT active AND next_at IS NULL AND interval_seconds=86400 FROM search_watches WHERE id=$1", ticket.WatchID)
	_, err = s.Start(ctx, q, Options{Every: MinInterval})
	check(t, err)
	assertDB(t, s.pool, "SELECT active AND next_at IS NOT NULL AND NOT auto_lookup FROM search_watches WHERE id=$1", ticket.WatchID)
	req, _, err := s.begin(ctx, ticket.RunID)
	check(t, err)
	if req.id == 0 || req.query.Term != "ss" {
		t.Fatal(req)
	}
	assertDB(t, s.pool, "SELECT count(*)=1 FROM search_watches")
}
