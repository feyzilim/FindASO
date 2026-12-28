package search

import (
	"bytes"
	"encoding/json"
	"maps"
	"strings"
	"testing"
	"time"

	"findaso/internal/apple"
	"findaso/internal/catalog"
)

func TestDashboardEmpty(t *testing.T) {
	p := database(t)
	var out bytes.Buffer
	check(t, Dashboard(t.Context(), p, &out))
	var data map[string]json.RawMessage
	check(t, json.Unmarshal(out.Bytes(), &data))
	for _, key := range []string{"countries", "recent", "apps", "lookup_targets"} {
		if string(data[key]) != "[]" {
			t.Fatalf("wanted empty %s array, got %s", key, out.String())
		}
	}
	var counts map[string]int
	check(t, json.Unmarshal(data["counts"], &counts))
	if !maps.Equal(counts, map[string]int{"apps": 0, "searches": 0, "keywords": 0, "ranks": 0, "ads": 0, "countries": 0}) {
		t.Fatal(counts)
	}
	assertDB(t, p, `SELECT NOT EXISTS(SELECT FROM river_job) AND NOT EXISTS(SELECT FROM http_attempts)`)
}

func TestDashboardLocalSnapshot(t *testing.T) {
	ctx, s := t.Context(), lookupSearchService(t)
	q := apple.Query{Term: "notes", Country: "AT"}
	first := trackedSearch(t, s, q, 2, page)
	trackedSearch(t, s, q, 4, `{"resultCount":3,"results":[{"trackId":44},{"trackId":91},{"trackId":91}]}`)
	// Same normalized keyword, different storefront. Process the older receipt last.
	trackedSearch(t, s, apple.Query{Term: "NOTES", Country: "DE"}, 1, page)
	empty := trackedSearch(t, s, apple.Query{Term: "planner", Country: "AT"}, 5, `{"resultCount":0,"results":[]}`)
	trackedSearch(t, s, apple.Query{Term: "planner", Country: "US"}, 6, "{")
	apps, err := catalog.TrackApps(ctx, s.pool, []int64{44, 72, 91, 98})
	check(t, err)
	_, err = catalog.UntrackApp(ctx, s.pool, 44)
	check(t, err)
	at := time.Date(2020, 1, 7, 0, 0, 0, 0, time.UTC)
	sampleLookup(t, s.pool, at, "AT", "", `"trackName":"Notizen","artistName":"Studio","artworkUrl100":"https://example.test/icon","version":"2","primaryGenreName":"Tools","extra":"\u0000"`)
	sampleLookup(t, s.pool, at.Add(time.Hour), "AT", "", "")
	_, err = s.Catalog.Start(ctx, apple.LookupQuery{IDs: []int64{44, 91}, Country: "AT"}, true)
	check(t, err)
	check(t, s.Catalog.Pause(ctx, apple.LookupQuery{IDs: []int64{91}, Country: "AT"}))
	ads, err := s.Ads.Fetch(ctx, adsFetcher(func() (apple.AdsResponse, error) {
		return apple.AdsResponse{Response: apple.Response{Status: 200, Body: []byte(adsPage)}}, nil
	}), 1, testAdsToken, adsQuery)
	check(t, err)
	check(t, s.Ads.Process(ctx, ads.RunID))

	var out bytes.Buffer
	check(t, Dashboard(ctx, s.pool, &out))
	var data struct {
		Counts    map[string]int
		Countries []struct {
			Country  string
			Searches int
		}
		Recent []struct {
			RunID                 int64     `json:"run_id"`
			WatchID               int64     `json:"watch_id"`
			Count                 int       `json:"result_count"`
			ScheduledAt           time.Time `json:"scheduled_at"`
			Term, Country, Locale string
		}
		Apps    []map[string]any
		Targets []map[string]any `json:"lookup_targets"`
	}
	check(t, json.Unmarshal(out.Bytes(), &data))
	if !maps.Equal(data.Counts, map[string]int{"apps": 3, "searches": 4, "keywords": 2, "ranks": 7, "ads": 2, "countries": 2}) ||
		len(data.Countries) != 2 || data.Countries[0].Country != "AT" || data.Countries[0].Searches != 3 ||
		data.Countries[1].Country != "DE" || data.Countries[1].Searches != 1 {
		t.Fatal(out.String())
	}
	if len(data.Recent) != 4 || data.Recent[0].RunID != empty || data.Recent[3].RunID != first {
		t.Fatal(data.Recent)
	}
	if r := data.Recent[0]; r.WatchID == 0 || r.Term != "planner" || r.Country != "AT" || r.Locale != "de-DE" ||
		r.Count != 0 || r.ScheduledAt.IsZero() {
		t.Fatal(r)
	}
	if len(data.Apps) != 3 || data.Apps[1]["track_id"] != float64(72) {
		t.Fatal(data.Apps)
	}
	if !maps.Equal(data.Apps[0], map[string]any{
		"track_id": float64(91), "name": "Notizen", "artist": "Studio", "icon": "https://example.test/icon",
		"version": "2", "genre": "Tools", "updated_at": at.Format(time.RFC3339), "keywords": float64(2),
		"tracked_keywords": float64(0), "ranked_keywords": float64(1), "top_10_keywords": float64(1),
		"market_country": "AT", "market_locale": "de-DE",
	}) {
		t.Fatal(data.Apps[0])
	}
	if a := data.Apps[2]; a["track_id"] != float64(98) || a["keywords"] != float64(0) || a["name"] != "" ||
		a["tracked_keywords"] != float64(0) || a["ranked_keywords"] != float64(0) || a["top_10_keywords"] != float64(0) ||
		a["market_country"] != nil || a["market_locale"] != nil || a["updated_at"] != apps[3].CreatedAt.Format(time.RFC3339Nano) {
		t.Fatal(a)
	}
	// Daily Lookup schedules are independent of membership, even while in flight.
	if len(data.Targets) != 1 || !maps.Equal(data.Targets[0], map[string]any{
		"track_id": float64(44), "country": "AT", "locale": "de-DE", "active": true, "next_at": nil,
	}) {
		t.Fatal(data.Targets)
	}
	assertDB(t, s.pool, `SELECT (SELECT count(*) FROM http_attempts)=8 AND (SELECT count(*) FROM river_job)=12`)
}

func TestDashboardKeywordCounts(t *testing.T) {
	ctx, s := t.Context(), lookupSearchService(t)
	_, err := catalog.TrackApps(ctx, s.pool, []int64{91, 72})
	check(t, err)
	q := apple.Query{Term: "notes", Country: "AT", Locale: "de-DE"}
	other := apple.Query{Term: "NOTES", Country: "AT", Locale: "en-GB"}
	// The same app occurs twice. Its first position (10) counts, position 11 does not.
	boundary := `{"resultCount":12,"results":[` + strings.Repeat(`{"trackId":44},`, 9) +
		`{"trackId":91},{"trackId":72},{"trackId":91}]}`
	trackedSearch(t, s, q, 4, boundary)
	trackedSearch(t, s, q, 1, page) // Older receipt, processed later.
	trackedSearch(t, s, q, 5, "{")  // An invalid response does not replace a good one.
	trackedSearch(t, s, other, 2, boundary)
	planner := apple.Query{Term: "planner", Country: "US"}
	trackedSearch(t, s, planner, 2, page)
	trackedSearch(t, s, planner, 3, `{"resultCount":0,"results":[]}`)
	budget := apple.Query{Term: "budget", Country: "US"}
	trackedSearch(t, s, budget, 2, `{"resultCount":1,"results":[{"trackId":72}]}`)

	counts := func() map[int64][3]int64 {
		t.Helper()
		var out bytes.Buffer
		check(t, Dashboard(ctx, s.pool, &out))
		var data struct{ Apps []dashboardApp }
		check(t, json.Unmarshal(out.Bytes(), &data))
		result := make(map[int64][3]int64)
		for _, app := range data.Apps {
			result[app.TrackID] = [3]int64{app.TrackedKeywords, app.RankedKeywords, app.Top10Keywords}
		}
		return result
	}
	if got := counts(); !maps.Equal(got, map[int64][3]int64{91: {0, 1, 1}, 72: {0, 2, 1}}) {
		t.Fatal("latest positions or distinct keyword counts", got)
	}
	// The next German result is empty. The English result in the same
	// country still ranks both apps, with app 91 inside the top ten.
	trackedSearch(t, s, q, 6, `{"resultCount":0,"results":[]}`)
	if got := counts(); !maps.Equal(got, map[int64][3]int64{91: {0, 1, 1}, 72: {0, 2, 1}}) {
		t.Fatal("empty result replaced a different locale", got)
	}
	// Pending refreshes leave rankings intact. A watch remains associated
	// with a previously seen app even when its latest result is empty.
	for _, query := range []apple.Query{q, other, planner} {
		_, err = s.Start(ctx, query, Options{Every: MinInterval})
		check(t, err)
	}
	if got := counts(); !maps.Equal(got, map[int64][3]int64{91: {2, 1, 1}, 72: {2, 2, 1}}) {
		t.Fatal("active watches or missing ranks", got)
	}
	ticket, err := s.Start(ctx, budget, Options{Every: MinInterval})
	check(t, err)
	if got := counts(); got[91][0] != 2 || got[72][0] != 3 {
		t.Fatal("watch leaked to an unrelated app", got)
	}
	check(t, s.SetActive(ctx, ticket.WatchID, false))
	if got := counts(); got[72] != [3]int64{2, 2, 1} {
		t.Fatal("paused watch changed the rankings", got)
	}
}
