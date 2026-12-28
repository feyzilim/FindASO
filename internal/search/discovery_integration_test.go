package search

import (
	"bytes"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"findaso/internal/apple"
	"findaso/internal/archive"
	"findaso/internal/catalog"
)

func completeDiscoveryLookup(t *testing.T, s *Service, run int64, body string) {
	t.Helper()
	ctx := t.Context()
	check(t, pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		attempt, e := archive.BeginLookup(ctx, tx, run, "https://itunes.apple.com/lookup")
		if e != nil {
			return e
		}
		if e = archive.Save(ctx, tx, attempt, archive.Response{Status: 200, ReceivedAt: time.Now(), Body: []byte(body)}); e != nil {
			return e
		}
		_, e = tx.Exec(ctx, `UPDATE lookup_runs SET attempt_id=$1,state='processing',reuse_until=now()+interval '24h' WHERE id=$2`, attempt, run)
		return e
	}))
	check(t, s.Catalog.Process(ctx, run))
}

func TestDiscoveryFromLookupToRank(t *testing.T) {
	ctx, s := t.Context(), lookupSearchService(t)
	d := Discovery{TrackID: 91, Country: "US", Locale: "en-US", Limit: 1}
	_, err := catalog.TrackApps(ctx, s.pool, []int64{91, 72, 92})
	check(t, err)
	client := adsFetcher(func() (apple.AdsResponse, error) {
		return apple.AdsResponse{Response: apple.Response{Status: 200, Body: []byte(adsPage)}}, nil
	})
	at, err := s.Ads.Fetch(ctx, client, 1, testAdsToken, adsQuery)
	check(t, err)
	check(t, s.Ads.Process(ctx, at.RunID))
	// A narrow newer report should not hide a term from the previous month.
	q := adsQuery
	q.Month = "2025-02"
	q.Term = "music"
	newer, err := s.Ads.Fetch(ctx, adsFetcher(func() (apple.AdsResponse, error) {
		return apple.AdsResponse{Response: apple.Response{Status: 200, Body: []byte(`{"result":{"rows":[{"countryOrRegion":"US","month":"2025-02","genre":"GAMES","searchTerm":"music"}]}}`)}}, nil
	}), 1, testAdsToken, q)
	check(t, err)
	check(t, s.Ads.Process(ctx, newer.RunID))
	p, err := s.PreviewDiscovery(ctx, d)
	check(t, err)
	if p.TrackID != 91 || !p.MissingTitle || len(p.Candidates) != 0 {
		t.Fatal(p)
	}
	check(t, s.Schedule(ctx))
	assertDB(t, s.pool, `SELECT NOT EXISTS(SELECT FROM lookup_runs) AND NOT EXISTS(SELECT FROM app_discovery_plans)`)
	check(t, s.ConfigureDiscovery(ctx, "once", d))
	check(t, s.Schedule(ctx))
	check(t, s.ConfigureDiscovery(ctx, "once", d))
	assertDB(t, s.pool, `SELECT track_id=91 AND lookup_run_id=1 AND (SELECT ids=ARRAY[91]::bigint[] FROM lookup_runs)
        AND NOT EXISTS(SELECT FROM search_runs) FROM app_discovery_plans`)
	// Restart with one pending Lookup. The plan cannot expand to other IDs.
	s, err = New(s.pool, testApple{fetchFunc: s.apple.Fetch})
	check(t, err)
	check(t, s.Schedule(ctx))
	completeDiscoveryLookup(t, s, 1, `{"resultCount":1,"results":[{"trackId":91,"kind":"software","trackName":"PDF Scanner Pro"}]}`)
	p, err = s.PreviewDiscovery(ctx, d)
	check(t, err)
	if p.MissingTitle || p.Name != "PDF Scanner Pro" || len(p.Candidates) != 1 || p.Candidates[0].AdsMonth != adsQuery.Month || p.Candidates[0].Term != "pdf scanner" {
		t.Fatal(p)
	}
	for _, other := range []Discovery{{91, "US", "es-MX", 5}, {72, "US", "en-US", 5}, {91, "CA", "en-CA", 5}} {
		foreign, e := s.PreviewDiscovery(ctx, other)
		check(t, e)
		if len(foreign.Candidates) != 0 || !foreign.MissingTitle {
			t.Fatal(foreign)
		}
	}
	_, err = s.pool.Exec(ctx, "UPDATE app_discovery_plans SET next_at=now() WHERE mode<>'off'")
	check(t, err)
	var wg sync.WaitGroup
	for range 3 {
		wg.Go(func() {
			if e := s.scheduleDiscovery(ctx); e != nil {
				t.Error(e)
			}
		})
	}
	wg.Wait()
	assertDB(t, s.pool, `SELECT mode='off' AND next_at IS NULL AND last_search_count=1 AND NOT missing_title AND
        (SELECT count(*)=1 AND bool_and(reason='title_ads' AND score=74 AND ads_run_id=$1 AND track_id=91) FROM app_discovery_searches)
        AND (SELECT count(*)=1 AND bool_and(NOT active AND NOT auto_lookup AND result_limit=200) FROM search_watches)
        FROM app_discovery_plans`, at.RunID)
	var out bytes.Buffer
	check(t, s.DiscoveryHistory(ctx, d, &out))
	if !json.Valid(out.Bytes()) || !bytes.Contains(out.Bytes(), []byte(`"position":null`)) || !bytes.Contains(out.Bytes(), []byte(`"ads_month":"2025-01"`)) {
		t.Fatal(out.String())
	}
	_, err = s.fetch(ctx, 1)
	check(t, err)
	check(t, s.Process(ctx, 1))
	assertDiscoveryRank(t, s, d, 1, 1)
	// Reuse Lookup, and advance to new terms without touching prior watches.
	check(t, s.ConfigureDiscovery(ctx, "enable", d))
	check(t, s.Schedule(ctx))
	check(t, s.ConfigureDiscovery(ctx, "enable", d))
	check(t, s.Schedule(ctx))
	assertDB(t, s.pool, `SELECT mode='daily' AND next_at>now()+interval '23h' AND
        (SELECT count(*)=1 FROM lookup_runs) AND (SELECT count(*)=2 FROM app_discovery_searches)
        AND (SELECT count(distinct keyword_key)=2 FROM search_watches) FROM app_discovery_plans`)
	if s.ConfigureDiscovery(ctx, "once", d) == nil {
		t.Fatal("replaced a daily plan")
	}
	check(t, s.ConfigureDiscovery(ctx, "disable", d))
	assertDB(t, s.pool, `SELECT mode='off' AND next_at IS NULL FROM app_discovery_plans`)
	if _, err = s.pool.Exec(ctx, "DELETE FROM app_discovery_searches"); err == nil {
		t.Fatal("mutable provenance")
	}
}

func assertDiscoveryRank(t *testing.T, s *Service, d Discovery, run int64, position int) {
	t.Helper()
	var out bytes.Buffer
	check(t, s.DiscoveryHistory(t.Context(), d, &out))
	var history []struct {
		TrackID  int64 `json:"track_id"`
		Run      int64 `json:"run_id"`
		Position int
	}
	check(t, json.Unmarshal(out.Bytes(), &history))
	if len(history) != 1 || history[0].Run != run || history[0].TrackID != d.TrackID || history[0].Position != position ||
		bytes.Contains(out.Bytes(), []byte("matches")) || bytes.Contains(out.Bytes(), []byte("suggested_for")) {
		t.Fatal(out.String())
	}
}

func TestDiscoverySharedReceiptSeparateTargets(t *testing.T) {
	ctx, s := t.Context(), lookupSearchService(t)
	a, b := Discovery{91, "US", "en-US", 1}, Discovery{72, "US", "en-US", 1}
	_, err := catalog.TrackApps(ctx, s.pool, []int64{91, 72})
	check(t, err)
	// Simulate an existing batch requested by another feature.
	_, err = s.Catalog.Start(ctx, apple.LookupQuery{IDs: []int64{91, 72}, Country: "US"}, false)
	check(t, err)
	completeDiscoveryLookup(t, s, 1, `{"resultCount":2,"results":[{"trackId":91,"kind":"software","trackName":"Team Calendar: Garden"},{"trackId":72,"kind":"software","trackName":"Team Calendar: Travel"}]}`)
	for _, current := range []Discovery{a, b} {
		check(t, s.ConfigureDiscovery(ctx, "once", current))
		check(t, s.Schedule(ctx))
		check(t, s.Schedule(ctx))
		if current == a {
			_, err = s.fetch(ctx, 1)
			check(t, err)
			check(t, s.Process(ctx, 1))
			var out bytes.Buffer
			check(t, s.DiscoveryHistory(ctx, b, &out))
			var empty []any
			check(t, json.Unmarshal(out.Bytes(), &empty))
			if len(empty) > 0 {
				t.Fatal("leaked another app", out.String())
			}
			p, e := s.PreviewDiscovery(ctx, b)
			check(t, e)
			if len(p.Candidates) != 1 || p.Candidates[0].Term != "team calendar" {
				t.Fatal(p)
			}
		}
	}
	assertDB(t, s.pool, `SELECT (SELECT count(*)=1 FROM lookup_runs) AND (SELECT count(*)=1 FROM search_runs)
        AND (SELECT count(*)=2 AND count(distinct run_id)=1 FROM app_discovery_searches)
        AND (SELECT count(*)=2 FROM search_results)`)
	assertDiscoveryRank(t, s, a, 1, 1)
	assertDiscoveryRank(t, s, b, 1, 2)
	found := watchPage(t, s.pool, WatchQuery{Country: "US", Source: "automatic"}, 1)
	if len(found[0].Sources) != 1 || found[0].Sources[0] != "app" {
		t.Fatal(found)
	}
	watchPage(t, s.pool, WatchQuery{Country: "US", Source: "manual"}, 0)
	for _, d := range []Discovery{a, b} {
		var out bytes.Buffer
		check(t, s.DiscoveryList(ctx, d.TrackID, &out))
		var plans []struct {
			TrackID int64 `json:"track_id"`
		}
		check(t, json.Unmarshal(out.Bytes(), &plans))
		if len(plans) != 1 || plans[0].TrackID != d.TrackID {
			t.Fatal(out.String())
		}
		d.Limit = 50
		p, e := s.PreviewDiscovery(ctx, d)
		check(t, e)
		for _, c := range p.Candidates {
			if c.Term == "team calendar" || (d.TrackID == 91 && c.Term == "travel") || (d.TrackID == 72 && c.Term == "garden") {
				t.Fatal(p)
			}
		}
	}
}

func TestDiscoveryStopsWhileLookupPending(t *testing.T) {
	ctx, s := t.Context(), lookupSearchService(t)
	d := Discovery{91, "AT", "", 3}
	_, err := catalog.TrackApps(ctx, s.pool, []int64{91, 72})
	check(t, err)
	check(t, s.ConfigureDiscovery(ctx, "enable", d))
	check(t, s.Schedule(ctx))
	check(t, s.ConfigureDiscovery(ctx, "disable", d))
	check(t, s.Schedule(ctx))
	assertDB(t, s.pool, `SELECT mode='off' AND locale='de-DE' AND lookup_run_id IS NULL
        AND (SELECT state='queued' FROM lookup_runs) AND NOT EXISTS(SELECT FROM search_runs) FROM app_discovery_plans`)
	check(t, s.ConfigureDiscovery(ctx, "once", d))
	check(t, s.Schedule(ctx))
	_, err = s.Catalog.Cancel(ctx, 1)
	check(t, err)
	check(t, s.Schedule(ctx))
	assertDB(t, s.pool, `SELECT mode='off' AND last_search_count=0 AND NOT missing_title AND lookup_status='cancelled'
        AND (SELECT count(*)=1 FROM lookup_runs) AND NOT EXISTS(SELECT FROM search_runs) FROM app_discovery_plans`)
}

func TestDiscoveryRequiresOneActiveTarget(t *testing.T) {
	ctx, s := t.Context(), lookupSearchService(t)
	_, err := catalog.TrackApps(ctx, s.pool, []int64{91, 72})
	check(t, err)
	a, b := Discovery{91, "US", "", 1}, Discovery{72, "US", "", 2}
	check(t, s.ConfigureDiscovery(ctx, "enable", a))
	check(t, s.Schedule(ctx))
	check(t, s.ConfigureDiscovery(ctx, "enable", b))
	_, err = catalog.UntrackApp(ctx, s.pool, 91)
	check(t, err)
	for _, id := range []int64{0, -1, 91, 999} {
		invalid := Discovery{id, "US", "", 1}
		if _, err = s.PreviewDiscovery(ctx, invalid); err == nil {
			t.Fatal(invalid)
		}
		for _, mode := range []string{"once", "enable"} {
			if s.ConfigureDiscovery(ctx, mode, invalid) == nil {
				t.Fatal(mode, invalid)
			}
		}
	}
	_, err = catalog.TrackApps(ctx, s.pool, []int64{91})
	check(t, err)
	check(t, s.Schedule(ctx))
	assertDB(t, s.pool, `SELECT (SELECT count(*)=2 FROM app_discovery_plans) AND
        (SELECT mode='off' AND lookup_run_id IS NULL FROM app_discovery_plans WHERE track_id=91) AND
        (SELECT mode='daily' AND batch_size=2 AND lookup_run_id=2 FROM app_discovery_plans WHERE track_id=72) AND
        (SELECT count(*)=2 AND bool_and(cardinality(ids)=1) FROM lookup_runs) AND NOT EXISTS(SELECT FROM search_runs)`)
}

func TestDiscoveryPreservesRequestedLocale(t *testing.T) {
	ctx, s := t.Context(), lookupSearchService(t)
	_, err := catalog.TrackApps(ctx, s.pool, []int64{91})
	check(t, err)
	for i, tc := range []struct{ requested, effective string }{{"", "de-DE"}, {"en_gb", "en-GB"}} {
		d := Discovery{91, "AT", tc.requested, 1}
		check(t, s.ConfigureDiscovery(ctx, "once", d))
		check(t, s.Schedule(ctx))
		completeDiscoveryLookup(t, s, int64(i+1), `{"resultCount":1,"results":[{"trackId":91,"kind":"software","trackName":"Notizen"}]}`)
		check(t, s.Schedule(ctx))
		assertDB(t, s.pool, `SELECT p.requested_locale=$2 AND l.requested_locale=$2 AND w.requested_locale=$2 AND r.requested_locale=$2
			FROM app_discovery_plans p JOIN lookup_runs l USING(country,locale)
			JOIN search_watches w USING(country,locale) JOIN search_runs r ON r.watch_id=w.id
			WHERE p.locale=$1 AND p.country='AT'`, tc.effective, tc.requested)
	}
}
