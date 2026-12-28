package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"findaso/internal/apple"
	"findaso/internal/apple/locales"
	"findaso/internal/catalog"
	"findaso/internal/jobs"
	"findaso/internal/search"
	"findaso/migrations"
)

func routeCall(h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "/api/v1"+path, strings.NewReader(body))
	r.Host = "localhost:8080"
	if method != http.MethodGet {
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-FindASO", "1")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestOffsetBounds(t *testing.T) {
	for _, tc := range []struct {
		raw   string
		want  int
		valid bool
	}{
		{"0", 0, true}, {"001", 1, true}, {strconv.Itoa(math.MaxInt), math.MaxInt, true},
		{strconv.FormatUint(uint64(math.MaxInt)+1, 10), 0, false},
		{"-0", 0, false}, {"+1", 0, false}, {"-1", 0, false}, {"", 0, false}, {" 1", 0, false},
	} {
		req := routeRequest{query: url.Values{"offset": {tc.raw}}}
		got, err := req.offset()
		if got != tc.want || (err == nil) != tc.valid {
			t.Errorf("offset %q returned %d, %v", tc.raw, got, err)
		}
	}
}

func TestRouteValidationBeforeDatabase(t *testing.T) {
	h := New(nil, &search.Service{}, nil)
	w := routeCall(h, "GET", "/locales", "")
	var stores []locales.Storefront
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &stores) != nil || len(stores) != len(locales.All()) {
		t.Fatal("missing storefronts", w.Code)
	}
	for _, tc := range []struct {
		method, path, body string
		status             int
	}{
		{"POST", "/apps/find", `{"name":"x","country":"US"}`, 400},
		{"POST", "/apps/find", `{"name":"https://apps.apple.com.invalid/app/id123","country":"US"}`, 400},
		{"POST", "/apps/find", `{"name":"123456","country":"US"}`, 400},
		{"POST", "/apps/find", `{"name":"memo","country":"US","locale":"de-DE"}`, 400},
		{"POST", "/apps", `{"ids":[1,0]}`, 400},
		{"POST", "/apps", `{"ids":[1,null]}`, 400},
		{"POST", "/apps", `{"ids":[-1]}`, 400},
		{"POST", "/apps", `{"ids":[1],"ids":[2]}`, 400},
		{"POST", "/apps", `{"ids":[1],"IDs":[2]}`, 400},
		{"POST", "/apps", `{"ids":[]}`, 400},
		{"DELETE", "/apps/1,2", "{}", 400},
		{"DELETE", "/apps/+1", "{}", 400},
		{"DELETE", "/apps/1", `{"id":2}`, 400},
		{"GET", "/apps/9223372036854775808/rankings", "", 400},
		{"GET", "/apps/1/ranks?limit=1001", "", 400},
		{"GET", "/watches/1/history?limit=1&limit=2", "", 400},
		{"GET", "/dashboard/first-seen?limit=101", "", 400},
		{"GET", "/dashboard/first-seen?track_id=0", "", 400},
		{"GET", "/watches?track_id=-1", "", 400},
		{"GET", "/watches?track_id=9223372036854775808", "", 400},
		{"GET", "/watches?track_id=xyz", "", 400},
		{"GET", "/dashboard/first-seen?offset=-1", "", 400},
		{"GET", "/dashboard/first-seen?sort=position,term", "", 400},
		{"GET", "/watches?limit=101", "", 400},
		{"GET", "/apps/1/ranks?country=BR&locale=ja", "", 400},
		{"GET", "/apps/1/ranks?unknown_difficulty=true&min_difficulty=0", "", 400},
		{"GET", "/watches?min_rank=0", "", 400},
		{"GET", "/watches?min_popularity=25&max_popularity=24", "", 400},
		{"GET", "/watches?unknown_rank=true&max_rank=5", "", 400},
		{"GET", "/dashboard/first-seen?max_rank=201", "", 400},
		{"GET", "/dashboard/first-seen?min_difficulty=7&max_difficulty=6", "", 400},
		{"GET", "/apps/1/discovery/history?country=BR&min_discovery=101", "", 400},
		{"GET", "/apps/1/discovery/preview?country=BR&max_rank=2", "", 400},
		{"GET", "/jobs?min_attempts=9&max_attempts=2", "", 400},
		{"GET", "/watches?min_popularity=101", "", 400},
		{"GET", "/watches?max_difficulty=-1", "", 400},
		{"GET", "/watches?max_difficulty=5.5", "", 400},
		{"GET", "/watches?unknown_popularity=yes", "", 400},
		{"GET", "/watches?min_popularity=0&unknown_popularity=true", "", 400},
		{"GET", "/watches?source=manual&source=automatic", "", 400},
		{"GET", "/watches?source=untrusted", "", 400},
		{"GET", "/watches?country=BR&locale=de-DE", "", 400},
		{"GET", "/watches?q=%00", "", 400},
		{"GET", "/watches?sort=-difficulty_score,other", "", 400},
		{"GET", "/watches?offset=-1", "", 400},
		{"GET", "/watches?view=other", "", 400},
		{"GET", "/watches?exact=demo", "", 400},
		{"GET", "/discovery-loop?country=BR&locale=de-DE", "", 400},
		{"POST", "/discovery-loop", "{}", 400},
		{"POST", "/discovery-loop", `{"enabled":false,"enabled":true}`, 400},
		{"POST", "/discovery-loop", `{"enabled":"true"}`, 400},
		{"POST", "/discovery-loop", `{"enabled":null}`, 400},
		{"POST", "/discovery-loop", `{"enabled":true,"country":"BR"}`, 400},
		{"POST", "/discovery-loop", `{"enabled":true,"target":null}`, 400},
		{"POST", "/discovery-loop", `{"enabled":true,"target":{"mode":"market","country":"JP"}}`, 400},
		{"POST", "/discovery-loop", `{"enabled":true,"target":{"mode":"market","country":"JP","locale":"pt-BR"}}`, 400},
		{"POST", "/discovery-loop", `{"enabled":true,"target":{"mode":"all","country":"BR"}}`, 400},
		{"POST", "/discovery-loop", `{"enabled":true,"target":{"mode":"market","mode":"all"}}`, 400},
		{"POST", "/discovery-loop", `{"enabled":true,"target":{"mode":"all","unknown":true}}`, 400},
		{"POST", "/watches/1/pause", "null", 400},
		{"POST", "/watches/1/resume", "{} {}", 400},
		{"POST", "/watches/1/refresh", "[]", 400},
		{"POST", "/watches/1/run", "{}", 404},
		{"GET", "/searches/1?limit=10", "", 400},
		{"GET", "/searches/1?limit=201", "", 400},
		{"POST", "/searches", `{"term":"ai","country":"AT","locale":"tr"}`, 400},
		{"POST", "/searches", `{"term":"  ","country":"TR"}`, 400},
		{"POST", "/searches", `{"term":"a","country":"TR"}`, 400},
		{"POST", "/searches", `{"term":"1","country":"BR","every_hours":24}`, 400},
		{"POST", "/searches", `{"term":"ai","country":"TR","limit":null}`, 400},
		{"POST", "/searches", `{"term":"ai","country":"TR","limit":10}`, 400},
		{"POST", "/searches", `{"term":"ai","country":"TR","lookup":"true"}`, 400},
		{"POST", "/searches", `{"term":"ai","country":"TR","every_hours":23}`, 400},
		{"POST", "/searches", `{"term":"ai","country":"TR","every_hours":9223372036854775807}`, 400},
		{"POST", "/searches", `{"term":"ai","country":"TR","url":"marker"}`, 400},
		{"POST", "/searches", strings.Repeat("x", 33<<10), 413},
		{"POST", "/searches/0/lookup", "{}", 400},
		{"POST", "/lookups/1/replay", `{"force":true}`, 400},
		{"GET", "/apps/1/detail?country=US&locale=tr", "", 400},
		{"GET", "/apps/1/changes?country=US&watch=-1", "", 400},
		{"POST", "/apps/1/lookup/track", `{"country":"US","ids":[2]}`, 400},
		{"GET", "/apps/1/discovery/preview?country=US&app=2", "", 400},
		{"GET", "/apps/1/discovery/list?country=US", "", 400},
		{"GET", "/apps/1/discovery/history?country=%XX", "", 400},
		{"POST", "/apps/1/discovery/once", `{"country":"TR","limit":0}`, 400},
		{"POST", "/apps/1/discovery/once", `{"country":"BR","limit":51,"unlimited":true}`, 400},
		{"POST", "/apps/1/discovery/enable", `{"country":"BR","limit":2147483648}`, 400},
		{"POST", "/apps/1/discovery/enable", `{"country":"BR","unlimited":"true"}`, 400},
		{"GET", "/apps/1/discovery/preview?country=BR&offset=10", "", 400},
		{"GET", "/apps/1/discovery/history?country=BR&offset=-1", "", 400},
		{"GET", "/apps/1/discovery/history?country=BR&before=0", "", 400},
		{"GET", "/apps/1/discovery/history?country=BR&before=3&offset=20", "", 400},
		{"GET", "/apps/1/discovery/history?country=BR&limit=1001", "", 400},
		{"GET", "/apps/1/discovery/preview?country=BR&sort=position", "", 400},
		{"GET", "/apps/1/discovery/history?country=BR&before=3&sort=position", "", 400},
		{"GET", "/apps/1/discovery/history?country=BR&sort=discovery_score,marker", "", 400},
		{"GET", "/jobs?sort=--http_attempts", "", 400},
		{"GET", "/jobs?sort=scheduled_at&sort=run_id", "", 400},
		{"DELETE", "/watches/1", `{"id":1}`, 400},
		{"DELETE", "/watches/1/listing", `{"id":1}`, 400},
		{"POST", "/apps/1/discovery/disable", `{"country":"TR","limit":1}`, 400},
		{"GET", "/jobs?state=queued", "", 400},
		{"GET", "/jobs?kind=ads", "", 400},
		{"GET", "/jobs?offset=-1", "", 400},
		{"GET", "/jobs?paged=yes", "", 400},
		{"GET", "/apps/1/discovery/preview?country=BR&paged=true", "", 400},
		{"GET", "/apps/1/discovery/history?country=BR&anchor=3", "", 400},
		{"GET", "/apps/1/discovery/history?country=BR&paged=true&before=1", "", 400},
		{"GET", "/apps/1/discovery/history?country=BR&paged=true&anchor=3&sort=position", "", 400},
		{"GET", "/apps/1/discovery/history?country=BR&paged=true&anchor=0", "", 400},
		{"POST", "/jobs/ads/1/cancel", "{}", 400},
		{"POST", "/jobs/search/1/start", "{}", 404},
		{"GET", "/ads?token=marker", "", 400},
		{"GET", "/ads/session?cookie=marker", "", 400},
		{"POST", "/ads/session", `{"app_id":1,"cookie":"a=b","token":"marker"}`, 400},
		{"POST", "/ads/session", `{"app_id":"1","cookie":"a=b"}`, 400},
		{"POST", "/ads/session", `{"app_id":1,"cookie":null}`, 400},
		{"DELETE", "/ads/session", `{"id":1}`, 400},
		{"PUT", "/ads/session", `{}`, 405},
		{"POST", "/ads/1/replay", `{"token":"marker"}`, 400},
		{"GET", "/raw/0", "", 400},
	} {
		w := routeCall(h, tc.method, tc.path, tc.body)
		var reply struct{ Error string }
		if w.Code != tc.status || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") ||
			json.Unmarshal(w.Body.Bytes(), &reply) != nil || reply.Error == "" || strings.Contains(reply.Error, "marker") {
			t.Errorf("%s %s: got %d %q, expected %d", tc.method, tc.path, w.Code, w.Body.String(), tc.status)
		}
	}
	w = httptest.NewRecorder()
	respondError(w, errors.New("database details marker"))
	if w.Code != 500 || strings.Contains(w.Body.String(), "marker") {
		t.Fatal("exposed internal error")
	}
}

func routeDatabase(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("FINDASO_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("use compose.test.yaml to run with PostgreSQL")
	}
	ctx := t.Context()
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil || cfg.ConnConfig.Host != "pgtest" || cfg.ConnConfig.Database != "findaso_test" {
		t.Fatal("expected isolated pgtest/findaso_test")
	}
	connect := func() *pgxpool.Pool {
		t.Helper()
		p, err := pgxpool.NewWithConfig(ctx, cfg.Copy())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(p.Close)
		return p
	}
	root := connect()
	name := fmt.Sprintf("httpapi_%d", time.Now().UnixNano())
	if _, err := root.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := root.Exec(context.Background(), "DROP DATABASE "+name+" WITH (FORCE)"); err != nil {
			t.Error(err)
		}
	})
	cfg.ConnConfig.Database = name
	if err := migrations.Apply(ctx, connect(), rand.Text()); err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.User = "openaso"
	return connect()
}

type routeFixture struct{}

const searchBody = ` {"resultCount":2,"results":[{"trackId":91,"trackName":"<b>Notes</b>","artworkUrl100":"https://is1-ssl.mzstatic.com/test/notes.png"},{"trackId":72}]} `

func (routeFixture) Fetch(context.Context, apple.Query) (apple.Response, error) {
	return apple.Response{Status: 200, Body: []byte(searchBody), ContentType: "text/html"}, nil
}

func (routeFixture) Lookup(context.Context, apple.LookupQuery) (apple.Response, error) {
	return apple.Response{}, errors.New("unexpected lookup")
}

func TestHTTPRoutesPostgres(t *testing.T) {
	pool := routeDatabase(t)
	s, err := search.New(pool, routeFixture{})
	if err != nil {
		t.Fatal(err)
	}
	h := New(pool, s, nil)
	call := func(method, path, body string, want int, dst any) {
		t.Helper()
		w := routeCall(h, method, path, body)
		if w.Code != want || !json.Valid(w.Body.Bytes()) {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body.String())
		}
		if dst != nil {
			if err := json.Unmarshal(w.Body.Bytes(), dst); err != nil {
				t.Fatal(path, err)
			}
		}
	}
	get := func(path string, dst any) { t.Helper(); call("GET", path, "", 200, dst) }
	post := func(path, body string, dst any) { t.Helper(); call("POST", path, body, 200, dst) }

	var before, after search.LoopSetting
	var progress search.Progress
	get("/discovery-loop", &progress)
	if progress.Enabled || progress.Country != "US" || progress.NextRoundWords == nil || *progress.NextRoundWords != 0 {
		t.Fatal(progress)
	}
	for _, enabled := range []bool{true, false} {
		request := fmt.Sprintf(`{"enabled":%t}`, enabled)
		post("/discovery-loop", request, &before)
		post("/discovery-loop", request, &after)
		get("/discovery-loop?country=BR&locale=pt-BR", &progress)
		if before != after || before.Enabled != enabled || progress.Enabled != enabled || progress.Locale != "pt-BR" {
			t.Fatal(before, after, progress)
		}
	}
	post("/discovery-loop", `{"enabled":true,"target":{"mode":"market","country":"JP","locale":"ja"}}`, &before)
	post("/discovery-loop", `{"enabled":true}`, &after)
	get("/discovery-loop?country=JP&locale=en-US", &progress)
	if before != after || progress.Target.Country != "JP" || progress.Target.Locale != "ja" || progress.InScope || progress.Wait != "outside_target" {
		t.Fatal(before, after, progress)
	}
	var all search.LoopSetting
	post("/discovery-loop", `{"enabled":false,"target":{"mode":"market","country":"JP","locale":"ja"}}`, &all)
	if all.Target.Mode != "market" || all.Target.Locale != "ja" || all.Enabled {
		t.Fatal(all)
	}
	t.Setenv("FINDASO_DISK_REPORT", "/missing/report-marker")
	var status struct {
		Storage    string
		Live       bool
		DiskPaused bool `json:"disk_paused"`
		Workers    search.WorkerStatus
	}
	get("/status", &status)
	if status.Storage != "unavailable" || !status.Live || status.Workers.Ready || !status.DiskPaused {
		t.Fatal("disk diagnostics not redacted")
	}
	t.Setenv("FINDASO_DISK_REPORT", "")
	var dashboard struct {
		Counts struct{ Apps, Searches, Ranks, Keywords int }
		Apps   []struct {
			ID      int64 `json:"track_id"`
			Tracked int   `json:"tracked_keywords"`
			Ranked  int   `json:"ranked_keywords"`
			Top10   int   `json:"top_10_keywords"`
			Name    string
		}
	}
	get("/dashboard", &dashboard)
	if dashboard.Counts.Apps != 0 || dashboard.Apps == nil || len(dashboard.Apps) != 0 {
		t.Fatal("unexpected initial dashboard", dashboard)
	}
	get("/ads", nil)
	s.SetAIKey([]byte(strings.Repeat("k", 32)))
	const aiPath = "/settings/openrouter"
	fixtureKey := "sk-or-synthetic-" + rand.Text()
	call("POST", aiPath, `{"model":"not-valid","api_key":"marker"}`, 400, nil)
	call("POST", aiPath, fmt.Sprintf(`{"model":"test/model","api_key":%q,"url":"custom"}`, fixtureKey), 400, nil)
	for _, w := range []*httptest.ResponseRecorder{
		routeCall(h, "POST", aiPath, fmt.Sprintf(`{"model":"test/model","api_key":%q}`, fixtureKey)),
		routeCall(h, "GET", aiPath, ""),
	} {
		if w.Code != 200 || strings.Contains(w.Body.String(), "synthetic") || !strings.Contains(w.Body.String(), `"configured":true`) {
			t.Fatal("OpenRouter settings response")
		}
	}
	call("DELETE", aiPath, "", 200, nil)
	// The saved Apple Ads session: accepted, reported, never returned.
	var session struct {
		State   string
		Storage bool
		AppID   *int64 `json:"app_id"`
	}
	const cookie = `{"app_id":42,"cookie":"Cookie: geo=US; myacinfo=route-synthetic-session-0123456789"}`
	get("/ads/session", &session)
	if session.State != "none" || session.Storage {
		t.Fatal(session)
	}
	call("POST", "/ads/session", cookie, 400, nil)
	s.Ads.SetSessionKey([]byte("route-fixture-key-0123456789abcdef0123456789"))
	call("POST", "/ads/session", `{"app_id":0,"cookie":"a=b"}`, 400, nil)
	call("POST", "/ads/session", `{"app_id":42,"cookie":"no pair"}`, 400, nil)
	call("POST", "/ads/session", `{"app_id":42}`, 400, nil)
	if w := routeCall(h, "POST", "/ads/session", cookie); w.Code != 200 || strings.Contains(w.Body.String(), "synthetic") || strings.Contains(w.Body.String(), "cookie") {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := routeCall(h, "GET", "/ads/session", ""); w.Code != 200 || strings.Contains(w.Body.String(), "synthetic") {
		t.Fatal(w.Body.String())
	}
	get("/ads/session", &session)
	if session.State != "active" || !session.Storage || session.AppID == nil || *session.AppID != 42 {
		t.Fatal(session)
	}
	const measurement = "/ads/session/measurement"
	for _, bad := range []string{`{}`, `{"enabled":null}`, `{"enabled":"true"}`, `{"enabled":true,"minutes":1}`} {
		call("POST", measurement, bad, 400, nil)
	}
	call("POST", measurement, `{"enabled":true}`, 200, nil)
	call("POST", measurement, `{"enabled":false}`, 200, nil)
	call("DELETE", "/ads/session", "", 200, &session)
	call("POST", measurement, `{"enabled":true}`, 400, nil)
	if session.State != "none" {
		t.Fatal(session)
	}
	call("GET", "/ads/999", "", 404, nil)
	call("POST", "/ads/999/replay", "{}", 404, nil)
	call("GET", "/raw/999", "", 404, nil)
	call("GET", "/apps/91/detail?country=TR", "", 404, nil)
	call("GET", "/apps/91/rankings", "", 404, nil)
	post("/apps", `{"ids":[91,91]}`, nil)
	var apps []catalog.TrackedApp
	get("/apps", &apps)
	if len(apps) != 1 || apps[0].TrackID != 91 || !apps[0].Active {
		t.Fatal(apps)
	}
	var ticket, again search.Ticket
	post("/searches", `{"term":"Not","country":"TR","locale":"tr","every_hours":24}`, &ticket)
	post("/searches", `{"term":"NOT","country":"TUR","locale":"tr"}`, &again)
	if ticket.RunID == 0 || again.RunID != ticket.RunID || ticket.Source != "queued" || ticket.AutoLookup {
		t.Fatal(ticket, again)
	}
	call("POST", "/searches", `{"term":"not","country":"TR","locale":"tr","every_hours":48,"lookup":true,"start_only":true}`, 409, nil)
	call("POST", "/searches", `{"term":"not","country":"TR","locale":"tr","start_only":true}`, 400, nil)
	watch := fmt.Sprintf("/watches/%d", ticket.WatchID)
	run := fmt.Sprintf("/searches/%d", ticket.RunID)
	call("DELETE", "/watches/99999/listing", "", 404, nil)
	call("DELETE", watch+"/listing", "", 200, nil)
	var listed []struct {
		Hidden bool `json:"hidden_from_searches"`
		Active bool
	}
	get("/watches", &listed)
	if len(listed) != 1 || !listed[0].Hidden || !listed[0].Active {
		t.Fatal("removal changed the schedule or failed to hide the search", listed)
	}
	post(watch+"/pause", "{}", nil)
	post(watch+"/resume", "{}", nil)
	post(watch+"/refresh", "{}", &again)
	if again.RunID != ticket.RunID {
		t.Fatal("refresh duplicated pending run")
	}
	call("POST", run+"/replay", "{}", 409, nil)
	call("POST", run+"/lookup", "{}", 409, nil)
	call("POST", fmt.Sprintf("/jobs/search/%d/retry", ticket.RunID), "{}", 409, nil)

	// Complete the one pending search through the real River worker with a
	// fixed in-memory response. Stop it before inspecting the next queued job.
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx) }()
	state, err := s.Wait(ctx, ticket.RunID)
	cancel()
	if stopErr := <-done; stopErr != nil || err != nil || state != "done" {
		t.Fatal(state, err, stopErr)
	}
	s, err = search.New(pool, routeFixture{})
	if err != nil {
		t.Fatal(err)
	}
	h = New(pool, s, nil)
	var result struct {
		Attempt  int64 `json:"attempt_id"`
		Count    int   `json:"result_count"`
		Returned int   `json:"returned_count"`
		Locale   string
		Results  []struct{ Icon *string }
	}
	get(run, &result)
	if result.Count != 2 || result.Returned != 2 || result.Locale != "tr" {
		t.Fatal(result)
	}
	if len(result.Results) != 2 || result.Results[0].Icon == nil ||
		*result.Results[0].Icon != "https://is1-ssl.mzstatic.com/test/notes.png" || result.Results[1].Icon != nil {
		t.Fatal("wrong search icons", result.Results)
	}
	raw := routeCall(h, "GET", fmt.Sprintf("/raw/%d", result.Attempt), "")
	if raw.Code != 200 || raw.Body.String() != searchBody || raw.Header().Get("Content-Type") != "application/octet-stream" ||
		!strings.HasPrefix(raw.Header().Get("Content-Disposition"), "attachment;") || raw.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("unsafe or altered archive download", raw.Code, raw.Header())
	}
	post(run+"/replay", "{}", &result)
	if result.Returned != 2 {
		t.Fatal("incomplete replay")
	}
	var pending []jobs.Job
	get("/jobs", &pending)
	if len(pending) != 0 {
		t.Fatal("replay scheduled external requests")
	}
	get("/dashboard", &dashboard)
	if dashboard.Counts.Apps != 1 || dashboard.Counts.Searches != 1 || dashboard.Counts.Keywords != 1 ||
		dashboard.Counts.Ranks != 2 || len(dashboard.Apps) != 1 || dashboard.Apps[0].ID != 91 ||
		dashboard.Apps[0].Tracked != 1 || dashboard.Apps[0].Ranked != 1 || dashboard.Apps[0].Top10 != 1 ||
		dashboard.Apps[0].Name != "<b>Notes</b>" {
		t.Fatal("dashboard disagrees with stored search", dashboard)
	}
	var appearances struct {
		Total int
		Items []struct {
			Run    int64 `json:"run_id"`
			Track  int64 `json:"track_id"`
			Locale string
		}
	}
	get("/dashboard/first-seen?limit=1&offset=0&sort=-popularity_score", &appearances)
	if appearances.Total != 1 || len(appearances.Items) != 1 || appearances.Items[0].Run != ticket.RunID || appearances.Items[0].Track != 91 || appearances.Items[0].Locale != "tr" {
		t.Fatal(appearances)
	}
	call("DELETE", watch, "", 200, nil)
	get("/dashboard", &dashboard)
	if dashboard.Apps[0].Tracked != 0 || dashboard.Apps[0].Ranked != 1 || dashboard.Apps[0].Top10 != 1 {
		t.Fatal("untracking changed the observed rankings", dashboard)
	}
	call("DELETE", watch, "{}", 404, nil)
	call("POST", watch+"/resume", "{}", 404, nil)
	get(watch+"/history?limit=1", nil)
	get("/apps/91/rankings", nil)
	get("/apps/91/detail?country=TR&locale=tr", nil)
	get("/apps/91/keyword-suggestions?country=TR&locale=tr", nil)
	get(fmt.Sprintf("/apps/91/changes?country=TR&locale=tr&field=price&watch=%d", ticket.WatchID), nil)
	get("/apps/91/discovery/preview?country=TR&locale=tr", nil)
	get("/apps/91/discovery/history?country=TR&locale=tr", nil)
	const selection = `{"country":"TR","locale":"tr"}`
	call("POST", "/apps/91/discovery/enable", selection, 400, nil)
	get("/apps/91/discovery/list", nil)
	call("POST", "/apps/91/discovery/once", selection, 400, nil)
	post("/apps/91/discovery/disable", selection, nil)
	get("/apps/91/discovery/preview?country=TR&locale=tr&limit=850", nil)
	get("/apps/91/discovery/history?country=TR&limit=51&offset=50", nil)
	get("/apps/91/discovery/history?country=TR&limit=51&before=7", nil)
	for _, field := range []string{"-popularity_score", "position", "discovery_score", "-scheduled_at"} {
		get("/apps/91/discovery/history?country=TR&limit=51&offset=50&sort="+field, nil)
	}
	for _, field := range []string{"-http_attempts", "run_id", "-scheduled_at"} {
		get("/jobs?state=all&sort="+field, nil)
	}
	var plan search.ChangedDiscovery
	const start = `{"request_id":"26c00d07-9a99-445e-b46c-256002de08a9","app_id":"91","country":"TR","locale":"tr"}`
	post("/discoveries", start, &plan)
	if plan.ID == 0 || plan.State != "running" {
		t.Fatal(plan)
	}
	post("/discoveries", start, &plan)
	get("/discoveries", nil)
	path := fmt.Sprintf("/discoveries/%d", plan.ID)
	get(path+"/results?sort=-popularity&min_rank=1", nil)
	call("POST", "/discoveries", `{"request_id":"26c00d07-9a99-445e-b46c-256002de08a8"}`, 409, nil)
	post(path+"/pause", `{"request_id":"26c00d07-9a99-445e-b46c-256002de08a7","revision":1}`, &plan)
	post(path+"/resume", `{"request_id":"26c00d07-9a99-445e-b46c-256002de08a6","revision":2}`, &plan)
	call("DELETE", path, `{"request_id":"26c00d07-9a99-445e-b46c-256002de08a5","revision":3}`, 200, nil)
	var lookups []catalog.Ticket
	var lookup catalog.Ticket
	post(run+"/lookup", "{}", &lookups)
	post("/apps/91/lookup/track", selection, &lookup)
	if len(lookups) != 2 || !lookup.Active || lookups[0].RunID != lookup.RunID {
		t.Fatal(lookups, lookup)
	}
	get(fmt.Sprintf("/lookups/%d", lookup.RunID), nil)
	call("POST", fmt.Sprintf("/lookups/%d/replay", lookup.RunID), "{}", 409, nil)
	post("/apps/91/lookup/pause", selection, nil)
	get("/jobs?kind=lookup&state=pending&offset=0&limit=1", &pending)
	if len(pending) != 1 || pending[0].RunID != lookup.RunID || !pending[0].Cancellable {
		t.Fatal(pending)
	}
	post(fmt.Sprintf("/jobs/lookup/%d/cancel", lookup.RunID), "{}", nil)
	call("DELETE", "/apps/91", "{}", 200, nil)
	get("/apps", &apps)
	var ranks []struct{ Position int }
	get("/apps/91/ranks", &ranks)
	if len(apps) != 0 || len(ranks) != 1 || ranks[0].Position != 1 {
		t.Fatal("removal must preserve sightings", apps, ranks)
	}
}
