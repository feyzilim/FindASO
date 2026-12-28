package search

import (
	"bytes"
	"errors"
	"findaso/internal/apple"
	"findaso/internal/catalog"
	"findaso/internal/jobs"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func startDiscovery(t *testing.T, s *Service, app int64, country, locale string) ChangedDiscovery {
	t.Helper()
	c := DiscoveryChange{RequestID: discoveryUUID(), Action: "start", App: app, Country: country, Locale: locale}
	d, e := s.ChangeDiscovery(t.Context(), s.pool, c)
	check(t, e)
	replay, e := s.ChangeDiscovery(t.Context(), s.pool, c)
	check(t, e)
	if replay != d {
		t.Fatal(replay, d)
	}
	return d
}
func visit(t *testing.T, s *Service) {
	t.Helper()
	_, err := s.loopTick(t.Context())
	check(t, err)
}
func TestContinuousUpgrade(t *testing.T) {
	ctx := t.Context()
	p := databaseSeeded(t, func(p *pgxpool.Pool) {
		seedDiscoverySchema(t, p, "043_ads_health.sql")
		_, e := p.Exec(ctx, `INSERT INTO apple_storefront_locales VALUES ('BR','BRA','Brazil','pt-BR',true,'pt_br',current_date);
 INSERT INTO loop_markets(country,locale) VALUES ('BR','pt-BR');
 UPDATE loop_settings SET enabled=true,target_country='BR',target_locale='pt-BR';
 INSERT INTO tracked_apps(track_id) VALUES (91),(92),(93),(94);
 INSERT INTO app_discovery_plans(track_id,country,locale,requested_locale,mode,batch_size,next_at)
 SELECT track_id,'BR','pt-BR','pt-BR',CASE track_id WHEN 93 THEN 'once' WHEN 94 THEN 'off' ELSE 'daily' END,10,
 CASE WHEN track_id<>94 THEN now() END FROM tracked_apps;
 INSERT INTO river_job(kind,args,queue,max_attempts,priority)
 SELECT 'lookup_fetch',jsonb_build_object('run_id',n),'fetch',3,4 FROM generate_series(1,2) n;
 INSERT INTO lookup_runs(country,locale,requested_locale,language,ids,job_id)
 SELECT 'BR','pt-BR','pt-BR','pt_br',ARRAY[90+id],id FROM river_job ORDER BY id;
 INSERT INTO lookup_targets(track_id,country,locale,run_id,next_at,discovery_only)
 SELECT 90+id,'BR','pt-BR',id,NULL,id=1 FROM lookup_runs;
 UPDATE app_discovery_plans SET lookup_run_id=track_id-90 WHERE track_id IN (91,92)`)
		check(t, e)
	})
	assertDB(t, p, `SELECT count(*)=5 AND count(*) FILTER(WHERE state='running' AND track_id IS NULL AND country='BR')=1
 AND count(*) FILTER(WHERE state='paused')=3 AND count(*) FILTER(WHERE state='history')=1 FROM discoveries`)
	assertDB(t, p, "SELECT count(*)=1 AND min(request_id)=1 FROM discovery_details WHERE kind='lookup_fetch'")
	assertDB(t, p, "SELECT count(*) FILTER(WHERE id=1 AND state='pending')=1 AND count(*) FILTER(WHERE id=2 AND state='available')=1 FROM river_job")
	assertDB(t, p, "SELECT NOT EXISTS(SELECT FROM app_discovery_plans WHERE mode<>'off') AND NOT EXISTS(SELECT FROM discovery_ai_runs)")
}
func TestContinuousOrderAndResume(t *testing.T) {
	ctx, s := t.Context(), lookupSearchService(t)
	p := s.pool
	loopSynced(t, p)
	assertDB(t, p, `SELECT count(*)=311 AND count(DISTINCT country)=175 AND
 (array_agg(country ORDER BY ordinal))[1:10]=ARRAY['US','GB','CN','JP','BR','RU','DE','IN','VN','FR'] FROM discovery_order`)
	_, e := catalog.TrackApps(ctx, p, []int64{91, 92})
	check(t, e)
	tickets, e := s.Catalog.Start(ctx, apple.LookupQuery{Country: "BR", IDs: []int64{91}}, false)
	check(t, e)
	completeDiscoveryLookup(t, s, tickets[0].RunID, `{"resultCount":1,"results":[{"trackId":91,"kind":"software","trackName":"PDF Scanner Pro","description":"fast smart copy"}]}`)
	d := startDiscovery(t, s, 91, "BR", "pt-BR")
	visit(t, s)
	assertDB(t, p, `SELECT w.term='pdf' AND h.fresh FROM discovery_hits h JOIN search_runs r ON r.id=h.run_id JOIN search_watches w ON w.id=r.watch_id`)
	run := queuedLoopRun(t, s, "BR")
	other := DiscoveryChange{Action: "start", RequestID: discoveryUUID(), App: 92, Country: "BR", Locale: "pt-BR"}
	_, e = s.ChangeDiscovery(ctx, p, other)
	var conflict *DiscoveryConflict
	if !errors.As(e, &conflict) || conflict.ID != d.ID {
		t.Fatal(e)
	}
	other.StopID = d.ID
	other.StopRevision = d.Revision
	second, e := s.ChangeDiscovery(ctx, p, other)
	check(t, e)
	_, wait, e := s.begin(ctx, run)
	check(t, e)
	if wait <= 0 {
		t.Fatal("paused permit")
	}
	visit(t, s)
	_, e = s.ChangeDiscovery(ctx, p, DiscoveryChange{Action: "resume", RequestID: discoveryUUID(), ID: d.ID, Revision: 2, StopID: second.ID, StopRevision: 1})
	check(t, e)
	assertDB(t, p, "SELECT count(*)=1 AND bool_and(j.kind='search_fetch') FROM loop_active_waiting w JOIN river_job j ON j.id=w.job_id")
	// The fixture archived the manual Lookup directly; finish its simulated queue job.
	_, e = p.Exec(ctx, "UPDATE river_job SET state='completed',finalized_at=now() WHERE kind='lookup_fetch' AND state='available' AND priority<4")
	check(t, e)
	_, e = s.fetch(ctx, run)
	check(t, e)
	check(t, s.Process(ctx, run))
	visit(t, s)
	var out bytes.Buffer
	check(t, s.DiscoveryResults(ctx, d.ID, 0, 50, "", KeywordFilters{}, &out))
	if !strings.Contains(out.String(), "scanner") {
		t.Fatal(out.String())
	}
	_, e = s.ChangeDiscovery(ctx, p, DiscoveryChange{Action: "delete", ID: d.ID, Revision: 3, RequestID: discoveryUUID()})
	check(t, e)
	assertDB(t, p, "SELECT count(*)=1 FROM search_runs WHERE state='done'")
	assertDB(t, p, "SELECT count(*)=2 FROM search_watch_sources WHERE source='app'")
}
func TestContinuousPriority(t *testing.T) {
	g := loopBuild(t, LoopInput{Country: "US", Locale: "en-US", Apps: []LoopApp{{ID: 1, Title: "PDF Scanner Pro", Subtitle: "Scan Documents", Description: strings.Repeat("copy edit ", 300)}}})
	var names []string
	for _, item := range priorityTerms(g) {
		names = append(names, item.Term)
	}
	if strings.Join(names, ",") != "pdf,scanner,pro,scan,documents,pdf scanner,scanner pro,scan documents,pdf scanner pro,copy,edit" {
		t.Fatal(names)
	}
}
func TestContinuousRotation(t *testing.T) {
	ctx, s := t.Context(), lookupSearchService(t)
	p := s.pool
	loopSynced(t, p)
	d := startDiscovery(t, s, 0, "", "")
	queueMarket(t, s, "US", "en-US", 14)
	queueMarket(t, s, "GB", "en-GB", 14)
	for i := 0; i < 10; i++ {
		visit(t, s)
		run := queuedLoopRun(t, s, "US")
		_, e := p.Exec(ctx, "UPDATE apple_budget SET next_at=now()")
		check(t, e)
		_, e = s.fetch(ctx, run)
		check(t, e)
		check(t, s.Process(ctx, run))
		if i == 5 {
			_, e = s.ChangeDiscovery(ctx, p, DiscoveryChange{Action: "pause", ID: d.ID, Revision: 1, RequestID: discoveryUUID()})
			check(t, e)
			_, e = s.ChangeDiscovery(ctx, p, DiscoveryChange{Action: "resume", ID: d.ID, Revision: 2, RequestID: discoveryUUID()})
			check(t, e)
		}
	}
	visit(t, s)
	visit(t, s)
	assertDB(t, p, "SELECT count(*) FILTER(WHERE country='US')=10 AND count(*) FILTER(WHERE country='GB')=1 FROM discovery_hits")
}
func TestContinuousAppArchive(t *testing.T) {
	ctx, s := t.Context(), lookupSearchService(t)
	p := s.pool
	loopSynced(t, p)
	_, err := catalog.TrackApps(ctx, p, []int64{91})
	check(t, err)
	tickets, err := s.Catalog.Start(ctx, apple.LookupQuery{Country: "BR", IDs: []int64{91}}, false)
	check(t, err)
	loopMeasurement(t, s, "cores", "pt-BR", "", time.Now().Add(-time.Hour), 200)
	completeDiscoveryLookup(t, s, tickets[0].RunID, `{"resultCount":1,"results":[{"trackId":91,"kind":"software","trackName":"Cores Papel"}]}`)
	startDiscovery(t, s, 91, "BR", "pt-BR")
	visit(t, s)
	assertDB(t, p, "SELECT count(*)=2 AND count(*) FILTER(WHERE fresh)=1 FROM discovery_hits")
}

func TestContinuousDeleteDetails(t *testing.T) {
	ctx, s := t.Context(), lookupSearchService(t)
	loopSynced(t, s.pool)
	_, err := catalog.TrackApps(ctx, s.pool, []int64{91})
	check(t, err)
	d := startDiscovery(t, s, 91, "BR", "pt-BR")
	visit(t, s)
	assertDB(t, s.pool, "SELECT count(*)=1 FROM loop_active_waiting")
	_, err = s.ChangeDiscovery(ctx, s.pool, DiscoveryChange{Action: "delete", RequestID: discoveryUUID(), ID: d.ID, Revision: d.Revision})
	check(t, err)
	assertDB(t, s.pool, "SELECT r.state='cancelled' AND j.state='cancelled' FROM lookup_runs r JOIN river_job j ON r.job_id=j.id")
	assertDB(t, s.pool, "SELECT count(*)=0 FROM http_attempts")
}

func TestContinuousSplitOwner(t *testing.T) {
	ctx, s := t.Context(), lookupSearchService(t)
	p := s.pool
	loopSynced(t, p)
	_, err := catalog.TrackApps(ctx, p, []int64{91, 92})
	check(t, err)
	a := startDiscovery(t, s, 91, "BR", "pt-BR")
	visit(t, s)
	b, err := s.ChangeDiscovery(ctx, p, DiscoveryChange{Action: "start", RequestID: discoveryUUID(), App: 92, Country: "BR", Locale: "pt-BR", StopID: a.ID, StopRevision: 1})
	check(t, err)
	visit(t, s)
	// Model the split of [91,92] into the original [92] and the spare [91].
	check(t, pgx.BeginFunc(ctx, p, func(tx pgx.Tx) error {
		_, e := tx.Exec(ctx, `UPDATE discovery_details SET request_id=2 WHERE discovery_id=1;
 UPDATE discovery_markets SET lookup_id=2 WHERE discovery_id=1`)
		if e != nil {
			return e
		}
		return jobs.SplitDiscoveryLookup(ctx, tx, 2, 1, []int64{91})
	}))
	_, err = s.ChangeDiscovery(ctx, p, DiscoveryChange{Action: "resume", RequestID: discoveryUUID(), ID: a.ID, Revision: 2, StopID: b.ID, StopRevision: 1})
	check(t, err)
	assertDB(t, p, "SELECT count(*)=1 AND min(request_id)=1 FROM discovery_details WHERE discovery_id=1")
	assertDB(t, p, "SELECT lookup_id=1 FROM discovery_markets WHERE discovery_id=1")
	assertDB(t, p, "SELECT count(*)=1 AND min(r.id)=1 FROM loop_active_waiting w JOIN lookup_runs r ON r.job_id=w.job_id")
}

func TestContinuousPausedAI(t *testing.T) {
	s, _ := aiFixture(t)
	ctx := t.Context()
	loopSynced(t, s.pool)
	cfg, err := s.AISettings(ctx)
	check(t, err)
	c := DiscoveryChange{Action: "start", RequestID: discoveryUUID(), App: 91, Country: "BR", Locale: "pt-BR", AI: true, AIRevision: cfg.Revision + 1}
	if _, err = s.ChangeDiscovery(ctx, s.pool, c); !errors.Is(err, ErrDiscoveryStale) {
		t.Fatal(err)
	}
	c.AIRevision = cfg.Revision
	d, err := s.ChangeDiscovery(ctx, s.pool, c)
	check(t, err)
	visit(t, s)
	assertDB(t, s.pool, "SELECT count(*)=0 FROM discovery_ai_runs")
	_, err = s.pool.Exec(ctx, "UPDATE river_job SET state='completed',finalized_at=now() WHERE kind='lookup_fetch' AND state='available'")
	check(t, err)
	for range 15 {
		var run int64
		check(t, s.pool.QueryRow(ctx, "SELECT coalesce(max(id),0) FROM search_runs WHERE state='queued'").Scan(&run))
		if run == 0 {
			break
		}
		_, err = s.pool.Exec(ctx, "UPDATE apple_budget SET next_at=now()")
		check(t, err)
		_, err = s.fetch(ctx, run)
		check(t, err)
		check(t, s.Process(ctx, run))
		visit(t, s)
	}
	assertDB(t, s.pool, "SELECT count(*)=1 FROM discovery_generations")
	_, err = s.ChangeDiscovery(ctx, s.pool, DiscoveryChange{Action: "pause", RequestID: discoveryUUID(), ID: d.ID, Revision: 1})
	check(t, err)
	calls := 0
	s.aiClient.Transport = aiTransport(func(*http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"choices":[{"finish_reason":"stop","message":{"content":"{\"keywords\":[\"notas privadas\"]}"}}]}`))}, nil
	})
	if s.fetchAI(ctx, 1) == nil || calls != 0 {
		t.Fatal("paused generation was not parked")
	}
	_, err = s.ChangeDiscovery(ctx, s.pool, DiscoveryChange{Action: "resume", RequestID: discoveryUUID(), ID: d.ID, Revision: 2})
	check(t, err)
	check(t, s.fetchAI(ctx, 1))
	check(t, s.parseAI(ctx, 1))
	_, err = s.pool.Exec(ctx, "UPDATE discovery_markets SET due_at=now()")
	check(t, err)
	visit(t, s)
	if calls != 1 {
		t.Fatal(calls)
	}
	assertDB(t, s.pool, "SELECT published FROM discovery_generations")
	assertDB(t, s.pool, "SELECT count(*)=1 FROM discovery_hits WHERE source='ai'")
}

func TestContinuousArchiveBetweenFreshTerms(t *testing.T) {
	ctx, s := t.Context(), lookupSearchService(t)
	loopSynced(t, s.pool)
	_, err := catalog.TrackApps(ctx, s.pool, []int64{91})
	check(t, err)
	tickets, err := s.Catalog.Start(ctx, apple.LookupQuery{Country: "BR", IDs: []int64{91}}, false)
	check(t, err)
	for _, term := range []string{"papel", "tinta", "selo"} {
		loopMeasurement(t, s, term, "pt-BR", "", time.Now().Add(-time.Hour), 200)
	}
	completeDiscoveryLookup(t, s, tickets[0].RunID, `{"resultCount":1,"results":[{"trackId":91,"kind":"software","trackName":"cores papel tinta selo livro"}]}`)
	startDiscovery(t, s, 91, "BR", "pt-BR")
	visit(t, s)
	run := queuedLoopRun(t, s, "BR")
	_, err = s.pool.Exec(ctx, "UPDATE river_job SET state='completed',finalized_at=now() WHERE kind='lookup_fetch' AND state='available'")
	check(t, err)
	_, err = s.fetch(ctx, run)
	check(t, err)
	check(t, s.Process(ctx, run))
	visit(t, s)
	assertDB(t, s.pool, "SELECT count(*)=5 AND count(*) FILTER(WHERE fresh)=2 FROM discovery_hits")
}

func TestKeywordSuggestions(t *testing.T) {
	ctx, s := t.Context(), lookupSearchService(t)
	p := s.pool
	loopSynced(t, p)
	q := apple.LookupQuery{Country: "BR", IDs: []int64{91}}
	tickets, err := s.Catalog.Start(ctx, q, false)
	check(t, err)
	completeDiscoveryLookup(t, s, tickets[0].RunID, `{"resultCount":1,"results":[{"trackId":91,"kind":"software","trackName":"PDF Pro","version":"1","description":"private description"}]}`)
	got, err := s.KeywordSuggestions(ctx, q)
	check(t, err)
	if got.Name != "PDF Pro" || strings.Join(got.Title, ",") != "pdf,pro,pdf pro" || len(got.Subtitle) != 0 {
		t.Fatal(got)
	}
	_, err = p.Exec(ctx, `WITH q AS (
		INSERT INTO subtitle_requests(track_id,country,locale,title,version,url,state)
		VALUES (91,'BR','pt-BR','PDF Pro','1','test','done') RETURNING id
	), a AS (
		INSERT INTO http_attempts(subtitle_id,url) SELECT id,'test' FROM q RETURNING id,subtitle_id
	), h AS (
		INSERT INTO http_responses(attempt_id,received_at,status,content_type,body_gzip,body_sha256,error_message)
		SELECT id,now()+interval '1 day',200,'text/html','x',repeat('x',32)::bytea,'' FROM a RETURNING attempt_id,received_at
	) INSERT INTO app_subtitles SELECT a.subtitle_id,h.attempt_id,h.received_at,'pt-BR','Pro Fast Scan' FROM h JOIN a ON a.id=h.attempt_id`)

	check(t, err)
	got, err = s.KeywordSuggestions(ctx, q)
	check(t, err)
	if strings.Join(got.Subtitle, ",") != "fast,scan,pro fast" {
		t.Fatal(got)
	}
	q.Country = "US"
	got, err = s.KeywordSuggestions(ctx, q)
	check(t, err)
	if got.Name != "" || len(got.Title)+len(got.Subtitle) != 0 {
		t.Fatal(got)
	}
	assertDB(t, p, "SELECT NOT EXISTS(SELECT FROM search_runs) AND NOT EXISTS(SELECT FROM discoveries)")
}
