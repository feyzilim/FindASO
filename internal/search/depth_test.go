package search

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"testing"

	"findaso/internal/apple"
	"findaso/internal/archive"
)

func TestResultIconsUseTheOriginalSearchObservation(t *testing.T) {
	ctx, s := t.Context(), lookupSearchService(t)
	q := apple.Query{Term: "notes", Country: "US"}
	run := trackedSearch(t, s, q, 1, `{"resultCount":5,"results":[
		{"trackId":15,"artworkUrl60":"https://example.test/small","artworkUrl100":"https://example.test/original"},
		{"trackId":16,"artworkUrl100":{},"artworkUrl60":"https://example.test/second"},
		{"trackId":17,"artworkUrl100":"","artworkUrl512":"https://example.test/third"},
		{"trackId":18,"extra":"\u0000","artworkUrl100":"https://example.test/fourth"},
		{"trackId":19}
	]}`)
	trackedSearch(t, s, q, 2, `{"resultCount":1,"results":[{"trackId":15,"artworkUrl100":"https://example.test/new"}]}`)
	var out bytes.Buffer
	check(t, Results(ctx, s.pool, &out, run))
	var page struct {
		Results []struct {
			ID   int `json:"track_id"`
			Icon string
		}
	}
	check(t, json.Unmarshal(out.Bytes(), &page))
	want := []string{
		"https://example.test/original", "https://example.test/second",
		"https://example.test/third", "https://example.test/fourth", "",
	}
	if len(page.Results) != len(want) {
		t.Fatal(page.Results)
	}
	for i, app := range page.Results {
		if app.ID != 15+i || app.Icon != want[i] {
			t.Fatalf("unexpected icon at position %d: %+v", i+1, app)
		}
	}
	assertDB(t, s.pool, "SELECT NOT EXISTS (SELECT FROM lookup_runs)")
}

func TestFreshAndCachedSearchReturnEveryRank(t *testing.T) {
	ctx := t.Context()
	pool := database(t)
	var body bytes.Buffer
	body.WriteString(`{"resultCount":200,"results":[`)
	for i := 1; i <= 200; i++ {
		if i > 1 {
			body.WriteByte(',')
		}
		fmt.Fprintf(&body, `{"trackId":%d,"unknown":true}`, 5000-i)
	}
	body.WriteString("]}\n")

	calls := 0
	svc, err := New(pool, fetchFunc(func(_ context.Context, q apple.Query) (apple.Response, error) {
		calls++
		u, err := url.Parse(q.URL())
		check(t, err)
		if u.Query().Get("limit") != "200" {
			t.Fatalf("unexpected upstream URL %s", u)
		}
		return apple.Response{Status: 200, Body: body.Bytes()}, nil
	}))
	check(t, err)
	first, err := svc.Start(ctx, query, Options{})
	check(t, err)
	_, err = svc.fetch(ctx, first.RunID)
	check(t, err)
	check(t, svc.Process(ctx, first.RunID))

	full, err := svc.Start(ctx, query, Options{})
	check(t, err)
	if first.RunID != full.RunID || calls != 1 {
		t.Fatalf("cache hit started another search: %+v, %+v, calls=%d", first, full, calls)
	}
	for _, ticket := range []Ticket{first, full} {
		var out bytes.Buffer
		check(t, TicketResults(ctx, pool, &out, ticket))
		var page struct {
			Limit    int `json:"result_limit"`
			Total    int `json:"result_count"`
			Returned int `json:"returned_count"`
			Results  []struct {
				Position int
				ID       int `json:"track_id"`
			}
		}
		check(t, json.Unmarshal(out.Bytes(), &page))
		if bytes.Contains(out.Bytes(), []byte("requested_limit")) || bytes.Contains(out.Bytes(), []byte("limited_by_previous_request")) {
			t.Fatal("legacy presentation metadata in result")
		}
		if page.Limit != 200 || page.Total != 200 ||
			page.Returned != 200 || len(page.Results) != 200 {
			t.Fatalf("incomplete search result: %s", out.String())
		}
		for i, app := range page.Results {
			if app.Position != i+1 || app.ID != 4999-i {
				t.Fatalf("wrong result at rank %d: %+v", i+1, app)
			}
		}
	}

	var attempt int64
	var ranks, attempts int
	check(t, pool.QueryRow(ctx, `SELECT r.attempt_id,
		(SELECT count(*) FROM search_results WHERE run_id=r.id),
		(SELECT count(*) FROM http_attempts WHERE run_id=r.id)
		FROM search_runs r WHERE r.id=$1`, first.RunID).Scan(&attempt, &ranks, &attempts))
	if ranks != 200 || attempts != 1 {
		t.Fatalf("stored %d ranks from %d requests", ranks, attempts)
	}
	raw, err := archive.Load(ctx, pool, attempt)
	check(t, err)
	if !bytes.Equal(raw.Body, body.Bytes()) {
		t.Fatal("full original response was not preserved")
	}
}

// Older watches may still store small display preferences. Neither a due
// schedule nor a manual refresh should pass these through to Apple.
func TestScheduledAndManualRefreshUseMaximumDepth(t *testing.T) {
	ctx := t.Context()
	pool := database(t)
	svc, err := New(pool, nil)
	check(t, err)
	seed, err := svc.Start(ctx, query, Options{Every: MinInterval})
	check(t, err)
	// A pre-022 worker must be able to read a watch created after the upgrade.
	assertDB(t, pool, "SELECT scheduled_limit=200 FROM search_watches WHERE id=$1", seed.WatchID)
	_, err = pool.Exec(ctx, "UPDATE search_runs SET state='failed'; UPDATE search_watches SET next_at=now()-interval '1 second',result_limit=5,scheduled_limit=2")
	check(t, err)
	check(t, svc.Schedule(ctx))
	var scheduled int64
	check(t, pool.QueryRow(ctx, "SELECT id FROM search_runs WHERE state='queued' AND result_limit=200").Scan(&scheduled))
	if scheduled == seed.RunID {
		t.Fatal("did not schedule a new measurement")
	}
	_, err = pool.Exec(ctx, "UPDATE search_runs SET state='failed' WHERE id=$1", scheduled)
	check(t, err)
	manual, err := svc.Refresh(ctx, seed.WatchID)
	check(t, err)
	req, _, err := svc.begin(ctx, manual.RunID)
	check(t, err)
	var n int
	check(t, pool.QueryRow(ctx, `SELECT count(*) FROM http_attempts a JOIN search_runs r ON r.id=a.run_id
        WHERE r.id=$1 AND r.result_limit=200 AND a.url LIKE '%limit=200&%'`, manual.RunID).Scan(&n))
	if req.id == 0 || n != 1 {
		t.Fatalf("unexpected manual refresh %+v, attempts %d", manual, n)
	}
}
