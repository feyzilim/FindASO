package search

import (
	"bytes"
	"encoding/json"
	"findaso/internal/apple"
	"findaso/internal/catalog"
	"strings"
	"testing"
)

func TestPopularityAfterDiscovery(t *testing.T) {
	ctx, s := t.Context(), lookupSearchService(t)
	_, err := catalog.TrackApps(ctx, s.pool, []int64{72})
	check(t, err)
	d := Discovery{72, "US", "en-US", 10}
	for _, term := range []string{"pdf scanner", "other"} {
		id := trackedSearch(t, s, apple.Query{Term: term, Country: "US", Locale: "en-US"}, 1, page)
		_, err = s.pool.Exec(ctx, "INSERT INTO app_discovery_searches(track_id,run_id,reason) VALUES(72,$1,'title')", id)
		check(t, err)
	}
	verify := func(want string) {
		var out bytes.Buffer
		check(t, s.DiscoveryHistory(ctx, d, &out))
		var rows []struct {
			Term    string
			Score   *int
			Current *int   `json:"popularity_score"`
			Status  string `json:"popularity_status"`
		}
		check(t, json.Unmarshal(out.Bytes(), &rows))
		if len(rows) != 2 {
			t.Fatal(out.String())
		}
		for _, r := range rows {
			if r.Score != nil {
				t.Fatal("changed original discovery")
			}
			if r.Term == "other" && (r.Status != want || r.Current != nil) {
				t.Fatal(out.String())
			}
			if r.Term == "pdf scanner" && want == "not_listed" && (r.Current == nil || *r.Current != 5 || r.Status != "measured") {
				t.Fatal(out.String())
			}
		}
	}
	verify("unknown")
	save := func(q apple.PopularityQuery, body string) {
		ticket, err := s.Ads.Fetch(ctx, adsFetcher(func() (apple.AdsResponse, error) {
			return apple.AdsResponse{Response: apple.Response{Status: 200, Body: []byte(body)}}, nil
		}), 1, testAdsToken, q)
		check(t, err)
		check(t, s.Ads.Process(ctx, ticket.RunID))
	}
	q := adsQuery
	q.Limit = 5000
	q.Term = "pdf scanner"
	body := strings.NewReplacer("totalCount\":7", "totalCount\":2", "1to100\":74", "1to100\":5").Replace(adsPage)
	save(q, body)
	verify("unknown")
	q.Term = ""
	q.Offset = 5000
	save(q, `{"result":{"rows":[]}}`)
	verify("unknown")
	q.Offset = 0
	q.Month = "2025-02"
	save(q, strings.ReplaceAll(strings.ReplaceAll(body, "2025-01", q.Month), `"totalCount":2`, `"pageSize":2`))
	verify("unknown")
	q.Offset = 2
	save(q, `{"result":{"rows":[]}}`)
	verify("not_listed")
}
