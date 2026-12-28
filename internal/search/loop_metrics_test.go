package search

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestLoopMetricsArrivals(t *testing.T) {
	ctx, s := t.Context(), lookupSearchService(t)
	p, trace := traceLoopReads(t, s.pool)
	loopSynced(t, p)
	now := time.Now()
	run := loopMeasurement(t, s, "positive", "", "cores", now.Add(-time.Hour), 200)
	check(t, s.Process(ctx, run)) // replay cannot increase the denominator
	loopMeasurement(t, s, "zero", "", "", now.Add(-2*time.Hour), 200)
	loopMeasurement(t, s, "old", "", "", now.Add(-25*time.Hour), 200)
	loopMeasurement(t, s, "future", "", "", now.Add(time.Hour), 200)
	loopMeasurement(t, s, "failure", "", "", now.Add(-time.Hour), 503)
	loopMeasurement(t, s, "other", "en-GB", "", now.Add(-time.Hour), 200)
	_, err := p.Exec(ctx, `INSERT INTO subtitle_requests(track_id,country,locale,title,version,url,created_at) VALUES
		(1,'BR','pt-BR','shared','1','test',now()-interval '2 hours'),
		(2,'BR','pt-BR','manual','1','test',now()-interval '1 hour'),
		(3,'BR','pt-BR','old','1','test',now()-interval '25 hours'),
		(4,'BR','pt-BR','future','1','test',now()+interval '1 hour'),
		(5,'GB','en-GB','other','1','test',now()-interval '1 hour');
		INSERT INTO loop_requests(subtitle_id,shared_at) SELECT id,CASE WHEN track_id=1 THEN now() END
			FROM subtitle_requests WHERE track_id<>2;
		INSERT INTO http_attempts(subtitle_id,url) VALUES (1,'test'),(1,'test')`)
	check(t, err)
	// Both read surfaces report the same window, even before a round opens.
	api, err := LoopProgress(ctx, p, "BR", "")
	check(t, err)
	cli, err := ReadLoop(ctx, p, "BR", "pt-BR", 0, 10)
	check(t, err)
	for _, value := range []any{api, cli} {
		raw, err := json.Marshal(value)
		check(t, err)
		var obj map[string]json.RawMessage
		check(t, json.Unmarshal(raw, &obj))
		for key, want := range map[string]string{
			"completed_searches_24h": "2", "new_page_jobs_24h": "1", "new_page_jobs_per_search_24h": "0.5",
			"oldest_word_age_seconds": "null", "oldest_first10_age_seconds": "null", "next_round_words": "0",
		} {
			if string(obj[key]) != want {
				t.Fatalf("%s expected %s in %s", key, want, raw)
			}
		}
	}
	if trace.counts.Load() != 1 {
		t.Fatal("CLI and API did not reuse the same word count")
	}
	other, err := LoopProgress(ctx, p, "BR", "en-GB")
	check(t, err)
	if other.CompletedSearches24h != 1 || other.NewPageJobs24h != 0 || other.NewPageJobsPerSearch24h == nil || *other.NewPageJobsPerSearch24h != 0 {
		t.Fatal(other.LoopMetrics)
	}
	empty, err := LoopProgress(ctx, p, "GB", "en-GB")
	check(t, err)
	if empty.CompletedSearches24h != 0 || empty.NewPageJobs24h != 1 || empty.NewPageJobsPerSearch24h != nil {
		t.Fatal(empty.LoopMetrics)
	}
	assertDB(t, p, "SELECT NOT EXISTS(SELECT FROM loop_rounds) AND NOT EXISTS(SELECT FROM river_job)")
	reads := trace.counts.Load()
	step, err := AdvanceLoop(ctx, p, "BR", "", 10, 10)
	check(t, err)
	if step.LoopMetrics != nil || trace.counts.Load() != reads {
		t.Fatal("advancing the round measured the next intake")
	}
}

func TestLoopMetricsWordAgeUpgrade(t *testing.T) {
	ctx := t.Context()
	p := databaseSeeded(t, func(db *pgxpool.Pool) {
		seedDiscoverySchema(t, db, "036_discovery_lookup.sql")
		_, err := db.Exec(ctx, `INSERT INTO apple_storefront_locales VALUES ('BR','BRA','Brazil','pt-BR',true,'pt_br',current_date);
			INSERT INTO loop_markets(country,locale) VALUES('BR','pt-BR');
			CREATE UNIQUE INDEX search_keyword_locale ON search_watches(keyword_key,country,locale) WHERE alias_of IS NULL`)
		check(t, err)
		s, err := New(db, testApple{})
		check(t, err)
		run := loopMeasurement(t, s, "seed", "", "cores", time.Now(), 200)
		_, err = db.Exec(ctx, `INSERT INTO loop_ready_sources(country,locale,generation,track_id,source_id,word_refs,word_keys,ready_at)
			SELECT 'BR','pt-BR',1,91,attempt_id,ARRAY[attempt_id,NULL,NULL],ARRAY['cores','selo'],now()-interval '4 hours'
			FROM search_runs WHERE id=$1`, run)
		check(t, err)
	})
	s, err := New(p, testApple{})
	check(t, err)
	verify := func(hours int64, count int64) {
		t.Helper()
		v, err := LoopProgress(ctx, p, "BR", "")
		check(t, err)
		if count < 0 {
			if v.NextRoundWords != nil || v.OldestWordAgeSeconds != nil || v.OldestWord != nil {
				t.Fatal("legacy update reused previous keys")
			}
			return
		}
		if v.NextRoundWords == nil || *v.NextRoundWords != count {
			t.Fatal(v.LoopMetrics)
		}
		if count == 0 {
			if v.OldestWordAgeSeconds != nil || v.OldestWord != nil {
				t.Fatal("empty set has a waiting age")
			}
		} else if age := v.OldestWordAgeSeconds; age == nil || *age < hours*3600 || *age >= hours*3600+60 {
			t.Fatal(v.LoopMetrics)
		}
	}
	update := func(hours int, words ...string) {
		t.Helper()
		_, err := p.Exec(ctx, `UPDATE loop_ready_sources SET word_keys=$1,word_refs=ARRAY[source_id,NULL,NULL],
			ready_at=now()-make_interval(hours=>$2)`, words, hours)
		check(t, err)
	}
	verify(4, 2)
	update(3, "cores", "selo")
	verify(4, 2)
	update(2, "novo", "cores")
	verify(4, 2)
	loopMeasurement(t, s, "cores", "", "", time.Now(), 200)
	verify(2, 1) // the replacement word did not inherit selo's clock
	update(1, "cores", "selo")
	verify(1, 1) // reintroduced after removal
	_, err = p.Exec(ctx, "UPDATE loop_ready_sources SET description_id=source_id")
	check(t, err)
	verify(0, -1)
	_, err = p.Exec(ctx, "UPDATE loop_ready_sources SET description_id=NULL,word_keys='{}'")
	check(t, err)
	verify(0, 0)
	update(-1, "novo")
	verify(0, 1) // a future timestamp cannot report negative seconds
}

func TestLoopMetricsFirst10Age(t *testing.T) {
	ctx, p := t.Context(), database(t)
	_, err := p.Exec(ctx, `INSERT INTO loop_detail_tasks(country,locale,track_id,priority,eligible,phase,since) VALUES
		('BR','pt-BR',1,true,true,'done',now()-interval '8 hours'),
		('BR','pt-BR',2,false,true,'lookup',now()-interval '6 hours'),
		('BR','pt-BR',3,true,true,'subtitle_wait',now()-interval '3 hours'),
		('BR','pt-BR',4,true,true,'inspect',now()-interval '1 hour'),
		('BR','en-GB',5,true,true,'lookup',now()-interval '4 hours')`)
	check(t, err)
	api, err := LoopProgress(ctx, p, "BR", "")
	check(t, err)
	if age := api.OldestFirst10AgeSeconds; api.PendingFirst10 != 2 || age == nil || *age < 10800 || *age >= 10860 {
		t.Fatal(api)
	}
	_, err = p.Exec(ctx, "UPDATE loop_detail_tasks SET phase='done' WHERE priority")
	check(t, err)
	v, err := ReadLoop(ctx, p, "BR", "", 0, 0)
	check(t, err)
	if v.OldestFirst10AgeSeconds != nil || v.OldestPending == nil || v.PendingBackground != 1 {
		t.Fatal(v)
	}
}
