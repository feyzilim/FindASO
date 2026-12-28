package search

import (
	"bytes"
	"encoding/json"
	"testing"

	"findaso/internal/apple"
	"findaso/internal/catalog"
)

// Older deployments may retain CSV observations. They must survive an upgrade
// without becoming measurements or being returned as an alternate score.
func TestPopularityUsesOnlySearchTermPopularity(t *testing.T) {
	ctx, s := t.Context(), lookupSearchService(t)
	_, err := catalog.TrackApps(ctx, s.pool, []int64{72})
	check(t, err)
	_, err = s.pool.Exec(ctx, `WITH imported AS (
 INSERT INTO astro_imports(country,observed_on,payload,digest)
 VALUES('US','2025-02-01','fixture',sha256('fixture'::bytea))
 RETURNING id,country,observed_on)
 INSERT INTO astro_popularity(import_id,country,observed_on,keyword_key,term,score)
 SELECT id,country,observed_on,'pdf scanner','pdf scanner',27 FROM imported`)
	check(t, err)
	d := Discovery{72, "US", "en-US", 10}
	tickets, err := s.Catalog.Start(ctx, apple.LookupQuery{IDs: []int64{72}, Country: d.Country, Locale: d.Locale}, false)
	check(t, err)
	completeDiscoveryLookup(t, s, tickets[0].RunID, `{"resultCount":1,"results":[{"trackId":72,"kind":"software","trackName":"PDF Scanner"}]}`)
	preview := func(want string) {
		p, err := s.PreviewDiscovery(ctx, d)
		check(t, err)
		data, err := json.Marshal(p)
		check(t, err)
		if bytes.Contains(data, []byte("astro_")) {
			t.Fatal(string(data))
		}
		for _, c := range p.Candidates {
			if c.Term == "pdf scanner" {
				score, err := json.Marshal(c.Score)
				check(t, err)
				if string(score) != want {
					t.Fatal(c)
				}
				return
			}
		}
		t.Fatal("missing preview term")
	}
	preview("null")
	id := trackedSearch(t, s, apple.Query{Country: d.Country, Locale: d.Locale, Term: "PDF scanner"}, 1, page)
	_, err = s.pool.Exec(ctx, "INSERT INTO app_discovery_searches(track_id,run_id,reason) VALUES(72,$1,'title')", id)
	check(t, err)
	verify := func(want string) {
		t.Helper()
		var out bytes.Buffer
		for _, read := range []func() error{
			func() error { return List(ctx, s.pool, &out) },
			func() error { return TrackedRankings(ctx, s.pool, &out, 72) },
			func() error { return Ranks(ctx, s.pool, &out, 72, 10) },
			func() error { return s.DiscoveryHistory(ctx, d, &out) },
		} {
			out.Reset()
			check(t, read())
			var rows []struct {
				Score json.RawMessage `json:"popularity_score"`
			}
			check(t, json.Unmarshal(out.Bytes(), &rows))
			if len(rows) != 1 || string(rows[0].Score) != want || bytes.Contains(out.Bytes(), []byte("astro_")) {
				t.Fatal(out.String())
			}
		}
	}
	verify("null")
	report, err := s.Ads.Fetch(ctx, adsFetcher(func() (apple.AdsResponse, error) {
		return apple.AdsResponse{Response: apple.Response{Status: 200, Body: []byte(adsPage)}}, nil
	}), 1, testAdsToken, adsQuery)
	check(t, err)
	check(t, s.Ads.Process(ctx, report.RunID))
	verify("74")
	assertDB(t, s.pool, `SELECT count(*)=1 AND max(score)=27 FROM astro_popularity`)
}
