package search

import (
	"bytes"
	"encoding/json"
	"fmt"
	"testing"

	"findaso/internal/apple"
	"findaso/internal/catalog"
)

func TestDiscoveryFromSelectedLookupDescription(t *testing.T) {
	ctx, s := t.Context(), lookupSearchService(t)
	d := Discovery{TrackID: 91, Country: "US", Locale: "en-US", Limit: 50}
	_, err := catalog.TrackApps(ctx, s.pool, []int64{72, 91, 93})
	check(t, err)
	report, err := s.Ads.Fetch(ctx, adsFetcher(func() (apple.AdsResponse, error) {
		return apple.AdsResponse{Response: apple.Response{Status: 200, Body: []byte(adsPage)}}, nil
	}), 1, testAdsToken, adsQuery)
	check(t, err)
	check(t, s.Ads.Process(ctx, report.RunID))

	lookup := func(q apple.LookupQuery, body string) {
		t.Helper()
		tickets, err := s.Catalog.Start(ctx, q, false)
		check(t, err)
		completeDiscoveryLookup(t, s, tickets[0].RunID, body)
	}
	lookup(apple.LookupQuery{IDs: []int64{72, 91, 93}, Country: "US", Locale: "en-US"}, `{"resultCount":3,"results":[
		{"trackId":72,"kind":"software","trackName":"Cycling","description":"Bike routes. Bike routes."},
		{"trackId":91,"kind":"software","trackName":"Kitchen Journal","description":"Kitchen journal. Kitchen journal. Meal planner. Meal planner. PDF scanner."},
		{"trackId":93,"kind":"software","description":"Photo editor. Photo editor."}
	]}`)
	// Newer observations share either the storefront or the locale with the target.
	lookup(apple.LookupQuery{IDs: []int64{91}, Country: "US", Locale: "es-MX"}, `{"resultCount":1,"results":[
		{"trackId":91,"kind":"software","trackName":"Kitchen Journal","description":"Mapa lunar. Mapa lunar."}
	]}`)
	lookup(apple.LookupQuery{IDs: []int64{91}, Country: "JP", Locale: "en-US"}, `{"resultCount":1,"results":[
		{"trackId":91,"kind":"software","trackName":"Kitchen Journal","description":"Travel guide. Travel guide."}
	]}`)
	missing, err := s.PreviewDiscovery(ctx, Discovery{93, "US", "en-US", 50})
	check(t, err)
	if !missing.MissingTitle || len(missing.Candidates) != 0 {
		t.Fatal(missing)
	}

	assertOrigins := func(rows []candidate) {
		t.Helper()
		found := make(map[string]candidate)
		for _, c := range rows {
			key := apple.KeywordKey(c.Term)
			if c.Term != key {
				t.Fatalf("expected lowercase %q, got %q", key, c.Term)
			}
			switch key {
			case "bike routes", "photo editor", "mapa lunar", "travel guide":
				t.Fatalf("candidate from a different Lookup context: %+v", c)
			}
			if _, duplicate := found[key]; duplicate {
				t.Fatalf("duplicate candidate %q", key)
			}
			found[key] = c
		}
		if found["kitchen journal"].Reason != "title" {
			t.Fatal(rows)
		}
		if c := found["meal planner"]; c.Reason != "description" || c.Score != nil || c.AdsRunID != 0 || c.AdsMonth != "" {
			t.Fatal(rows)
		}
		if c := found["pdf scanner"]; c.Reason != "description_ads" || c.Score == nil || *c.Score != 74 ||
			c.AdsRunID != report.RunID || c.AdsMonth != adsQuery.Month {
			t.Fatal(rows)
		}
	}
	p, err := s.PreviewDiscovery(ctx, d)
	check(t, err)
	assertOrigins(p.Candidates)
	assertDB(t, s.pool, `SELECT NOT EXISTS(SELECT FROM search_runs)`)

	check(t, s.ConfigureDiscovery(ctx, "once", d))
	check(t, s.Schedule(ctx))
	check(t, s.Schedule(ctx))
	var out bytes.Buffer
	check(t, s.DiscoveryHistory(ctx, d, &out))
	var history []candidate
	check(t, json.Unmarshal(out.Bytes(), &history))
	assertOrigins(history)
	p, err = s.PreviewDiscovery(ctx, d)
	check(t, err)
	if len(p.Candidates) != 0 || p.MissingTitle {
		t.Fatal(p)
	}
}

func TestDiscoveryUsesLatestTurkishSpellingWithoutRepeatingSearch(t *testing.T) {
	ctx, s := t.Context(), lookupSearchService(t)
	d := Discovery{TrackID: 91, Country: "TR", Locale: "tr", Limit: 1}
	_, err := catalog.TrackApps(ctx, s.pool, []int64{91})
	check(t, err)
	page := func(month, term string, score int) int64 {
		q := apple.PopularityQuery{Country: "TR", Month: month, Limit: 5}
		ticket, err := s.Ads.Fetch(ctx, adsFetcher(func() (apple.AdsResponse, error) {
			body := fmt.Sprintf(`{"result":{"rows":[{"month":%q,"countryOrRegion":"TR","genre":"HEALTH_FITNESS","searchTerm":%q,"searchPopularity1to100":%d}]}}`, month, term, score)
			return apple.AdsResponse{Response: apple.Response{Status: 200, Body: []byte(body)}}, nil
		}), 1, testAdsToken, q)
		check(t, err)
		check(t, s.Ads.Process(ctx, ticket.RunID))
		return ticket.RunID
	}
	page("2025-01", "KAN BASINCI", 95)
	newer := page("2025-02", "kan basıncı", 33)
	check(t, s.ConfigureDiscovery(ctx, "once", d))
	check(t, s.Schedule(ctx))
	completeDiscoveryLookup(t, s, 1, `{"resultCount":1,"results":[{"trackId":91,"kind":"software","trackName":"Ölçüm","description":"KAN BASINCI. Kan basıncı."}]}`)
	p, err := s.PreviewDiscovery(ctx, d)
	check(t, err)
	if !p.HasDescription || len(p.Candidates) != 1 || p.Candidates[0].AdsRunID != newer || p.Candidates[0].Term != "kan basıncı" {
		t.Fatal(p)
	}
	check(t, s.Schedule(ctx))
	assertDB(t, s.pool, `SELECT score=33 AND ads_run_id=$1 AND reason='description_ads' FROM app_discovery_searches`, newer)
	page("2025-03", "KAN BASINCI", 64)
	p, err = s.PreviewDiscovery(ctx, d)
	check(t, err)
	if len(p.Candidates) != 1 || p.Candidates[0].Term != "ölçüm" {
		t.Fatal("repeated a prior Turkish query", p)
	}
}
