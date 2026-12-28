package search

import (
	"bytes"
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"findaso/internal/apple"
)

func lookupSearchService(t *testing.T) *Service {
	t.Helper()
	s, err := New(database(t), testApple{fetchFunc: func(context.Context, apple.Query) (apple.Response, error) {
		until := time.Now().Add(time.Hour)
		return apple.Response{Status: 200, Body: []byte(page), FreshUntil: &until}, nil
	}})
	check(t, err)
	return s
}

func TestSearchWithoutLookupKeepsObservationsAndManualDiscovery(t *testing.T) {
	s, ctx := lookupSearchService(t), t.Context()
	ticket, err := s.Start(ctx, query, Options{})
	check(t, err)
	_, err = s.fetch(ctx, ticket.RunID)
	check(t, err)
	_, err = s.process(ctx, ticket.RunID, liveSearch)
	check(t, err)
	check(t, s.Process(ctx, ticket.RunID))
	assertDB(t, s.pool, `SELECT state='done' AND NOT auto_lookup AND lookup_planned_at IS NULL FROM search_runs WHERE id=$1`, ticket.RunID)
	assertDB(t, s.pool, `SELECT count(*)=2 FROM search_results`)
	assertDB(t, s.pool, `SELECT count(*)=2 FROM app_observations WHERE source='search'`)
	assertDB(t, s.pool, `SELECT NOT EXISTS (SELECT FROM lookup_runs)
		AND NOT EXISTS (SELECT FROM lookup_targets)
		AND NOT EXISTS (SELECT FROM river_job WHERE kind IN ('lookup_fetch','lookup_parse'))`)

	manual, err := s.LookupSearch(ctx, ticket.RunID)
	check(t, err)
	if len(manual) != 2 || manual[0].RunID != manual[1].RunID {
		t.Fatalf("manual discovery did not batch every result: %v", manual)
	}
	assertDB(t, s.pool, `SELECT count(*)=1 FROM lookup_runs`)
	assertDB(t, s.pool, `SELECT NOT auto_lookup FROM search_watches WHERE id=$1`, ticket.WatchID)
}

func TestSearchLookupOptInOnSharedRun(t *testing.T) {
	for _, stage := range []string{"queued", "processing", "concurrent-parse", "cache"} {
		t.Run(stage, func(t *testing.T) {
			s, ctx := lookupSearchService(t), t.Context()
			first, err := s.Start(ctx, query, Options{})
			check(t, err)
			if stage != "queued" {
				_, err = s.fetch(ctx, first.RunID)
				check(t, err)
			}
			if stage == "cache" {
				_, err = s.process(ctx, first.RunID, liveSearch)
				check(t, err)
			}
			// Readers share the same measurement even when only one requests Lookup.
			// Only one caller opts in. A later ordinary reader cannot revoke it.
			var wg sync.WaitGroup
			if stage == "concurrent-parse" {
				wg.Go(func() {
					if _, err := s.process(ctx, first.RunID, liveSearch); err != nil {
						t.Error(err)
					}
				})
			}
			for i := range 6 {
				wg.Go(func() {
					hit, err := s.Start(ctx, query, Options{Lookup: i == 0})
					if err != nil || hit.RunID != first.RunID || (stage == "cache" && hit.Source != "cache") {
						t.Errorf("unexpected shared run: %+v, %v", hit, err)
					}
				})
			}
			wg.Wait()
			plain, err := s.Start(ctx, query, Options{})
			check(t, err)
			if plain.RequestedLookup || !plain.AutoLookup {
				t.Fatalf("lost shared consent: %+v", plain)
			}
			var out bytes.Buffer
			check(t, TicketResults(ctx, s.pool, &out, plain))
			var flags map[string]any
			check(t, json.Unmarshal(out.Bytes(), &flags))
			if flags["requested_lookup"] != false || flags["auto_lookup"] != true {
				t.Fatal(out.String())
			}
			if stage == "queued" {
				_, err = s.fetch(ctx, first.RunID)
				check(t, err)
			}
			if stage == "queued" || stage == "processing" {
				assertDB(t, s.pool, `SELECT auto_lookup FROM search_runs WHERE id=$1`, first.RunID)
				_, err = s.process(ctx, first.RunID, liveSearch)
				check(t, err)
			}
			assertDB(t, s.pool, `SELECT count(*)=1 AND bool_and(ids=ARRAY[72,91]::bigint[]) FROM lookup_runs`)
			_, err = s.Start(ctx, query, Options{Lookup: true})
			check(t, err)
			assertDB(t, s.pool, `SELECT count(*)=1 FROM river_job WHERE kind='lookup_fetch'`)
			assertDB(t, s.pool, `SELECT count(*)=1 FROM http_attempts`)
			assertDB(t, s.pool, `SELECT count(*)=1 AND bool_and(lookup_planned_at IS NOT NULL) FROM search_runs`)
			assertDB(t, s.pool, `SELECT NOT auto_lookup FROM search_watches WHERE id=$1`, first.WatchID)
		})
	}
}

func TestTrackLookupChoiceAppliesToScheduleAndRefresh(t *testing.T) {
	s, ctx := lookupSearchService(t), t.Context()
	for _, enabled := range []bool{false, true, false} {
		watch, err := s.Start(ctx, query, Options{Every: MinInterval, Lookup: enabled})
		check(t, err)
		_, err = s.Start(ctx, query, Options{Lookup: !enabled})
		check(t, err)
		assertDB(t, s.pool, `SELECT active AND auto_lookup=$2 FROM search_watches WHERE id=$1`, watch.WatchID, enabled)

		// End the current run so each path must create a new measurement.
		_, err = s.pool.Exec(ctx, `UPDATE search_runs SET state='failed' WHERE state='queued';
			UPDATE search_watches SET next_at=now()-interval '1 second'`)
		check(t, err)
		check(t, s.Schedule(ctx))
		assertDB(t, s.pool, `SELECT auto_lookup=$1 FROM search_runs WHERE state='queued'`, enabled)
		_, err = s.pool.Exec(ctx, `UPDATE search_runs SET state='failed' WHERE state='queued'`)
		check(t, err)
		fresh, err := s.Refresh(ctx, watch.WatchID)
		check(t, err)
		assertDB(t, s.pool, `SELECT auto_lookup=$2 FROM search_runs WHERE id=$1`, fresh.RunID, enabled)
	}
}

// A plain search can populate the cache right before the next tracking tick.
// Only the opted-in schedule may request Lookup for those cached ranks.
func TestPlainSearchPreservesDueLookup(t *testing.T) {
	s, ctx := lookupSearchService(t), t.Context()
	watch, err := s.Start(ctx, query, Options{Every: MinInterval, Lookup: true})
	check(t, err)
	_, err = s.pool.Exec(ctx, `UPDATE search_runs SET state='failed' WHERE state='queued';
        UPDATE search_watches SET next_at=now()-interval '1 second'`)
	check(t, err)
	plain, err := s.Start(ctx, query, Options{})
	check(t, err)
	if plain.WatchID != watch.WatchID || plain.AutoLookup {
		t.Fatalf("unexpected one-shot %+v", plain)
	}
	_, err = s.fetch(ctx, plain.RunID)
	check(t, err)
	_, err = s.process(ctx, plain.RunID, liveSearch)
	check(t, err)
	assertDB(t, s.pool, "SELECT count(*)=0 FROM lookup_runs")
	assertDB(t, s.pool, "SELECT auto_lookup AND next_at<=now() FROM search_watches")
	check(t, s.Schedule(ctx))
	check(t, s.Schedule(ctx))
	assertDB(t, s.pool, "SELECT count(*)=1 FROM http_attempts")
	assertDB(t, s.pool, "SELECT count(*)=1 FROM lookup_runs")
	assertDB(t, s.pool, "SELECT auto_lookup AND lookup_planned_at IS NOT NULL FROM search_runs WHERE id=$1", plain.RunID)
	assertDB(t, s.pool, "SELECT next_at>now() FROM search_watches")
}
