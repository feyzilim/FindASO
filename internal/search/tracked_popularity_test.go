package search

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"findaso/internal/apple"
	"findaso/internal/catalog"
)

func TestTrackedRankingsLocalPopularity(t *testing.T) {
	ctx, s := t.Context(), lookupSearchService(t)
	_, err := catalog.TrackApps(ctx, s.pool, []int64{72})
	check(t, err)
	for _, q := range []apple.Query{
		{Country: "US", Locale: "en-US", Term: "pdf  scanner"},
		{Country: "US", Locale: "es-MX", Term: "PDF scanner"},
		{Country: "CA", Locale: "en-CA", Term: "PDF Scanner"},
		{Country: "US", Locale: "en-US", Term: "notes"},
	} {
		trackedSearch(t, s, q, 1, page)
	}
	save := func(month string, limit int, body string) int64 {
		t.Helper()
		q := adsQuery
		q.Month, q.Limit = month, limit
		client := adsFetcher(func() (apple.AdsResponse, error) {
			body = strings.ReplaceAll(body, adsQuery.Month, month)
			return apple.AdsResponse{Response: apple.Response{Status: 200, Body: []byte(body)}}, nil
		})
		ticket, err := s.Ads.Fetch(ctx, client, 1, testAdsToken, q)
		check(t, err)
		check(t, s.Ads.Process(ctx, ticket.RunID))
		return ticket.RunID
	}
	verify := func(id int64, score string) {
		t.Helper()
		var out bytes.Buffer
		check(t, TrackedRankings(ctx, s.pool, &out, 72))
		var rows []struct {
			Country, Term string
			Position      int
			RunID         int64           `json:"popularity_run_id"`
			Month         string          `json:"popularity_month"`
			Genre         string          `json:"popularity_genre"`
			Rank          int             `json:"popularity_rank_in_genre"`
			Score         json.RawMessage `json:"popularity_score"`
		}
		check(t, json.Unmarshal(out.Bytes(), &rows))
		if len(rows) != 4 {
			t.Fatal("lost or duplicated rankings", out.String())
		}
		for _, row := range rows {
			if row.Position != 2 {
				t.Fatal("popularity changed the app position", row)
			}
			if row.Country == "CA" || row.Term == "notes" {
				if row.RunID != 0 || row.Month != "" || row.Genre != "" || row.Rank != 0 || string(row.Score) != "null" {
					t.Fatal("unrelated country or term matched", row)
				}
			} else if row.RunID != id || row.Month != adsQuery.Month || row.Genre != "BUSINESS" || row.Rank != 12 || string(row.Score) != score {
				t.Fatal("unexpected popularity", row)
			}
		}
	}
	// The fixture has two genres. Preserve the first and keep both locales.
	verify(save(adsQuery.Month, 5, adsPage), "74")
	// A newer receipt for the same month may omit the score. A late backfill
	// for an older month must never replace the newer month's observation.
	latest := save(adsQuery.Month, 6, strings.Replace(adsPage, `"searchPopularity1to100":74,`, "", 1))
	save("2024-12", 5, adsPage)
	verify(latest, "null")
	assertDB(t, s.pool, `SELECT (SELECT count(*) FROM http_attempts)=7 AND (SELECT count(*) FROM river_job)=11`)
}
