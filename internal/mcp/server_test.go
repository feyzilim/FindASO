package mcp

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"findaso/internal/apple"
	"findaso/internal/archive"
	"findaso/internal/jobs"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"findaso/internal/search"
	"findaso/migrations"
)

type fixture struct{}

func (fixture) Fetch(_ context.Context, q apple.Query) (apple.Response, error) {
	body := `{"resultCount":2,"results":[{"trackId":91,"trackName":"Notes"},{"trackId":72,"trackName":"Other"}]}`
	if q.Term == "empty" {
		body = `{"resultCount":0,"results":[]}`
	}
	return apple.Response{Status: 200, Body: []byte(body)}, nil
}
func (fixture) Lookup(_ context.Context, q apple.LookupQuery) (apple.Response, error) {
	if len(q.IDs) == 0 {
		return apple.Response{}, errors.New("empty")
	}
	return apple.Response{Status: 200, Body: []byte(`{"resultCount":1,"results":[{"trackId":91,"trackName":"Notes","description":"Take notes"}]}`)}, nil
}

func client(t *testing.T, s *sdk.Server, opts *sdk.ClientOptions) *sdk.ClientSession {
	t.Helper()
	st, ct := sdk.NewInMemoryTransports()
	ss, e := s.Connect(t.Context(), st, nil)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { ss.Close() })
	c := sdk.NewClient(&sdk.Implementation{Name: "local-test", Version: "1"}, opts)
	cs, e := c.Connect(t.Context(), ct, nil)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

func call(t *testing.T, c *sdk.ClientSession, name string, in object, want string) object {
	t.Helper()
	v, e := c.CallTool(t.Context(), &sdk.CallToolParams{Name: name, Arguments: in})
	if e != nil {
		t.Fatal(name, e)
	}
	text := v.Content[0].(*sdk.TextContent).Text
	if v.IsError != (want != "") || want != "" && text != want {
		t.Fatalf("%s %s expected %q got %.500s", name, encode(in), want, text)
	}
	if v.IsError {
		return nil
	}
	var result object
	if json.Unmarshal([]byte(text), &result) != nil || v.StructuredContent == nil {
		t.Fatalf("%s missing structured result", name)
	}
	return result
}
func TestSchema(t *testing.T) {
	s, e := server(nil, nil)
	if e != nil {
		t.Fatal(e)
	}
	c := client(t, s, nil)
	list, e := c.ListTools(t.Context(), nil)
	if e != nil || len(list.Tools) != 25 {
		t.Fatal(e, len(list.Tools))
	}
	reads := 0
	for _, v := range list.Tools {
		if v.Annotations.ReadOnlyHint {
			reads++
		}
	}
	if reads != 15 {
		t.Fatal(reads)
	}
	v := call(t, c, "markets", object{"country": "br"}, "")
	if !strings.Contains(encode(v), "pt-BR") {
		t.Fatal(v)
	}
	if uniqueKeys([]byte(`{"x":{"b":2,"b":4}}`)) {
		t.Fatal("duplicate")
	}
	for _, data := range []object{
		{"app_ids": []int{1}, "action": "add", "request_id": uuid(), "confirm": true},
		{"app_ids": []int{1, 1}, "action": "add", "request_id": uuid()},
		{"app_ids": []int{1}, "action": "add", "request_id": "x"},
	} {
		call(t, c, "manage_apps", data, "invalid_arguments")
	}
	call(t, c, "keyword_current", object{"term": "a", "market": object{"country": "US"}, "request_id": uuid()}, "invalid_arguments")
	call(t, c, "manage_loop", object{"enabled": true, "expected_updated_at": time.Now(), "target": "market", "market": object{"country": "US"}, "request_id": uuid()}, "invalid_arguments")
	call(t, c, "app_current", object{"app_id": 91, "market": object{"country": "BR", "locale": "ja"}, "request_id": uuid()}, "invalid_arguments")
	call(t, c, "markets", object{"page_size": 101}, "invalid_arguments")
}

func TestLocalManagement(t *testing.T) {
	p := database(t)
	svc, e := search.New(p, fixture{})
	if e != nil {
		t.Fatal(e)
	}
	s, e := server(p, svc)
	if e != nil {
		t.Fatal(e)
	}
	no := client(t, s, nil)
	app := object{"action": "add", "app_ids": []int{91, 72}, "request_id": uuid()}
	call(t, no, "manage_apps", app, "confirmation_unavailable")
	var decision atomic.Bool
	var asked atomic.Int32
	c := client(t, s, &sdk.ClientOptions{ElicitationHandler: func(ctx context.Context, r *sdk.ElicitRequest) (*sdk.ElicitResult, error) {
		asked.Add(1)
		return &sdk.ElicitResult{Action: "accept", Content: object{"approve": decision.Load()}}, nil
	}})
	call(t, c, "manage_apps", app, "confirmation_declined_or_expired")
	if v := call(t, c, "apps", object{}, ""); v["total"] != float64(0) {
		t.Fatal(v)
	}
	decision.Store(true)
	op := call(t, c, "manage_apps", app, "")
	call(t, no, "manage_apps", app, "")
	if asked.Load() != 2 {
		t.Fatal("approval replay")
	}
	app["action"] = "remove"
	call(t, c, "manage_apps", app, "request_id_conflict")
	m := object{"country": "BR"}
	current := object{"market": m, "request_id": uuid(), "term": "MeMo", "app_id": 91}
	op = call(t, c, "keyword_current", current, "")
	if op["pending"] != true {
		t.Fatal(op)
	}
	current["term"] = "memo"
	if call(t, no, "keyword_current", current, "")["operation_id"] != op["operation_id"] {
		t.Fatal("did not reuse request")
	}
	call(t, c, "operation_status", object{"request_id": current["request_id"]}, "")
	item := op["items"].([]any)[0].(object)
	run := item["run_id"]
	watch := item["result"].(object)["watch_id"]
	for _, tc := range []struct {
		name string
		in   object
	}{
		{"system_status", object{}}, {"apps", object{"app_id": 91}}, {"app_rankings", object{"app_id": 91, "view": "latest"}},
		{"app_rankings", object{"app_id": 91, "view": "history"}}, {"app_rankings", object{"app_id": 91, "view": "first_seen"}},
		{"keywords", object{"view": "search", "filters": object{"rank": object{"unknown": true}}}},
		{"keyword_history", object{"run_id": run}}, {"keyword_history", object{"watch_id": watch}},
		{"discovery_status", object{"app_id": 91, "view": "plans"}}, {"discovery_status", object{"app_id": 91, "view": "history", "market": m}},
		{"discovery_status", object{"app_id": 91, "view": "ai", "market": m}},
		{"discovery_context", object{"app_id": 91, "view": "known", "market": m}},
		{"loop_status", object{"market": m}}, {"jobs", object{}}, {"jobs", object{"run_id": run, "kind": "search"}},
		{"popularity", object{"country": "BR", "terms": []string{"memo", "notes"}}},
		{"app_current", object{"app_id": 91, "market": m, "request_id": uuid()}},
	} {
		call(t, c, tc.name, tc.in, "")
	}
	call(t, c, "manage_job", object{"request_id": uuid(), "run_id": run, "kind": "search", "action": "cancel"}, "")
	if v := call(t, no, "operation_status", object{"operation_id": op["operation_id"]}, ""); v["state"] != "cancelled" {
		t.Fatal(v)
	}
	call(t, c, "manage_lookup", object{"request_id": uuid(), "app_id": 91, "market": m, "action": "track"}, "")
	call(t, c, "manage_lookup", object{"request_id": uuid(), "app_id": 91, "market": m, "action": "pause"}, "")
	call(t, c, "manage_watch", object{"request_id": uuid(), "terms": []string{"memo"}, "market": m, "action": "start"}, "")
	for _, action := range []string{"pause", "update", "resume", "stop", "hide"} {
		q := object{"request_id": uuid(), "watch_ids": []any{watch}, "action": action}
		if action == "update" {
			q["every_hours"] = 48
		}
		call(t, c, "manage_watch", q, "")
	}
	current["request_id"] = uuid()
	call(t, c, "keyword_current", current, "")
	var hidden bool
	if e := p.QueryRow(t.Context(), "SELECT hidden_from_searches FROM search_watches WHERE id=$1", int64(watch.(float64))).Scan(&hidden); e != nil || !hidden {
		t.Fatal(e, hidden)
	}
	terms := []string{}
	for i := range 100 {
		terms = append(terms, fmt.Sprintf("entry %d", i))
	}
	batch := object{"request_id": uuid(), "source": "agent", "terms": terms, "app_id": 91, "market": m}
	started := time.Now()
	scan := call(t, c, "search_batch", batch, "")
	elapsed := time.Since(started)
	var accepted, attempts int
	if e := p.QueryRow(t.Context(), `SELECT count(*),(SELECT count(*) FROM http_attempts)
 FROM mcp_operation_items i JOIN search_runs r ON r.id=i.target JOIN river_job j ON j.id=r.job_id
 WHERE i.operation_id=$1 AND i.kind='search' AND j.kind='search_fetch'`, scan["operation_id"]).Scan(&accepted, &attempts); e != nil || accepted != 100 || attempts != 0 {
		t.Fatal(accepted, attempts, e)
	}
	t.Logf("100 terms accepted in %s, jobs=%d external attempts=%d (no workers)", elapsed, accepted, attempts)
	if scan["progress"].(object)["total"] != float64(100) || scan["next_cursor"] != "25" {
		t.Fatal(scan["progress"])
	}
	batch["request_id"] = uuid()
	call(t, c, "search_batch", batch, "revalidate_candidates")
	val := call(t, c, "validate_candidates", object{"app_id": 91, "market": m, "terms": []string{"Entry 1", "ENTRY 1", "a", "extra"}}, "")
	for _, key := range []string{"known", "duplicate", "invalid", "available"} {
		if len(val[key].([]any)) != 1 {
			t.Fatal(val)
		}
	}
	call(t, c, "generate_ai", object{"app_id": 91, "market": m, "request_id": uuid()}, "model_not_configured")
	plan := call(t, c, "manage_discovery", object{"app_id": 91, "market": m, "request_id": uuid(), "action": "start"}, "")
	if plan["pending"] != false || plan["discovery_id"] == nil {
		t.Fatal(plan)
	}
	call(t, c, "discoveries", object{"view": "list"}, "")
	call(t, c, "manage_discovery", object{"discovery_id": plan["discovery_id"], "revision": 1, "action": "pause", "request_id": uuid()}, "")
	if v := call(t, no, "operation_status", object{"operation_id": plan["operation_id"]}, ""); v["state"] != "done" {
		t.Fatal(v)
	}
	loop := call(t, c, "loop_status", object{}, "")
	sw := object{"request_id": uuid(), "expected_updated_at": loop["updated_at"], "enabled": true, "target": "market", "market": object{"country": "BR", "locale": "pt-BR"}}
	call(t, c, "manage_loop", sw, "")
	sw["request_id"] = uuid()
	call(t, c, "manage_loop", sw, "scope_changed")
	app["request_id"] = uuid()
	call(t, c, "manage_apps", app, "")
}
func database(t *testing.T) *pgxpool.Pool {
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
	name := fmt.Sprintf("mcp_%d", time.Now().UnixNano())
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

func TestCacheReplayAndSharedLookup(t *testing.T) {
	ctx := t.Context()
	p := database(t)
	svc, e := search.New(p, fixture{})
	if e != nil {
		t.Fatal(e)
	}
	s, e := server(p, svc)
	if e != nil {
		t.Fatal(e)
	}
	c := client(t, s, &sdk.ClientOptions{ElicitationHandler: func(context.Context, *sdk.ElicitRequest) (*sdk.ElicitResult, error) {
		return &sdk.ElicitResult{Action: "accept", Content: object{"approve": true}}, nil
	}})
	m := object{"country": "BR"}
	seed := func(id int64, lookup bool, body string) {
		t.Helper()
		e := pgx.BeginFunc(ctx, p, func(tx pgx.Tx) error {
			begin, table := archive.Begin, "search_runs"
			if lookup {
				begin, table = archive.BeginLookup, "lookup_runs"
			}
			attempt, e := begin(ctx, tx, id, "https://itunes.apple.com/test")
			if e != nil {
				return e
			}
			if e = archive.Save(ctx, tx, attempt, archive.Response{Status: 200, ReceivedAt: time.Now(), Body: []byte(body)}); e != nil {
				return e
			}
			_, e = tx.Exec(ctx, "UPDATE "+table+" SET attempt_id=$1,state='processing',reuse_until=now()+interval '24h' WHERE id=$2", attempt, id)
			return e
		})
		if e != nil {
			t.Fatal(e)
		}
		if lookup {
			e = svc.Catalog.Process(ctx, id)
		} else {
			e = svc.Process(ctx, id)
		}
		if e != nil {
			t.Fatal(e)
		}
	}
	tickets, e := svc.Catalog.Start(ctx, apple.LookupQuery{IDs: []int64{91, 72}, Country: "BR"}, false)
	if e != nil {
		t.Fatal(e)
	}
	if tickets[0].RunID != tickets[1].RunID {
		t.Fatal("expected shared Lookup")
	}
	seed(tickets[0].RunID, true, `{"resultCount":1,"results":[{"trackId":91,"kind":"software","trackName":"Notes","description":"Take notes"}]}`)
	for _, id := range []int{91, 72} {
		r := call(t, c, "app_current", object{"market": m, "app_id": id, "request_id": uuid()}, "")
		if r["state"] != "done" || (id == 91) != strings.Contains(encode(r), "Notes") || (id == 72) != strings.Contains(encode(r), "not_returned") {
			t.Fatal(r)
		}
	}
	for _, view := range []string{"detail", "changes"} {
		call(t, c, "app_history", object{"market": m, "app_id": 91, "view": view}, "")
	}
	call(t, c, "manage_apps", object{"request_id": uuid(), "app_ids": []int{91}, "action": "add"}, "")
	call(t, c, "discovery_context", object{"market": m, "app_id": 91, "view": "candidates"}, "")
	for _, term := range []string{"memo", "empty"} {
		q := object{"term": term, "market": m, "app_id": 91, "request_id": uuid()}
		op := call(t, c, "keyword_current", q, "")
		run := int64(op["items"].([]any)[0].(object)["run_id"].(float64))
		q["request_id"] = uuid()
		if r := call(t, c, "keyword_current", q, ""); !strings.Contains(encode(r), "shared") {
			t.Fatal(r)
		}
		f, _ := fixture{}.Fetch(ctx, apple.Query{Term: term})
		seed(run, false, string(f.Body))
		q["request_id"] = uuid()
		r := call(t, c, "keyword_current", q, "")
		if r["state"] != "done" || !strings.Contains(encode(r), "archive") || (term == "memo") != strings.Contains(encode(r), `"outcome":"ranked"`) {
			t.Fatal(r)
		}
		call(t, c, "manage_job", object{"request_id": uuid(), "run_id": run, "kind": "search", "action": "replay"}, "")
		call(t, c, "manage_lookup", object{"request_id": uuid(), "run_id": run, "action": "search_results"}, "")
		q["request_id"] = uuid()
		q["purpose"] = "opportunity"
		if _, e := p.Exec(ctx, "DELETE FROM difficulty_pending WHERE run_id=$1", run); e != nil {
			t.Fatal(e)
		}
		if r = call(t, c, "keyword_current", q, ""); r["state"] != "partial" || !strings.Contains(encode(r), "session_none") {
			t.Fatal(r)
		}
	}
	var count int
	if e = p.QueryRow(ctx, "SELECT count(*) FROM search_runs").Scan(&count); e != nil || count != 2 {
		t.Fatal(count, e)
	}
	call(t, c, "manage_discovery", object{"app_id": 91, "market": m, "request_id": uuid(), "action": "once"}, "invalid_arguments")
	svc.SetAIKey([]byte(strings.Repeat("x", 32)))
	if e = svc.SaveAI(ctx, "fixture/model", "sk-or-"+rand.Text()); e != nil {
		t.Fatal(e)
	}
	ai := call(t, c, "generate_ai", object{"request_id": uuid(), "app_id": 91, "market": m}, "")
	if ai["pending"] != true || strings.Contains(encode(ai), "sk-or-") {
		t.Fatal(ai)
	}
	plan := call(t, c, "manage_discovery", object{"request_id": uuid(), "app_id": 91, "market": m, "ai": true, "action": "start"}, "")
	if plan["pending"] != false {
		t.Fatal(plan)
	}
	if e = svc.SaveAI(ctx, "fixture/other", ""); e != nil {
		t.Fatal(e)
	}
	call(t, c, "discoveries", object{"view": "results", "discovery_id": plan["discovery_id"]}, "")
}

func TestConcurrentReceipt(t *testing.T) {
	p := database(t)
	svc, e := search.New(p, fixture{})
	if e != nil {
		t.Fatal(e)
	}
	s, e := server(p, svc)
	if e != nil {
		t.Fatal(e)
	}
	q := object{"market": object{"country": "BR"}, "term": "shared", "request_id": uuid()}
	result := make(chan string, 2)
	for range 2 {
		c := client(t, s, nil)
		go func() {
			v, e := c.CallTool(t.Context(), &sdk.CallToolParams{Name: "keyword_current", Arguments: q})
			if e != nil || v.IsError {
				result <- ""
				return
			}
			var out object
			json.Unmarshal([]byte(v.Content[0].(*sdk.TextContent).Text), &out)
			result <- fmt.Sprint(out["operation_id"])
		}()
	}
	if a, b := <-result, <-result; a == "" || a != b {
		t.Fatal(a, b)
	}
	var ok bool
	if e := p.QueryRow(t.Context(), "SELECT (SELECT count(*) FROM mcp_operations)=1 AND (SELECT count(*) FROM search_runs)=1 AND (SELECT count(*) FROM search_receipts)=1").Scan(&ok); e != nil || !ok {
		t.Fatal(ok, e)
	}
}

func TestApprovalBinding(t *testing.T) {
	ctx := t.Context()
	p := database(t)
	svc, e := search.New(p, fixture{})
	if e != nil {
		t.Fatal(e)
	}
	srv, e := server(p, svc)
	if e != nil {
		t.Fatal(e)
	}
	opts := &sdk.ClientOptions{MultiRoundTrip: &sdk.MultiRoundTripOptions{Disabled: true}, ElicitationHandler: func(context.Context, *sdk.ElicitRequest) (*sdk.ElicitResult, error) {
		return nil, errors.New("unexpected auto-retry")
	}}
	first, other := client(t, srv, opts), client(t, srv, opts)
	data := object{"request_id": uuid(), "action": "add", "app_ids": []int{91}}
	param := &sdk.CallToolParams{Name: "manage_apps", Arguments: data}
	start := func() string {
		r, e := first.CallTool(ctx, param)
		if e != nil || r.RequestState == "" {
			t.Fatalf("expected form %v %v", r, e)
		}
		return r.RequestState
	}
	reply := func(c *sdk.ClientSession, state, action string) {
		r, e := c.CallTool(ctx, &sdk.CallToolParams{Name: "manage_apps", Arguments: data, RequestState: state, InputResponses: sdk.InputResponseMap{"confirm": &sdk.ElicitResult{Action: action, Content: object{"approve": true}}}})
		if e != nil || !r.IsError {
			t.Fatalf("unexpected acceptance %v %v", r, e)
		}
	}
	key := start()
	data["app_ids"] = []int{72}
	reply(first, key, "accept")
	data["app_ids"] = []int{91}
	reply(first, key, "accept")
	key = start()
	data["request_id"] = uuid()
	reply(first, key, "accept")
	reply(other, start(), "accept")
	reply(first, start(), "decline")
	reply(first, start(), "cancel")
	var n int
	if e = p.QueryRow(ctx, "SELECT (SELECT count(*) FROM tracked_apps)+(SELECT count(*) FROM mcp_operations)").Scan(&n); e != nil || n != 0 {
		t.Fatal(n, e)
	}
}

func TestSubtitleFailureBelongsToRequest(t *testing.T) {
	p := database(t)
	ctx := t.Context()
	id, e := jobs.Accept(ctx, p, uuid(), "manage_lookup", make([]byte, 32), object{"parameters": object{"run_id": 29, "action": "subtitles"}}, func(tx pgx.Tx, op string) error {
		var sub int64
		e := tx.QueryRow(ctx, `INSERT INTO subtitle_requests(track_id,country,locale,title,version,url,state)
 VALUES(91,'BR','pt-BR','fixture','1','https://example.invalid','failed') RETURNING id`).Scan(&sub)
		if e != nil {
			return e
		}
		return jobs.Link(ctx, tx, op, "subtitles", sub, 91, "queued")
	})
	if e != nil {
		t.Fatal(e)
	}
	a := adapter{pool: p}
	out, e := a.progress(ctx, id, false, 25, 0)
	if e != nil || out["state"] != "failed" || out["pending"] != false {
		t.Fatal(out, e)
	}
}

func TestApprovalExplanations(t *testing.T) {
	for _, tc := range []struct {
		name, action, english, turkish string
	}{
		{"generate_ai", "", "Paid OpenRouter", "Ücretli OpenRouter"},
		{"manage_apps", "remove", "all markets", "Tüm pazarlardaki"},
		{"manage_watch", "hide", "Tracking continues", "takip devam eder"},
		{"manage_watch", "start", "each keyword every 24 hours", "Her kelime 24 saatte bir"},
		{"search_batch", "", "each submitted keyword once", "her kelime bir kez"},
		{"manage_job", "retry", "entire job group", "Tüm iş grubunu"},
	} {
		lines := strings.Split((args{Action: tc.action}).notice(tc.name), "\n")
		if len(lines) != 2 || !strings.Contains(lines[0], tc.english) || !strings.Contains(lines[1], tc.turkish) {
			t.Errorf("missing bilingual notice for %s/%s", tc.name, tc.action)
		}
	}
}
