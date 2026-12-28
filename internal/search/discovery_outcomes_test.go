package search

import (
	"bytes"
	"encoding/json"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"findaso/internal/apple"
	"findaso/internal/archive"
	"findaso/internal/catalog"
)

func queueDiscoveryTerm(t *testing.T, s *Service, d Discovery, term string) int64 {
	t.Helper()
	ctx := t.Context()
	var id int64
	check(t, pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		added, err := s.addDiscovery(ctx, tx, d, candidate{Term: term, Reason: "title"}, d.Locale)
		if err != nil {
			return err
		}
		if !added {
			t.Fatal("discovery skipped", d, term)
		}
		return tx.QueryRow(ctx, `SELECT d.run_id FROM app_discovery_searches d JOIN search_runs r ON r.id=d.run_id
			JOIN search_watches w ON w.id=r.watch_id WHERE d.track_id=$1 AND w.term=$2`, d.TrackID, term).Scan(&id)
	}))
	return id
}

func receiveDiscoverySearch(t *testing.T, s *Service, run int64, at time.Time, body string) {
	t.Helper()
	ctx := t.Context()
	_, err := s.pool.Exec(ctx, "UPDATE apple_budget SET next_at=now()")
	check(t, err)
	req, _, err := s.begin(ctx, run)
	check(t, err)
	_, err = s.save(ctx, run, req, archive.Response{Status: 200, ReceivedAt: at, Body: []byte(body)}, false, 0)
	check(t, err)
	check(t, s.Process(ctx, run))
}

func TestDiscoveryAdsIndependentOfSearchOutcome(t *testing.T) {
	s, ctx := lookupSearchService(t), t.Context()
	d := Discovery{91, "BR", "pt-BR", 10}
	_, err := catalog.TrackApps(ctx, s.pool, []int64{d.TrackID})
	check(t, err)
	assertTargets := func(country string, want ...string) {
		t.Helper()
		for _, age := range []time.Duration{sessionMaxAge, 0} {
			got, err := KeywordTargets(ctx, s.pool, country, age, 100)
			check(t, err)
			if !slices.Equal(got, want) {
				t.Fatalf("targets in %s = %v, want %v", country, got, want)
			}
		}
	}
	queued := queueDiscoveryTerm(t, s, d, "caderno")
	cancelled := queueDiscoveryTerm(t, s, d, "notes")
	failed := queueDiscoveryTerm(t, s, d, "agenda")
	invalid := queueDiscoveryTerm(t, s, d, "calma")
	empty := queueDiscoveryTerm(t, s, d, "diário")
	want := []string{"caderno", "notes", "agenda", "calma", "diário"}
	assertTargets("BR", want...)
	_, err = s.Cancel(ctx, cancelled)
	check(t, err)
	_, err = s.pool.Exec(ctx, "UPDATE search_runs SET state='failed' WHERE id=$1", failed)
	check(t, err)
	receiveDiscoverySearch(t, s, invalid, time.Now(), "{")
	_, err = s.Start(ctx, apple.Query{Term: "caderno", Country: "US"}, Options{})
	check(t, err)
	assertTargets("US", "caderno")
	assertTargets("BR", want...)
	receiveDiscoverySearch(t, s, empty, time.Now(), `{"resultCount":0,"results":[]}`)
	assertTargets("BR", want...)
	shared, err := s.Start(ctx, apple.Query{Term: "caderno", Country: "BR"}, Options{})
	check(t, err)
	if shared.RunID != queued {
		t.Fatal("manual demand did not share queued run")
	}
	assertTargets("BR", want...)
}

type discoveryHistoryRow struct {
	RunID         int64      `json:"run_id"`
	ResultRunID   int64      `json:"result_run_id"`
	OriginalState string     `json:"original_state"`
	ReceivedAt    *time.Time `json:"received_at"`
	ScheduledAt   time.Time  `json:"scheduled_at"`
	ResultCount   *int       `json:"result_count"`
	Position      *int
	State         string
}

func discoveryHistoryRows(t *testing.T, s *Service, d Discovery, before int64, order string) []discoveryHistoryRow {
	t.Helper()
	var buf bytes.Buffer
	check(t, s.SortedDiscoveryHistoryPage(t.Context(), d, 0, before, order, &buf))
	var rows []discoveryHistoryRow
	check(t, json.Unmarshal(buf.Bytes(), &rows))
	return rows
}

func TestDiscoveryRetryChainPreservesSharedOrigins(t *testing.T) {
	s, ctx := lookupSearchService(t), t.Context()
	a, b := Discovery{91, "US", "en-US", 10}, Discovery{72, "US", "en-US", 10}
	_, err := catalog.TrackApps(ctx, s.pool, []int64{91, 72})
	check(t, err)
	first := queueDiscoveryTerm(t, s, a, "team calendar")
	if other := queueDiscoveryTerm(t, s, b, "team calendar"); other != first {
		t.Fatal("discovery searches not shared")
	}
	at := time.Date(2026, 12, 25, 0, 5, 0, 0, time.UTC)
	var replay int64
	id := first
	for i := range 2 {
		if i == 0 {
			_, err = s.pool.Exec(ctx, "UPDATE search_runs SET state='failed' WHERE id=$1", id)
			check(t, err)
		} else {
			// An older parser rejected this archived answer. A later local
			// replay can recover it even after a new retry has succeeded.
			replay = id
			req, _, err := s.begin(ctx, id)
			check(t, err)
			_, err = s.save(ctx, id, req, archive.Response{Status: 200, Body: []byte(page), ReceivedAt: at.Add(-time.Hour)}, false, 0)
			check(t, err)
			_, err = s.pool.Exec(ctx, "UPDATE search_runs SET state='invalid' WHERE id=$1", id)
			check(t, err)
		}
		retry, err := s.Retry(ctx, id)
		check(t, err)
		id = retry.RunID
		rows := discoveryHistoryRows(t, s, a, 0, "")
		if len(rows) != 1 || rows[0].RunID != first || rows[0].ResultRunID != id || rows[0].State != "queued" || rows[0].ReceivedAt != nil {
			t.Fatal(rows)
		}
	}
	_, err = s.pool.Exec(ctx, "UPDATE search_runs SET scheduled_at=$2 WHERE id=$1", id, at.Add(-6*time.Minute))
	check(t, err)
	receiveDiscoverySearch(t, s, id, at, `{"resultCount":2,"results":[{"trackId":72,"trackName":"Team Calendar Pro"},{"trackId":91,"trackName":"Team Calendar Lite"}]}`)
	check(t, s.Process(ctx, replay))
	for i, d := range []Discovery{a, b} {
		rows := discoveryHistoryRows(t, s, d, 0, "")
		if len(rows) != 1 {
			t.Fatal(rows)
		}
		row := rows[0]
		if row.RunID != first || row.ResultRunID != id || row.OriginalState != "failed" || row.State != "done" ||
			row.ResultCount == nil || *row.ResultCount != 2 || row.Position == nil || *row.Position != 2-i ||
			row.ReceivedAt == nil || !row.ReceivedAt.Equal(at) || !row.ScheduledAt.Equal(at.Add(-6*time.Minute)) {
			t.Fatal(row)
		}
		check(t, pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
			peers, err := d.archivedPeers(ctx, tx, "Team Calendar")
			if err == nil && (len(peers) != 1 || peers[0].ID == d.TrackID || peers[0].Seed != "team calendar") {
				t.Fatal("wrong peer evidence", d, peers)
			}
			return err
		}))
	}
	assertDB(t, s.pool, "SELECT count(*)=2 AND bool_and(run_id=$1) FROM app_discovery_searches", first)
}

func TestDiscoveryReceiptOrderAndCursor(t *testing.T) {
	s, ctx := lookupSearchService(t), t.Context()
	d := Discovery{91, "US", "en-US", 1}
	_, err := catalog.TrackApps(ctx, s.pool, []int64{91})
	check(t, err)
	at := time.Date(2026, 12, 25, 0, 5, 0, 0, time.UTC)
	first := queueDiscoveryTerm(t, s, d, "first")
	second := queueDiscoveryTerm(t, s, d, "second")
	third := queueDiscoveryTerm(t, s, d, "third")
	receiveDiscoverySearch(t, s, first, at, page)
	receiveDiscoverySearch(t, s, second, at.Add(-time.Minute), page)
	receiveDiscoverySearch(t, s, third, at, page)
	var before int64
	for _, id := range []int64{third, first, second} {
		rows := discoveryHistoryRows(t, s, d, before, "")
		if len(rows) != 1 || rows[0].RunID != id {
			t.Fatal("bad cursor", before, rows)
		}
		before = id
	}
	if rows := discoveryHistoryRows(t, s, d, before, ""); len(rows) != 0 {
		t.Fatal(rows)
	}
	for order, want := range map[string]int64{"received_at": second, "-received_at": third} {
		if rows := discoveryHistoryRows(t, s, d, 0, order); len(rows) != 1 || rows[0].RunID != want {
			t.Fatal(order, rows)
		}
	}
}

func assertDiscoveryLookupStatus(t *testing.T, s *Service, want string) {
	t.Helper()
	var buf bytes.Buffer
	check(t, s.DiscoveryList(t.Context(), 91, &buf))
	var plans []struct {
		Status string `json:"lookup_status"`
	}
	check(t, json.Unmarshal(buf.Bytes(), &plans))
	if len(plans) != 1 || plans[0].Status != want {
		t.Fatalf("want lookup status %s, got %s", want, buf.String())
	}
	switch want {
	case "done":
		// Success alone does not distinguish planning from an empty round.
	case "missing_title":
		assertDiscoveryProgress(t, s, "missing_title", "")
	default:
		assertDiscoveryProgress(t, s, "lookup_"+want, "")
	}
}

func TestDiscoveryDefersLookupBackoff(t *testing.T) {
	s, ctx := lookupSearchService(t), t.Context()
	d := Discovery{91, "BR", "pt-BR", 1}
	_, err := catalog.TrackApps(ctx, s.pool, []int64{91})
	check(t, err)
	_, err = s.Catalog.Start(ctx, apple.LookupQuery{IDs: []int64{91}, Country: d.Country}, false)
	check(t, err)
	_, err = s.pool.Exec(ctx, `UPDATE lookup_runs SET state='failed'; UPDATE lookup_targets SET next_at=now()+interval '1 hour'`)
	check(t, err)
	check(t, s.ConfigureDiscovery(ctx, "once", d))
	for range 3 {
		check(t, s.scheduleDiscovery(ctx))
	}
	assertDiscoveryLookupStatus(t, s, "deferred")
	assertDB(t, s.pool, `SELECT mode='once' AND lookup_run_id IS NULL AND missing_title IS NOT TRUE AND last_planned_at IS NULL
		AND next_at=(SELECT next_at FROM lookup_targets) AND (SELECT count(*)=1 FROM lookup_runs) FROM app_discovery_plans`)
	_, err = s.pool.Exec(ctx, "UPDATE lookup_targets SET next_at=now(); UPDATE app_discovery_plans SET next_at=now()")
	check(t, err)
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if err := s.scheduleDiscovery(ctx); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	assertDB(t, s.pool, `SELECT mode='once' AND lookup_run_id=2 AND (SELECT count(*)=2 FROM lookup_runs)
		AND (SELECT count(*)=1 FROM lookup_runs WHERE state='queued') FROM app_discovery_plans`)
	assertDiscoveryLookupStatus(t, s, "pending")
	_, err = s.pool.Exec(ctx, `UPDATE lookup_runs SET retry_at=now()+interval '20 minutes',error_message='HTTP 429' WHERE id=2;
		UPDATE app_discovery_plans SET next_at=now()`)
	check(t, err)
	check(t, s.scheduleDiscovery(ctx))
	assertDiscoveryLookupStatus(t, s, "deferred")
	assertDB(t, s.pool, `SELECT mode='once' AND lookup_run_id=2 AND next_at=(SELECT retry_at FROM lookup_runs WHERE id=2)
		FROM app_discovery_plans`)
	completeDiscoveryLookup(t, s, 2, `{"resultCount":1,"results":[{"trackId":91,"kind":"software","trackName":"Caderno"}]}`)
	_, err = s.pool.Exec(ctx, "UPDATE app_discovery_plans SET next_at=now()")
	check(t, err)
	check(t, s.scheduleDiscovery(ctx))
	assertDiscoveryLookupStatus(t, s, "done")
	assertDB(t, s.pool, "SELECT mode='off' AND NOT missing_title AND last_search_count=1 FROM app_discovery_plans")
}

func TestDiscoveryLookupOutcomes(t *testing.T) {
	for _, tc := range []struct{ name, body, status string }{
		{"empty", `{"resultCount":0,"results":[]}`, "empty"},
		{"missing", `{"resultCount":1,"results":[{"trackId":91,"kind":"software"}]}`, "missing_title"},
		{"invalid", "{", "failed"},
		{"failed", "", "failed"},
		{"cancelled", "", "cancelled"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, ctx := lookupSearchService(t), t.Context()
			d := Discovery{91, "BR", "pt-BR", 1}
			_, err := catalog.TrackApps(ctx, s.pool, []int64{91})
			check(t, err)
			check(t, s.ConfigureDiscovery(ctx, "once", d))
			check(t, s.scheduleDiscovery(ctx))
			switch tc.name {
			case "failed":
				_, err = s.pool.Exec(ctx, "UPDATE lookup_runs SET state='failed'")
			case "cancelled":
				_, err = s.Catalog.Cancel(ctx, 1)
			default:
				completeDiscoveryLookup(t, s, 1, tc.body)
			}
			check(t, err)
			check(t, s.scheduleDiscovery(ctx))
			assertDiscoveryLookupStatus(t, s, tc.status)
			assertDB(t, s.pool, `SELECT mode='off' AND missing_title=$1 AND last_search_count=0
				AND NOT EXISTS(SELECT FROM search_runs) FROM app_discovery_plans`, tc.status == "missing_title")
		})
	}
}
