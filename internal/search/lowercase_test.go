package search

import (
	"bytes"
	"encoding/json"
	"findaso/migrations"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"findaso/internal/apple"
)

func TestLowercaseOversizedWatchRollsBack(t *testing.T) {
	ctx := t.Context()
	databaseSeeded(t, func(db *pgxpool.Pool) {
		seedDiscoverySchema(t, db, "014_discovery_batches.sql")
		_, err := db.Exec(ctx, `
        INSERT INTO apple_storefront_locales VALUES ('US','USA','United States','en-US',true,'en_us',current_date);
        INSERT INTO search_watches(term,country,language,result_limit,interval_seconds,active,next_at,keyword_key,locale)
          VALUES(repeat('İ',512),'US','en_us',200,86400,true,now(),repeat('i̇',512),'en-US')`)
		check(t, err)
		err = migrations.Apply(ctx, db, "test-only")
		if err == nil || !strings.Contains(err.Error(), "watch 1: lowercase term exceeds") {
			t.Fatal(err)
		}
		assertDB(t, db, `SELECT active AND term=repeat('İ',512) AND to_regclass('search_keyword_locale') IS NOT NULL
       AND NOT EXISTS (SELECT FROM openaso_migrations WHERE filename LIKE '015%') FROM search_watches`)
		_, err = db.Exec(ctx, `UPDATE search_watches SET term='Notes',keyword_key='notes'`)
		check(t, err)
	})
}

// A lowercased spelling can hit both an old raw-text constraint and an
// existing canonical watch. Keep every ID, even across a previous merge.
func TestLowercaseUpgrade(t *testing.T) {
	ctx := t.Context()
	p := databaseSeeded(t, func(db *pgxpool.Pool) {
		seedDiscoverySchema(t, db, "014_discovery_batches.sql")
		_, err := db.Exec(ctx, `
       INSERT INTO apple_storefront_locales VALUES ('TR','TUR','Türkiye','tr',true,'tr_tr',current_date);
       INSERT INTO search_watches(term,country,language,result_limit,interval_seconds,active,next_at,
         keyword_key,locale,requested_locale,scheduled_limit,alias_of,auto_lookup)
       VALUES ('iş','TR','tr_tr',200,0,false,NULL,'iş','tr','tr',200,NULL,false),
              ('İŞ','TR','tr_tr',200,86400,true,now()+interval '1 day','i̇ş','tr','tr',200,NULL,true),
              ('iş','TR','tr_tr',50,0,false,NULL,'iş','tr','tr',50,1,false);
       INSERT INTO search_runs(watch_id,state,scheduled_at) VALUES(1,'failed',now()),(3,'failed',now());
       INSERT INTO search_watches(term,country,language,result_limit,interval_seconds,active,keyword_key,locale,requested_locale,scheduled_limit)
          SELECT 'KELİME '||i,'TR','tr_tr',200,0,false,'keli̇me '||i,'tr','tr',200 FROM generate_series(1,2001) i;
       INSERT INTO tracked_apps(track_id) VALUES (91);
       INSERT INTO lookup_runs(country,locale,requested_locale,language,ids,state)
         VALUES ('TR','tr','tr','tr_tr',ARRAY[91]::bigint[],'failed');
       INSERT INTO app_discovery_plans(track_id,country,locale,requested_locale,mode,batch_size,next_at,lookup_run_id,
               candidate_count,batch_cursor,processed_count,current_search_count,candidate_batches)
         VALUES(91,'TR','tr','tr','once',10,now(),1,3,1,1,1,
           '[[{"term":"BAŞLIK","reason":"title","ads_run_id":9007199254740993}],
             [{"term":"IŞIK","reason":"title"},{"term":"ışık","reason":"title"}]]');
    `)
		check(t, err)
	})
	assertDB(t, p, `SELECT count(*)=3 AND count(*) FILTER(WHERE alias_of=2)=2
      AND count(*) FILTER(WHERE id=2 AND active AND interval_seconds=86400 AND auto_lookup)=1
      FROM search_watches WHERE term='iş' AND keyword_key='iş'`)
	assertDB(t, p, `SELECT count(*)=2001 FROM search_watches WHERE term LIKE 'kelime %' AND keyword_key=term`)
	assertDB(t, p, `SELECT count(*)=2 FROM search_runs WHERE watch_id IN (1,3)`)
	assertDB(t, p, `SELECT batch_cursor=1 AND processed_count=1 AND candidate_batches#>>'{0,0,term}'='başlık'
      AND candidate_batches#>>'{1,0,term}'='ışık' AND candidate_batches#>>'{0,0,ads_run_id}'='9007199254740993'
      FROM discoveries d CROSS JOIN LATERAL jsonb_populate_record(NULL::app_discovery_plans,d.legacy) p WHERE d.state='history'`)
	var previous bytes.Buffer
	check(t, List(ctx, p, &previous))
	var summary []struct {
		ID  int64 `json:"watch_id"`
		Run int64 `json:"last_run_id"`
	}
	check(t, json.Unmarshal(previous.Bytes(), &summary))
	if len(summary) < 3 || summary[1].ID != 2 || summary[1].Run != 2 {
		t.Fatal("latest merged measurement missing")
	}
	for id, size := range map[int64]int{1: 1, 2: 2, 3: 1} {
		var data struct{ Runs []any }
		previous.Reset()
		check(t, History(ctx, p, &previous, id, 10))
		check(t, json.Unmarshal(previous.Bytes(), &data))
		if len(data.Runs) != size {
			t.Fatal(id, data)
		}
	}
	s, err := New(p, testApple{})
	check(t, err)
	// A legacy writer can restore the preserved batch including large IDs.
	_, err = p.Exec(ctx, `UPDATE app_discovery_plans a SET mode=p.mode,next_at=p.next_at,lookup_run_id=p.lookup_run_id,candidate_batches=p.candidate_batches,candidate_count=p.candidate_count,
 batch_cursor=p.batch_cursor,processed_count=p.processed_count,current_search_count=p.current_search_count FROM discoveries d
 CROSS JOIN LATERAL jsonb_populate_record(NULL::app_discovery_plans,d.legacy) p WHERE p.track_id=a.track_id`)
	check(t, err)
	check(t, s.scheduleDiscovery(ctx))
	assertDB(t, p, `SELECT mode='off' AND last_search_count=2 AND (SELECT count(*)=1 FROM app_discovery_searches)
      FROM app_discovery_plans`)
	a, err := s.Start(ctx, apple.Query{Country: "TR", Locale: "tr", Term: "İŞ"}, Options{})
	check(t, err)
	b, err := s.Start(ctx, apple.Query{Country: "TR", Locale: "tr", Term: "iş"}, Options{})
	check(t, err)
	if a.WatchID != 2 || b.WatchID != 2 || a.RunID != b.RunID {
		t.Fatal(a, b)
	}
	var out bytes.Buffer
	check(t, List(ctx, p, &out))
	var watches []struct{ Term string }
	check(t, json.Unmarshal(out.Bytes(), &watches))
	for _, w := range watches {
		if w.Term != apple.LowerKeyword(w.Term, "tr") {
			t.Fatal(w)
		}
	}
}
