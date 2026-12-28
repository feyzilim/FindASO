package search

import (
	"encoding/json"
	"findaso/internal/apple"
	"findaso/internal/archive"
	"findaso/internal/catalog"
	"fmt"
	"github.com/jackc/pgx/v5"
	"strings"
	"testing"
	"time"
)

type firstSeenStats struct {
	Matches, Top10, Requests int
	Keywords                 int      `json:"new_keywords"`
	Rate                     *float64 `json:"matches_per_100"`
	TopRate                  *float64 `json:"top10_per_100"`
}
type firstItem struct {
	Track                 int64 `json:"track_id"`
	Run                   int64 `json:"run_id"`
	Term, Country, Locale string
	Position              int
	Top                   *time.Time `json:"first_top10_at"`
	Received              time.Time  `json:"received_at"`
}

func firstPage(t *testing.T, s *Service, sort string, limit, offset int, total int64) ([]firstItem, firstSeenStats) {
	t.Helper()
	page, err := FirstSeen(t.Context(), s.pool, limit, offset, sort)
	check(t, err)
	var stats firstSeenStats
	var items []firstItem
	check(t, json.Unmarshal(page.Stats, &stats))
	check(t, json.Unmarshal(page.Items, &items))
	if page.Total != total || items == nil || len(items) > limit {
		t.Fatalf("expected %d, got %+v: %s", total, items, page.Items)
	}
	return items, stats
}
func TestFirstSeenReceipts(t *testing.T) {
	ctx, s := t.Context(), lookupSearchService(t)
	_, stats := firstPage(t, s, "", 10, 0, 0)
	if stats.Rate != nil || stats.TopRate != nil {
		t.Fatal(stats)
	}
	_, err := catalog.TrackApps(ctx, s.pool, []int64{91})
	check(t, err)
	at := time.Now().UTC().Truncate(time.Second).Add(-time.Hour)
	first := loopMeasurement(t, s, "notes", "", "note", at, 200)
	loopMeasurement(t, s, "notes", "", "note", at, 200)
	second := loopMeasurement(t, s, "notes", "en-GB", "note", at, 200)
	loopMeasurement(t, s, "empty", "", "", at, 200)
	loopMeasurement(t, s, "network", "", "", at, 503)
	check(t, s.Process(ctx, first))
	items, stats := firstPage(t, s, "", 10, 0, 2)
	if len(items) != 2 || items[0].Run != second || items[1].Run != first || items[1].Locale != "pt-BR" || items[0].Locale != "en-GB" ||
		stats.Keywords != 3 || stats.Matches != 2 || stats.Top10 != 2 || stats.Requests != 5 || stats.Rate == nil || *stats.Rate != 40 {
		t.Fatal(items, stats)
	}
	// Late arrival from before the 24h window, outside top ten.
	body := `{"resultCount":12,"results":[`
	for i := 1; i <= 10; i++ {
		body += fmt.Sprintf(`{"trackId":%d},`, i)
	}
	body += `{"trackId":91},{"trackId":91}]}`
	old := trackedSearch(t, s, apple.Query{Term: "NOTES", Country: "BR"}, 1, body)
	check(t, s.Process(ctx, old))
	items, stats = firstPage(t, s, "-position", 1, 0, 2)
	if len(items) != 1 || items[0].Run != old || items[0].Position != 11 || items[0].Top == nil || !items[0].Top.Equal(at) || items[0].Received.Year() != 2020 ||
		stats.Matches != 1 || stats.Top10 != 2 || stats.Keywords != 2 || stats.Requests != 5 || stats.Rate == nil || *stats.Rate != 20 || stats.TopRate == nil || *stats.TopRate != 40 {
		t.Fatal(items, stats)
	}
	eleven := 11
	filtered, err := FilteredFirstSeen(ctx, s.pool, 1, 0, "-popularity_score", KeywordFilters{Rank: MetricRange{Min: &eleven}, Difficulty: MetricRange{Unknown: true}})
	check(t, err)
	check(t, json.Unmarshal(filtered.Stats, &stats))
	if filtered.Total != 1 || stats.Top10 != 2 || stats.Matches != 1 {
		t.Fatal(filtered.Total, stats)
	}
	items, _ = firstPage(t, s, "-received_at", 1, 1, 2)
	if len(items) != 1 || items[0].Run != old {
		t.Fatal(items)
	}
	for _, sort := range []string{"popularity_score", "-difficulty_score", "first_top10_at"} {
		items, stats = firstPage(t, s, sort, 10, 3, 2)
		if len(items) != 0 || stats.Matches != 1 {
			t.Fatal(items, stats)
		}
	}
	_, err = catalog.UntrackApp(ctx, s.pool, 91)
	check(t, err)
	_, stats = firstPage(t, s, "", 10, 0, 0)
	if stats.Matches != 0 || stats.Keywords != 2 || stats.Rate == nil || *stats.Rate != 0 {
		t.Fatal(stats)
	}
	_, err = catalog.TrackApps(ctx, s.pool, []int64{91, 1})
	check(t, err)
	items, _ = firstPage(t, s, "position", 10, 0, 3)
	if len(items) != 3 || items[2].Run != old || items[2].Track != 91 {
		t.Fatal(items)
	}
}

func TestFirstSeenValidation(t *testing.T) {
	for _, sort := range []string{"--position", "-", "position desc", strings.Repeat("x", 1000)} {
		if _, err := FirstSeen(t.Context(), nil, 20, 0, sort); err != ErrFirstSeenQuery {
			t.Fatal(err)
		}
	}
}

func TestFirstSeenPhysicalBudget(t *testing.T) {
	s := lookupSearchService(t)
	ctx := t.Context()
	_, err := catalog.TrackApps(ctx, s.pool, []int64{91})
	check(t, err)
	at := time.Now().Add(-time.Hour)
	loopMeasurement(t, s, "one", "", "note", at, 200)
	sampleLookup(t, s.pool, at, "BR", "", "")
	ticket, err := s.Ads.Fetch(ctx, adsFetcher(func() (apple.AdsResponse, error) {
		return apple.AdsResponse{Response: apple.Response{Status: 200, Body: []byte(adsPage)}}, nil
	}), 1, testAdsToken, adsQuery)
	check(t, err)
	check(t, s.Ads.Process(ctx, ticket.RunID))
	_, stats := firstPage(t, s, "", 1, 0, 1)
	if stats.Requests != 2 || stats.Rate == nil || *stats.Rate != 50 {
		t.Fatal(stats)
	}
}

func TestFirstSeenFutureReceipt(t *testing.T) {
	s := lookupSearchService(t)
	ctx := t.Context()
	_, err := catalog.TrackApps(ctx, s.pool, []int64{91})
	check(t, err)
	run := loopMeasurement(t, s, "clock", "", "note", time.Now().Add(time.Hour), 200)
	check(t, pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		attempt, err := archive.Begin(ctx, tx, run, "https://example.invalid/search")
		if err != nil {
			return err
		}
		return archive.Save(ctx, tx, attempt, archive.Response{Status: 503, ReceivedAt: time.Now().Add(-time.Hour)})
	}))
	_, stats := firstPage(t, s, "", 10, 0, 0)
	if stats.Requests != 1 || stats.Keywords != 0 || stats.Matches != 0 {
		t.Fatal(stats)
	}
}
