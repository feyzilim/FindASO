package search

import (
	"bytes"
	"encoding/json"
	"testing"

	"findaso/internal/apple"
	"findaso/internal/catalog"
)

func TestWatchScoreFiltersBeforePagination(t *testing.T) {
	ctx, s := t.Context(), lookupSearchService(t)
	terms := []string{"teste", "mobile", "studio", "unknown"}
	for i, term := range terms {
		id := trackedSearch(t, s, apple.Query{Country: "BR", Term: term}, 1, page)
		// Ten unique competitors. The first nine have a known empty
		// subtitle and the tenth is missing from the measurement.
		_, err := s.pool.Exec(ctx, `INSERT INTO search_difficulty(run_id,formula,difficulty,difficulty_max,evidence)
			SELECT $1,2,20,55,jsonb_build_object('rivals',jsonb_agg(jsonb_build_object(
			'track_id',i,'competition',$2::int,'subtitle',CASE WHEN i < 10 THEN '' END) ORDER BY i))
			FROM generate_series(1,10) i`, id, []int{25, 26, 91, 12}[i])
		check(t, err)
	}
	ticket, err := s.Ads.FetchKeywords(ctx, keywordAnswer(5), testAdsCookie, apple.KeywordQuery{App: 42, Country: "BR", Terms: terms[:3]})
	check(t, err)
	check(t, s.Ads.Process(ctx, ticket.RunID))
	five, six, max, zero := 5, 6, 26, 0
	q := WatchQuery{Country: "BR", Filters: KeywordFilters{Popularity: MetricRange{Min: &five}, Difficulty: MetricRange{Max: &max}}, Limit: 1, Sort: "-difficulty_score"}
	for i, term := range []string{"mobile", "teste"} {
		q.Offset = i
		res, err := ListWatches(ctx, s.pool, q)
		check(t, err)
		var row []struct {
			Term    string
			Score   *int `json:"popularity_score"`
			Missing int  `json:"difficulty_missing_subtitles"`
		}
		check(t, json.Unmarshal(res.Items, &row))
		if res.Total != 2 || len(row) != 1 || row[0].Term != term || row[0].Score == nil || *row[0].Score != 5 || row[0].Missing != 1 {
			t.Fatal(res.Total, string(res.Items))
		}
	}
	q.Offset = 10
	if len(watchPage(t, s.pool, q, 2)) != 0 {
		t.Fatal("past end")
	}
	watchPage(t, s.pool, WatchQuery{Filters: KeywordFilters{Popularity: MetricRange{Unknown: true}}}, 1)
	watchPage(t, s.pool, WatchQuery{Filters: KeywordFilters{Popularity: MetricRange{Min: &six}}}, 0)
	watchPage(t, s.pool, WatchQuery{Filters: KeywordFilters{Popularity: MetricRange{Min: &zero}}}, 3)
	watchPage(t, s.pool, WatchQuery{Filters: KeywordFilters{Difficulty: MetricRange{Max: &max}}, Sort: "popularity_score"}, 3)
	watchPage(t, s.pool, WatchQuery{Filters: KeywordFilters{Difficulty: MetricRange{Max: &zero}}}, 0)
	watchPage(t, s.pool, WatchQuery{Filters: KeywordFilters{Popularity: MetricRange{Unknown: true}, Difficulty: MetricRange{Max: &max}}}, 1)
}

func TestWatchRankFilters(t *testing.T) {
	ctx, s := t.Context(), lookupSearchService(t)
	_, err := catalog.TrackApps(ctx, s.pool, []int64{72, 91})
	check(t, err)
	q := apple.Query{Country: "BR", Term: "teste"}
	trackedSearch(t, s, q, 1, page)
	trackedSearch(t, s, apple.Query{Country: "BR", Term: "other"}, 1, `{"resultCount":2,"results":[{"trackId":111},{"trackId":72}]}`)
	trackedSearch(t, s, apple.Query{Country: "BR", Term: "empty"}, 1, `{"resultCount":0,"results":[]}`)
	one, two := 1, 2
	filter := WatchQuery{Limit: 1, Sort: "position", Filters: KeywordFilters{Rank: MetricRange{Min: &one, Max: &two}, Popularity: MetricRange{Unknown: true}}}
	result, err := ListWatches(ctx, s.pool, filter)
	check(t, err)
	var rows []struct {
		Position int
		ID       string `json:"rank_app_id"`
	}
	check(t, json.Unmarshal(result.Items, &rows))
	if result.Total != 2 || len(rows) != 1 || rows[0].ID != "91" || rows[0].Position != 1 {
		t.Fatal(string(result.Items))
	}
	filter.Offset = 1
	if got := watchPage(t, s.pool, filter, 2); len(got) != 1 || got[0].Term != "other" {
		t.Fatal(got)
	}
	filter.Offset = 0
	filter.Filters.Rank.Min = &two
	watchPage(t, s.pool, filter, 1)
	_, err = catalog.UntrackApp(ctx, s.pool, 91)
	check(t, err)
	watchPage(t, s.pool, filter, 2)
	trackedSearch(t, s, q, 3, `{"resultCount":0,"results":[]}`)
	watchPage(t, s.pool, filter, 1)
	watchPage(t, s.pool, WatchQuery{Filters: KeywordFilters{Rank: MetricRange{Unknown: true}}}, 2)
}

func TestFilterRankHistoryBeforeLimit(t *testing.T) {
	ctx, s := t.Context(), lookupSearchService(t)
	wanted := trackedSearch(t, s, apple.Query{Country: "BR", Term: "câmera"}, 1, page)
	trackedSearch(t, s, apple.Query{Country: "BR", Term: "câmera pro"}, 2, `{"resultCount":1,"results":[{"trackId":72}]}`)
	trackedSearch(t, s, apple.Query{Country: "BR", Term: "mobile"}, 3, page)
	trackedSearch(t, s, apple.Query{Country: "US", Term: "câmera"}, 4, page)
	two := 2
	q := RankQuery{Country: "BR", Text: "CÂMERA", Filters: KeywordFilters{
		Rank: MetricRange{Min: &two, Max: &two}, Popularity: MetricRange{Unknown: true}, Difficulty: MetricRange{Unknown: true},
	}}
	for _, market := range [][2]string{{"br", ""}, {"", "pt-BR"}, {"BR", "pt-BR"}} {
		q.Country, q.Locale = market[0], market[1]
		var out bytes.Buffer
		check(t, FilteredRanks(ctx, s.pool, &out, 72, 1, q))
		var rows []trackedRank
		check(t, json.Unmarshal(out.Bytes(), &rows))
		if len(rows) != 1 || rows[0].RunID != wanted {
			t.Fatal(market, out.String())
		}
	}
}

func TestWatchAppFilter(t *testing.T) {
	ctx, s := t.Context(), lookupSearchService(t)
	_, err := catalog.TrackApps(ctx, s.pool, []int64{91, 72})
	check(t, err)
	market := apple.Query{Country: "BR", Term: "both"}
	trackedSearch(t, s, market, 1, page)
	trackedSearch(t, s, apple.Query{Country: "BR", Term: "other"}, 1, `{"resultCount":1,"results":[{"trackId":91}]}`)
	trackedSearch(t, s, apple.Query{Country: "TR", Term: "single"}, 1, `{"resultCount":1,"results":[{"trackId":72}]}`)
	// A pending refresh must not replace the latest successful result.
	_, err = s.Start(ctx, market, Options{Every: MinInterval})
	check(t, err)
	q := WatchQuery{View: "search", Limit: 1, Sort: "position", Filters: KeywordFilters{TrackID: 72}}
	if items := watchPage(t, s.pool, q, 2); len(items) != 1 || items[0].Term != "single" {
		t.Fatal(items)
	}
	q.Offset = 1
	result, err := ListWatches(ctx, s.pool, q)
	check(t, err)
	var rows []struct {
		Term     string
		Position int
		ID       string `json:"rank_app_id"`
	}
	check(t, json.Unmarshal(result.Items, &rows))
	if result.Total != 2 || len(rows) != 1 || rows[0].Term != "both" || rows[0].Position != 2 || rows[0].ID != "72" {
		t.Fatal(result.Total, rows)
	}
	q.Offset = 0
	one := 1
	q.Country = "BR"
	q.Filters.Rank = MetricRange{Max: &one}
	watchPage(t, s.pool, q, 0)
	q.Filters.Rank = MetricRange{Unknown: true}
	if got := watchPage(t, s.pool, q, 1); got[0].Term != "other" {
		t.Fatal(got)
	}
	q.View = "tracking"
	q.Filters.Rank = MetricRange{}
	watchPage(t, s.pool, q, 1)
	first, err := FilteredFirstSeen(ctx, s.pool, 10, 0, "position", KeywordFilters{TrackID: 72, Rank: MetricRange{Max: &one}})
	check(t, err)
	var hits []firstItem
	check(t, json.Unmarshal(first.Items, &hits))
	if first.Total != 1 || len(hits) != 1 || hits[0].Track != 72 || hits[0].Term != "single" {
		t.Fatal(first.Total, hits)
	}
	_, err = catalog.UntrackApp(ctx, s.pool, 72)
	check(t, err)
	watchPage(t, s.pool, q, 0)
}
