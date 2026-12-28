package search

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"findaso/internal/apple"
	"findaso/internal/archive"
	"findaso/internal/catalog"
)

func TestTrackedAppMembership(t *testing.T) {
	ctx, p := t.Context(), database(t)
	for _, bad := range [][]int64{nil, {15, 0}, {15, -1}} {
		if _, err := catalog.TrackApps(ctx, p, bad); err == nil {
			t.Fatal("accepted invalid batch", bad)
		}
	}
	if _, err := catalog.UntrackApp(ctx, p, 15); err == nil {
		t.Fatal("removed unknown ID")
	}
	empty, err := catalog.TrackedApps(ctx, p)
	check(t, err)
	if empty == nil || len(empty) != 0 {
		t.Fatal("expected an empty list", empty)
	}
	ids := []int64{91, 72, 91}
	added, err := catalog.TrackApps(ctx, p, ids)
	check(t, err)
	if !slices.Equal(ids, []int64{91, 72, 91}) || len(added) != 2 || added[0].TrackID != 72 || added[1].TrackID != 91 {
		t.Fatal(ids, added)
	}
	again, err := catalog.TrackApps(ctx, p, ids)
	check(t, err)
	if !slices.Equal(added, again) {
		t.Fatal("repeated add changed membership", added, again)
	}
	off, err := catalog.UntrackApp(ctx, p, 91)
	check(t, err)
	twice, err := catalog.UntrackApp(ctx, p, 91)
	check(t, err)
	list, err := catalog.TrackedApps(ctx, p)
	check(t, err)
	if off != twice || off.Active || !slices.Equal(list, added[:1]) {
		t.Fatal(off, twice, list)
	}
	restored, err := catalog.TrackApps(ctx, p, []int64{91})
	check(t, err)
	if len(restored) != 1 || !restored[0].Active || !restored[0].CreatedAt.Equal(added[1].CreatedAt) ||
		restored[0].UpdatedAt.Before(off.UpdatedAt) {
		t.Fatal(restored)
	}
	assertDB(t, p, `SELECT (SELECT count(*) FROM tracked_apps)=2 AND NOT EXISTS(SELECT FROM river_job)
		AND NOT EXISTS(SELECT FROM http_attempts) AND NOT EXISTS(SELECT FROM lookup_targets)
		AND NOT has_table_privilege('tracked_apps','DELETE')
		AND NOT has_column_privilege('tracked_apps','track_id','UPDATE')
		AND NOT has_column_privilege('tracked_apps','created_at','UPDATE')`)
}

func TestTrackedAppsOverlapAndLocalNames(t *testing.T) {
	ctx, p := t.Context(), database(t)
	var wg sync.WaitGroup
	for _, ids := range [][]int64{{91, 72}, {72, 91}, {72, 55}, {91, 55}} {
		wg.Go(func() {
			if apps, err := catalog.TrackApps(ctx, p, ids); err != nil || len(apps) != 2 {
				t.Errorf("add %v returned %v, %v", ids, apps, err)
			}
		})
	}
	wg.Wait()
	base := time.Now()
	sampleLookup(t, p, base, "AT", "", `"trackName":"Notizen","extra":"\u0000"`)
	sampleLookup(t, p, base.Add(-time.Hour), "AT", "en-GB", `"trackName":"Notes"`)
	sampleLookup(t, p, base.Add(time.Hour), "AT", "", "")
	list, err := catalog.TrackedApps(ctx, p)
	check(t, err)
	if len(list) != 3 || list[0].TrackID != 55 || list[0].Name != "" || list[2].Name != "Notizen" {
		t.Fatal(list)
	}
}

// Historical receipt times let the same keyword be observed again without
// changing the cache policy. Use the normal save and parse paths, offline.
func trackedSearch(t *testing.T, s *Service, q apple.Query, day int, body string) int64 {
	t.Helper()
	ctx := t.Context()
	_, err := s.pool.Exec(ctx, "UPDATE apple_budget SET next_at=now()")
	check(t, err)
	ticket, err := s.Start(ctx, q, Options{})
	check(t, err)
	req, _, err := s.begin(ctx, ticket.RunID)
	check(t, err)
	_, err = s.save(ctx, ticket.RunID, req, archive.Response{
		Status: 200, Body: []byte(body), ReceivedAt: time.Date(2020, 1, day, 0, 0, 0, 0, time.UTC),
	}, false, 0)
	check(t, err)
	_, err = s.process(ctx, ticket.RunID, liveSearch)
	check(t, err)
	return ticket.RunID
}

type trackedRank struct {
	TrackID               int64 `json:"track_id"`
	RunID                 int64 `json:"run_id"`
	Term, Country, Locale string
	Position              json.RawMessage
	LastSeenPosition      int       `json:"last_seen_position"`
	LastSeenAt            time.Time `json:"last_seen_at"`
	ReceivedAt            time.Time `json:"received_at"`
	Count                 int       `json:"result_count"`
	Limit                 int       `json:"result_limit"`
}

func readTrackedRanks(t *testing.T, s *Service, id int64) []trackedRank {
	t.Helper()
	var out bytes.Buffer
	check(t, TrackedRankings(t.Context(), s.pool, &out, id))
	var ranks []trackedRank
	check(t, json.Unmarshal(out.Bytes(), &ranks))
	if ranks == nil {
		t.Fatal("expected a rankings array")
	}
	return ranks
}

func TestTrackedRankingsPastAndFuture(t *testing.T) {
	ctx, s := t.Context(), lookupSearchService(t)
	q := apple.Query{Term: "notes", Country: "AT", Locale: "de-DE"}
	past := trackedSearch(t, s, q, 1, page)
	if TrackedRankings(ctx, s.pool, &bytes.Buffer{}, 72) == nil {
		t.Fatal("untracked ID accepted")
	}
	_, err := catalog.TrackApps(ctx, s.pool, []int64{72, 99})
	check(t, err)
	if got := readTrackedRanks(t, s, 72); len(got) != 1 || got[0].RunID != past {
		t.Fatal("existing search should be visible immediately", got)
	}
	if got := readTrackedRanks(t, s, 99); len(got) != 0 {
		t.Fatal(got)
	}
	check(t, s.Process(ctx, past))
	q.Locale = "en-GB"
	english := trackedSearch(t, s, q, 2, page)
	q.Country, q.Locale = "DE", "de-DE"
	german := trackedSearch(t, s, q, 3, page)
	_, err = catalog.UntrackApp(ctx, s.pool, 72)
	check(t, err)
	if TrackedRankings(ctx, s.pool, &bytes.Buffer{}, 72) == nil {
		t.Fatal("inactive ID accepted")
	}
	q.Term = "planner"
	other := trackedSearch(t, s, q, 4, `{"resultCount":1,"results":[{"trackId":72}]}`)
	_, err = catalog.TrackApps(ctx, s.pool, []int64{72})
	check(t, err)
	want := map[string]struct {
		runID    int64
		position string
	}{
		"AT/de-DE/notes": {past, "2"}, "AT/en-GB/notes": {english, "2"},
		"DE/de-DE/notes": {german, "2"}, "DE/de-DE/planner": {other, "1"},
	}
	for _, r := range readTrackedRanks(t, s, 72) {
		key := r.Country + "/" + r.Locale + "/" + r.Term
		if r.TrackID != 72 || r.RunID != want[key].runID || string(r.Position) != want[key].position || r.Limit != 200 {
			t.Fatalf("unexpected ranking %+v", r)
		}
		delete(want, key)
	}
	if len(want) != 0 {
		t.Fatal("missing ranks", want)
	}
	// Only the four explicit searches and their parse jobs should exist.
	assertDB(t, s.pool, `SELECT (SELECT count(*) FROM river_job)=8 AND (SELECT count(*) FROM http_attempts)=4
		AND (SELECT count(*) FROM search_results)=7 AND NOT EXISTS(SELECT FROM lookup_targets)`)
}

func TestTrackedRankingsLatestSuccessfulResponse(t *testing.T) {
	ctx, s := t.Context(), lookupSearchService(t)
	_, err := catalog.TrackApps(ctx, s.pool, []int64{91})
	check(t, err)
	seen := trackedSearch(t, s, query, 2, `{"resultCount":3,"results":[{"trackId":72},{"trackId":91,"trackName":"Notes"},{"trackId":91}]}`)
	trackedSearch(t, s, query, 1, page) // Older response processed later.
	if got := readTrackedRanks(t, s, 91); len(got) != 1 || got[0].RunID != seen || string(got[0].Position) != "2" {
		t.Fatal(got)
	}
	list, err := catalog.TrackedApps(ctx, s.pool)
	check(t, err)
	if len(list) != 1 || list[0].Name != "Notes" {
		t.Fatal("missing name from Search", list)
	}
	for i, body := range []string{`{"resultCount":1,"results":[{"trackId":72}]}`, `{"resultCount":0,"results":[]}`} {
		absent := trackedSearch(t, s, query, 3+i, body)
		invalid := trackedSearch(t, s, query, 5+i, "{")
		assertDB(t, s.pool, "SELECT state='invalid' FROM search_runs WHERE id=$1", invalid)
		got := readTrackedRanks(t, s, 91)
		if len(got) != 1 || got[0].RunID != absent || string(got[0].Position) != "null" || got[0].Count != 1-i ||
			got[0].LastSeenPosition != 2 || got[0].LastSeenAt.UTC().Day() != 2 || got[0].ReceivedAt.UTC().Day() != 3+i {
			t.Fatalf("unexpected missing rank %+v", got)
		}
	}
}

func TestQuickTrackPreservesExistingSchedulesAndLocale(t *testing.T) {
	ctx, s := t.Context(), lookupSearchService(t)
	q := apple.Query{Term: "notes", Country: "AT", Locale: "en-GB"}
	other := q
	other.Locale = "de-DE"
	custom, err := s.Start(ctx, other, Options{Every: 48 * time.Hour, Lookup: true})
	check(t, err)
	check(t, s.SetActive(ctx, custom.WatchID, false))
	quick := Options{Every: 24 * time.Hour, StartOnly: true}
	if _, err = s.Start(ctx, other, quick); !errors.Is(err, ErrScheduleExists) {
		t.Fatal("paused schedule overwritten", err)
	}
	assertDB(t, s.pool, `SELECT NOT active AND interval_seconds=172800 AND auto_lookup FROM search_watches WHERE id=$1`, custom.WatchID)

	first, err := s.Start(ctx, q, Options{})
	check(t, err)
	_, err = s.fetch(ctx, first.RunID)
	check(t, err)
	_, err = s.process(ctx, first.RunID, liveSearch)
	check(t, err)
	_, err = catalog.TrackApps(ctx, s.pool, []int64{72})
	check(t, err)

	// Two tabs can still see the same untracked result.
	results := make(chan error, 2)
	for range 2 {
		go func() {
			hit, err := s.Start(ctx, q, quick)
			if err == nil && (hit.RunID != first.RunID || hit.RequestedLookup || hit.AutoLookup) {
				err = errors.New("quick track failed to reuse search without lookup")
			}
			results <- err
		}()
	}
	a, b := <-results, <-results
	if !(a == nil && errors.Is(b, ErrScheduleExists) || b == nil && errors.Is(a, ErrScheduleExists)) {
		t.Fatal(a, b)
	}
	assertDB(t, s.pool, `SELECT active AND interval_seconds=86400 AND NOT auto_lookup AND locale='en-GB' AND country='AT' FROM search_watches WHERE id=$1`, first.WatchID)
	assertDB(t, s.pool, `SELECT NOT EXISTS(SELECT FROM lookup_runs) AND NOT EXISTS(SELECT FROM lookup_targets) AND (SELECT count(*) FROM http_attempts)=1`)
	var out bytes.Buffer
	check(t, Results(ctx, s.pool, &out, first.RunID))
	var detail struct {
		Interval int `json:"interval_seconds"`
	}
	check(t, json.Unmarshal(out.Bytes(), &detail))
	if detail.Interval != 86400 {
		t.Fatal(detail)
	}
	for _, read := range []func() error{
		func() error { return TrackedRankings(ctx, s.pool, &out, 72) },
		func() error { return Ranks(ctx, s.pool, &out, 72, 100) },
	} {
		out.Reset()
		check(t, read())
		var rows []struct {
			Interval int `json:"interval_seconds"`
		}
		check(t, json.Unmarshal(out.Bytes(), &rows))
		if len(rows) != 1 || rows[0].Interval != 86400 {
			t.Fatal(rows)
		}
	}
}
