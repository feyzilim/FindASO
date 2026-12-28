package search

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"findaso/internal/apple"
	"findaso/internal/catalog"
	"findaso/internal/openrouter"
)

type aiTransport func(*http.Request) (*http.Response, error)

func (f aiTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

const fakeAIKey = "sk-or-testing-1234567890abcdefgh"

func aiFixture(t *testing.T) (*Service, Discovery) {
	t.Helper()
	s, ctx := lookupSearchService(t), t.Context()
	d := Discovery{91, "BR", "pt-BR", 2}
	_, err := catalog.TrackApps(ctx, s.pool, []int64{91})
	check(t, err)
	s.SetAIKey([]byte(strings.Repeat("x", 32)))
	check(t, s.SaveAI(ctx, "fixture/model", fakeAIKey))
	tickets, err := s.Catalog.Start(ctx, apple.LookupQuery{IDs: []int64{91}, Country: "BR", Locale: "pt-BR"}, false)
	check(t, err)
	completeDiscoveryLookup(t, s, tickets[0].RunID, `{"resultCount":1,"results":[{"trackId":91,"kind":"software","trackName":"Caderno","description":"Registre suas ideias. https://example.com/test"}]}`)
	return s, d
}

func TestAIIsOptInAndCached(t *testing.T) {
	s, d := aiFixture(t)
	ctx := t.Context()
	var calls atomic.Int32
	s.aiClient.Transport = aiTransport(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		b, _ := io.ReadAll(r.Body)
		if r.URL.Path != "/api/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer "+fakeAIKey || !strings.Contains(string(b), "pt-BR") || !strings.Contains(string(b), "Caderno") || strings.Contains(string(b), "example.com") || strings.Contains(string(b), fakeAIKey) {
			t.Error("invalid AI request")
		}
		resp, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]string{"content": `{"keywords":["Diário    Pessoal","diário pessoal","https://bad.test","123","listas de tarefas"]}`}}}})
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(resp)))}, nil
	})
	p, err := s.PreviewWithAI(ctx, d, true)
	check(t, err)
	if p.AI == nil || p.AI.State != "none" {
		t.Fatal(p)
	}
	assertDB(t, s.pool, "SELECT count(*)=0 FROM discovery_ai_runs")
	var wg sync.WaitGroup
	for range 3 {
		wg.Go(func() {
			r, e := s.GenerateAI(ctx, d)
			if e != nil || r.RunID != 1 {
				t.Error(r, e)
			}
		})
	}
	wg.Wait()
	assertDB(t, s.pool, `SELECT count(*)=1 AND bool_and(state='queued') FROM discovery_ai_runs`)
	assertDB(t, s.pool, `SELECT count(*)=1 FROM river_job WHERE queue='discovery_ai'`)
	check(t, s.fetchAI(ctx, 1))
	check(t, s.fetchAI(ctx, 1))
	assertDB(t, s.pool, `SELECT state='processing' AND octet_length(response_body)>0 AND cardinality(terms)=0 FROM discovery_ai_runs`)
	if _, e := s.pool.Exec(ctx, "UPDATE discovery_ai_runs SET response_body='changed'"); e == nil {
		t.Fatal("archive overwritten")
	}
	check(t, s.parseAI(ctx, 1))
	check(t, s.parseAI(ctx, 1))
	p, err = s.PreviewWithAI(ctx, d, true)
	check(t, err)
	if len(p.Candidates) != 2 || p.AI.Count != 2 || p.Candidates[0].Term != "diário pessoal" || p.Candidates[0].Reason != "ai" || p.Candidates[0].Score != nil || p.Candidates[1].Reason != "ai" {
		t.Fatal(p)
	}
	local, err := s.PreviewDiscovery(ctx, d)
	check(t, err)
	if local.AI != nil || len(local.Candidates) != 1 {
		t.Fatal(local)
	}
	check(t, s.ConfigureDiscoveryAI(ctx, "once", d, true))
	check(t, s.Schedule(ctx))
	check(t, s.Schedule(ctx))
	assertDB(t, s.pool, `SELECT count(*)=2 AND count(*) FILTER(WHERE reason='ai')=2 FROM app_discovery_searches`)
	assertDB(t, s.pool, `SELECT EXISTS(SELECT FROM keyword_candidate_sources WHERE source='ai:fixture/model #1')`)
	if calls.Load() != 1 {
		t.Fatal(calls.Load())
	}
	check(t, s.SaveAI(ctx, "fixture/second", ""))
	p, err = s.PreviewWithAI(ctx, d, true)
	check(t, err)
	if p.AI.State != "none" {
		t.Fatal("cross-model replay")
	}
	// Reopening a stopped plan on a pre-AI binary may not restore consent.
	_, err = s.pool.Exec(ctx, "UPDATE app_discovery_plans SET mode='daily',next_at=now() WHERE mode='off'")
	check(t, err)
	assertDB(t, s.pool, "SELECT mode='daily' AND NOT use_ai FROM app_discovery_plans")
	check(t, s.DeleteAI(ctx))
	if _, err := s.GenerateAI(ctx, d); err != ErrAISettings {
		t.Fatal(err)
	}
}
func TestAIScheduledFailureFallsBack(t *testing.T) {
	s, d := aiFixture(t)
	ctx := t.Context()
	s.aiClient.Transport = aiTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 429, Body: io.NopCloser(strings.NewReader("busy"))}, nil
	})
	check(t, s.ConfigureDiscoveryAI(ctx, "enable", d, true))
	check(t, s.Schedule(ctx))
	check(t, s.Schedule(ctx))
	assertDB(t, s.pool, "SELECT count(*)=1 FROM discovery_ai_runs")
	assertDB(t, s.pool, "SELECT count(*)=0 FROM app_discovery_searches")
	check(t, s.fetchAI(ctx, 1))
	assertDB(t, s.pool, "SELECT state='failed' AND error_code='rate_limit' AND http_status=429 FROM discovery_ai_runs")
	again, e := s.GenerateAI(ctx, d)
	check(t, e)
	if again.State != "failed" || again.RetryAfter <= 0 || again.RunID != 1 {
		t.Fatal(again)
	}
	_, err := s.pool.Exec(ctx, "UPDATE app_discovery_plans SET next_at=now()")
	check(t, err)
	check(t, s.Schedule(ctx))
	assertDB(t, s.pool, "SELECT last_search_count=1 AND mode='daily' FROM app_discovery_plans")
	assertDiscoveryProgress(t, s, "planned", "fallback")
	assertDB(t, s.pool, "SELECT count(*)=1 FROM discovery_ai_runs")
	check(t, s.DeleteAI(ctx))
	assertDB(t, s.pool, "SELECT NOT use_ai FROM app_discovery_plans")
	assertDiscoveryProgress(t, s, "planned", "fallback")
	_, err = s.pool.Exec(ctx, "UPDATE app_discovery_plans SET next_at=now()")
	check(t, err)
	check(t, s.scheduleDiscovery(ctx))
	assertDiscoveryProgress(t, s, "lookup_pending", "")
}

func TestAIQueueChecksSettingsBeforeNetwork(t *testing.T) {
	s, d := aiFixture(t)
	ctx := t.Context()
	s.aiClient.Transport = aiTransport(func(*http.Request) (*http.Response, error) { t.Fatal("cancelled job called provider"); return nil, nil })
	run, err := s.GenerateAI(ctx, d)
	check(t, err)
	path := t.TempDir() + "/space"
	check(t, os.WriteFile(path, []byte("1024"), 0600))
	t.Setenv("FINDASO_DISK_REPORT", path)
	if e := s.fetchAI(ctx, run.RunID); e == nil {
		t.Fatal("request not paused")
	}
	assertDB(t, s.pool, "SELECT state='queued' AND started_at IS NULL FROM discovery_ai_runs")
	check(t, os.WriteFile(path, []byte("2097152"), 0600))
	check(t, s.DeleteAI(ctx))
	check(t, s.fetchAI(ctx, run.RunID))
	assertDB(t, s.pool, "SELECT state='failed' AND error_code='cancelled' FROM discovery_ai_runs")
}

func TestAIQueuedSettingsChanges(t *testing.T) {
	for _, tc := range []struct {
		name, model, key string
		keep             bool
	}{
		{"same_model", "fixture/model", "", true},
		{"same_credentials", "fixture/model", fakeAIKey, true},
		{"new_model", "fixture/second", "", false},
		{"new_key", "fixture/model", fakeAIKey + "2", false},
		{"delete", "", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, d := aiFixture(t)
			ctx := t.Context()
			calls := 0
			s.aiClient.Transport = aiTransport(func(*http.Request) (*http.Response, error) {
				calls++
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"choices":[{"finish_reason":"stop","message":{"content":"{\"keywords\":[]}"}}]}`))}, nil
			})
			run, err := s.GenerateAI(ctx, d)
			check(t, err)
			if tc.name == "delete" {
				check(t, s.DeleteAI(ctx))
			} else {
				check(t, s.SaveAI(ctx, tc.model, tc.key))
			}
			check(t, s.fetchAI(ctx, run.RunID))
			check(t, s.fetchAI(ctx, run.RunID))
			if tc.keep {
				if calls != 1 {
					t.Fatalf("unchanged credentials led to %d calls", calls)
				}
				check(t, s.parseAI(ctx, run.RunID))
				assertDB(t, s.pool, `SELECT a.state='done' AND a.settings_at=c.updated_at
					FROM discovery_ai_runs a CROSS JOIN openrouter_settings c`)
				return
			}
			if calls != 0 {
				t.Fatal("used revoked credentials")
			}
			assertDB(t, s.pool, "SELECT state='failed' AND error_code='cancelled' AND started_at IS NULL FROM discovery_ai_runs")
			if tc.name == "new_key" {
				check(t, s.ConfigureDiscoveryAI(ctx, "once", d, true))
				check(t, s.scheduleDiscovery(ctx))
				check(t, s.scheduleDiscovery(ctx))
				assertDB(t, s.pool, `SELECT count(*)=1 FROM discovery_ai_runs a JOIN openrouter_settings c
					ON c.updated_at=a.settings_at WHERE a.state='queued' AND a.from_plan`)
			}
		})
	}
}

func TestAISettingsChangedDuringClaim(t *testing.T) {
	s, d := aiFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	var calls atomic.Int32
	s.aiClient.Transport = aiTransport(func(*http.Request) (*http.Response, error) {
		calls.Add(1)
		return nil, context.Canceled
	})
	run, err := s.GenerateAI(ctx, d)
	check(t, err)
	tx, err := s.pool.Begin(ctx)
	check(t, err)
	defer tx.Rollback(context.Background())
	_, err = tx.Exec(ctx, "SELECT id FROM discovery_ai_runs FOR UPDATE")
	check(t, err)
	done := make(chan error, 1)
	go func() { done <- s.fetchAI(ctx, run.RunID) }()
	for {
		var blocked bool
		check(t, s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM pg_stat_activity WHERE datname=current_database()
			AND $1=ANY(pg_blocking_pids(pid)))`, int32(tx.Conn().PgConn().PID())).Scan(&blocked))
		if blocked {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	check(t, s.DeleteAI(ctx))
	check(t, tx.Commit(ctx))
	check(t, <-done)
	if calls.Load() != 0 {
		t.Fatal("worker used credentials deleted while waiting for the run")
	}
	assertDB(t, s.pool, "SELECT state='failed' AND error_code='cancelled' AND started_at IS NULL FROM discovery_ai_runs")
}

func TestAIParseAndCacheExpiry(t *testing.T) {
	s, d := aiFixture(t)
	ctx := t.Context()
	s.aiClient.Transport = aiTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"choices":[{"finish_reason":"stop","message":{"content":"{\"keywords\":[\"Lista de notas\"]}"}}]}`))}, nil
	})
	r, err := s.GenerateAI(ctx, d)
	check(t, err)
	check(t, s.fetchAI(ctx, r.RunID))
	check(t, s.parseAI(ctx, r.RunID))
	assertDB(t, s.pool, "SELECT state='done' AND terms=ARRAY['lista de notas'] FROM discovery_ai_runs")
	check(t, s.SaveAI(ctx, "fixture/old", ""))
	_, err = s.pool.Exec(ctx, `INSERT INTO discovery_ai_runs(track_id,country,locale,version_id,model,settings_at,request_body,from_plan,state,created_at,terms,suggestion_limit)
SELECT track_id,country,locale,version_id,'fixture/old',settings_at,request_body,from_plan,state,now()-interval '25 hours',terms,suggestion_limit FROM discovery_ai_runs`)
	check(t, err)
	next, err := s.GenerateAI(ctx, d)
	check(t, err)
	if next.RunID != 3 || next.State != "queued" {
		t.Fatal(next)
	}
}

func TestDelayedAIParsingIsLocal(t *testing.T) {
	s, d := aiFixture(t)
	ctx := t.Context()
	raw := `{"choices":[{"finish_reason":"stop","message":{"content":"{\"keywords\":[\"Lista de notas\"]}"}}]}`
	_, err := s.pool.Exec(ctx, `INSERT INTO discovery_ai_runs(track_id,country,locale,version_id,model,settings_at,request_body,from_plan,state,created_at,received_at,response_body,http_status,suggestion_limit)
    SELECT 91,'BR','pt-BR',v.id,a.model,a.updated_at,'{}',false,'processing',now()-interval '7 minutes',now()-interval '6 minutes',$1,200,100
    FROM openrouter_settings a CROSS JOIN app_versions v LIMIT 1`, []byte(raw))
	check(t, err)
	recovered, err := s.GenerateAI(ctx, d)
	check(t, err)
	if recovered.RunID != 1 || recovered.State != "done" || recovered.Count != 1 {
		t.Fatal(recovered)
	}
	assertDB(t, s.pool, "SELECT count(*)=0 FROM river_job WHERE queue='discovery_ai'")
}

func TestAIExcludesFullKnowledgeAndUnscannedPredictions(t *testing.T) {
	s, d := aiFixture(t)
	ctx := t.Context()
	_, err := s.pool.Exec(ctx, `INSERT INTO keyword_candidates(track_id,country,locale,keyword_key,term,discovery_score,current_sources)
 SELECT 91,'BR','pt-BR','nota '||n,'nota '||n,20,'[]' FROM generate_series(1,150)n`)
	check(t, err)
	_, err = s.pool.Exec(ctx, `INSERT INTO discovery_ai_runs(track_id,country,locale,version_id,model,settings_at,request_body,from_plan,state,terms)
 SELECT 91,'BR','pt-BR',id,'fixture/model',now(),'{}',false,'done',ARRAY['ideia antiga'] FROM app_versions LIMIT 1`)
	check(t, err)
	_, err = s.pool.Exec(ctx, `INSERT INTO tracked_apps(track_id) VALUES(92);
 INSERT INTO keyword_candidates(track_id,country,locale,keyword_key,term,discovery_score,current_sources) VALUES(92,'BR','pt-BR','private','outra conta',10,'[]')`)
	check(t, err)
	r, err := s.GenerateAI(ctx, d)
	check(t, err)
	if r.RunID != 2 || r.State != "queued" {
		t.Fatal("legacy 40-term cache blocked new request", r)
	}
	assertDB(t, s.pool, "SELECT array_agg(suggestion_limit ORDER BY id)=ARRAY[40,100] FROM discovery_ai_runs")
	s.aiClient.Transport = aiTransport(func(req *http.Request) (*http.Response, error) {
		body, _ := io.ReadAll(req.Body)
		excluded, err := openrouter.Exclusions(body)
		check(t, err)
		for _, v := range []string{"nota 1", "nota 150", "caderno", "ideia antiga"} {
			if !slices.Contains(excluded, v) {
				t.Fatal("missing", v)
			}
		}
		if slices.Contains(excluded, "outra conta") {
			t.Fatal("unrelated app")
		}
		values := []string{"NOTA  150", "Ideia antiga", "caderno", "Ideia recente", "ação", "AÇÃO"}
		for i := range 130 {
			values = append(values, fmt.Sprintf("nova nota %d", i))
		}
		content, _ := json.Marshal(map[string]any{"keywords": values})
		raw, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]string{"content": string(content)}}}})
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(raw)))}, nil
	})
	check(t, s.fetchAI(ctx, r.RunID))
	_, err = s.pool.Exec(ctx, `INSERT INTO keyword_candidates(track_id,country,locale,keyword_key,term,discovery_score,current_sources) VALUES(91,'BR','pt-BR','ideia recente','ideia recente',0,'[]')`)
	check(t, err)
	check(t, s.parseAI(ctx, r.RunID))
	d.Limit = 200
	p, err := s.PreviewWithAI(ctx, d, true)
	check(t, err)
	if p.AI.Count != 100 || len(p.Candidates) != 100 || p.Candidates[0].Term != "ação" || p.Candidates[99].Term != "nova nota 98" {
		t.Fatal(p.AI)
	}
	// A keyword learned after parsing is excluded even from the cached preview.
	_, err = s.pool.Exec(ctx, `INSERT INTO keyword_candidates(track_id,country,locale,keyword_key,term,discovery_score,current_sources) VALUES(91,'BR','pt-BR','ação','ação',0,'[]')`)
	check(t, err)
	p, err = s.PreviewWithAI(ctx, d, true)
	check(t, err)
	if len(p.Candidates) != 99 || p.Candidates[0].Term != "nova nota 0" {
		t.Fatal(len(p.Candidates))
	}
}

func TestAIEmptyListDoesNotScanKnownTerms(t *testing.T) {
	s, d := aiFixture(t)
	ctx := t.Context()
	s.aiClient.Transport = aiTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"choices":[{"finish_reason":"stop","message":{"content":"{\"keywords\":[]}"}}]}`))}, nil
	})
	r, err := s.GenerateAI(ctx, d)
	check(t, err)
	check(t, s.fetchAI(ctx, r.RunID))
	check(t, s.parseAI(ctx, r.RunID))
	cached, err := s.GenerateAI(ctx, d)
	check(t, err)
	if cached.RunID != r.RunID || cached.Count != 0 || cached.State != "done" {
		t.Fatal(cached)
	}
	check(t, s.ConfigureDiscoveryAI(ctx, "once", d, true))
	check(t, s.Schedule(ctx))
	check(t, s.Schedule(ctx))
	assertDB(t, s.pool, "SELECT last_search_count=0 AND mode='off' FROM app_discovery_plans")
	assertDiscoveryProgress(t, s, "no_candidates", "")
	assertDB(t, s.pool, "SELECT count(*)=0 FROM app_discovery_searches")
}

func TestMinimumDiscoveryKeywords(t *testing.T) {
	terms := []string{"a", "ç", "1", "3D", "AI"}
	if got := aiTerms("tr", terms, map[string]string{}); !slices.Equal(got, []string{"3d", "aı"}) {
		t.Fatal(got)
	}
	out := (Discovery{Locale: "en-US"}).expandWithAI("Notes", "", nil, nil, &AIResult{State: "done", Terms: terms})
	if !slices.ContainsFunc(out, func(c candidate) bool { return c.Term == "3D" }) || slices.ContainsFunc(out, func(c candidate) bool { return !apple.HasMinKeywordLength(c.Term) }) {
		t.Fatal(out)
	}
}
