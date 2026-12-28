package search

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"findaso/internal/apple"
)

var releaseFirstSeenSQL func(string) (string, error)

type releaseReport struct {
	Version, Fixture, Postgres string
	Metrics                    map[string]float64
	Plans                      map[string]json.RawMessage
}

// Fixed populations, with dates relative to transaction start for rolling windows.
// Seed a real archived response offline, then repeat its results in two time bands.
const releaseSeed = `INSERT INTO tracked_apps(track_id) VALUES(1),(12);
INSERT INTO search_watches(term,country,language,result_limit,interval_seconds,active,keyword_key,locale)
    SELECT 'm'||i,'BR','pt_br',200,0,false,'m'||i,'pt-BR' FROM generate_series(1,1000) i;
INSERT INTO search_runs(watch_id,scheduled_at,state)
    SELECT w.id,now()-CASE WHEN n=1 THEN interval '1 hour' WHEN w.id%2=0 THEN interval '2 days' ELSE interval '8 hours' END,'failed'
    FROM search_watches w CROSS JOIN generate_series(1,2) n WHERE w.id>1 ORDER BY w.id,n;
INSERT INTO http_attempts(run_id,url,started_at)
    SELECT id,'https://example.invalid/search',scheduled_at FROM search_runs WHERE id>1 ORDER BY id;
INSERT INTO http_responses(attempt_id,received_at,status,content_type,body_gzip,body_sha256,error_message)
    SELECT a.id,a.started_at,200,'application/json',s.body_gzip,s.body_sha256,''
    FROM http_attempts a CROSS JOIN http_responses s WHERE a.id>1 AND s.attempt_id=1 ORDER BY a.id;
INSERT INTO search_results(run_id,position,track_id,name,bundle_id,artist)
    SELECT a.run_id,s.position,s.track_id,s.name,s.bundle_id,s.artist
    FROM http_attempts a CROSS JOIN search_results s WHERE a.run_id>1 AND s.run_id=1 ORDER BY a.run_id,s.position;
UPDATE search_runs r SET state='done',attempt_id=a.id,result_count=20 FROM http_attempts a WHERE a.run_id=r.id AND r.id>1;
INSERT INTO loop_rounds(country,locale,generation,phase) VALUES('BR','pt-BR',1,'generate');
UPDATE loop_markets SET intake=2 WHERE country='BR' AND locale='pt-BR';
INSERT INTO loop_documents(country,locale,generation,track_id,attempt_id,tokens)
    SELECT 'BR','pt-BR',1,k,1,'[[["calma"]],[],[]]'::jsonb FROM generate_series(1,10000) k;
INSERT INTO loop_ready_sources(country,locale,generation,track_id,source_id,word_keys,word_refs)
    SELECT 'BR','pt-BR',2,k,1,ARRAY(SELECT 'w'||((k-1)%300)||'x'||j FROM generate_series(1,100) j),
           ARRAY[1::bigint,NULL,NULL] FROM generate_series(1,3000) k`

const releaseInsert = `INSERT INTO loop_candidates(round_id,keyword_key,term,depth,origin,state,owner)
    SELECT 1,'word'||i,'word'||i,1,'{"source":"title"}',
    CASE WHEN i>49500 THEN 'ready' ELSE 'reused' END,
    CASE WHEN i>49500 THEN 'loop' ELSE 'archive' END FROM generate_series(1,50000) i`

func TestReleaseBenchmark(t *testing.T) {
	version := os.Getenv("FINDASO_BENCHMARK")
	if version == "" {
		t.Skip("run sh deploy/benchmark.sh RELEASE")
	}
	r := releaseReport{Version: version, Fixture: "br-v1", Metrics: map[string]float64{}, Plans: map[string]json.RawMessage{}}
	ctx := t.Context()
	var owner *pgxpool.Pool
	p := databaseSeeded(t, func(db *pgxpool.Pool) { owner = db })
	s, err := New(p, detailClient{})
	check(t, err)
	var size int64
	var lsn string
	check(t, owner.QueryRow(ctx, `SELECT current_setting('server_version'),pg_database_size(current_database()),pg_current_wal_insert_lsn()::text`).Scan(&r.Postgres, &size, &lsn))
	trackedSearch(t, s, apple.Query{Country: "BR", Term: "seed"}, 1, detailBody(detailIDs(20), "1"))
	_, err = owner.Exec(ctx, releaseSeed)
	check(t, err)
	r.explain(t, owner, "insert", 1, releaseInsert)
	var growth, wal int64
	check(t, owner.QueryRow(ctx, `SELECT pg_database_size(current_database())-$1::bigint,
		pg_wal_lsn_diff(pg_current_wal_insert_lsn(),$2::text::pg_lsn)::bigint`, size, lsn).Scan(&growth, &wal))
	r.Metrics["fixture.database_growth_bytes"] = float64(growth)
	r.Metrics["fixture.cluster_wal_bytes"] = float64(wal)
	_, err = owner.Exec(ctx, "ANALYZE")
	check(t, err)
	r.explain(t, p, "page", 6, loopPageSQL, 1, 45000, 20)
	r.explain(t, p, "dispatch", 6, nextLoopCandidate, "BR", "pt-BR")
	r.explain(t, p, "words", 6, pendingWordsSQL, "BR", "pt-BR", 2)
	if releaseFirstSeenSQL != nil {
		stmt, err := releaseFirstSeenSQL("")
		check(t, err)
		var total int64
		var stats, items json.RawMessage
		check(t, p.QueryRow(ctx, stmt, 20, 0).Scan(&total, &stats, &items))
		if total != 2002 {
			t.Fatalf("first-seen matches = %d", total)
		}
		r.explain(t, p, "first_seen", 6, stmt, 20, 0)
	}
	var progress, locked []time.Duration
	for range 6 {
		start := time.Now()
		st, err := LoopProgress(ctx, p, "BR", "pt-BR")
		progress = append(progress, time.Since(start))
		check(t, err)
		if st.NextRoundWords == nil || *st.NextRoundWords != 30000 {
			t.Fatalf("invalid intake: %+v", st)
		}
		round := loopRound{country: "BR", locale: "pt-BR", generation: 1}
		check(t, pgx.BeginFunc(ctx, p, func(tx pgx.Tx) error {
			if err := tx.QueryRow(ctx, "SELECT id FROM loop_rounds WHERE id=1 FOR UPDATE").Scan(&round.id); err != nil {
				return err
			}
			start = time.Now()
			g, err := round.load(ctx, tx)
			if err != nil {
				return err
			}
			if g == nil || len(g.vocab) == 0 || len(g.vocab[0].apps) != 10000 {
				return errors.New("missing document support")
			}
			return nil
		}))
		locked = append(locked, time.Since(start))
	}
	slices.Sort(progress[1:])
	slices.Sort(locked[1:])
	r.Metrics["progress.cached_ms"] = float64(progress[3]) / 1e6
	r.Metrics["documents.lock_to_commit_ms"] = float64(locked[3]) / 1e6
	r.save(t)
}

// EXPLAIN's root already includes descendants. Save the actual plan and
// counters from the median execution, never sum the nodes or mix samples.
func (r *releaseReport) explain(t *testing.T, p *pgxpool.Pool, name string, n int, sql string, args ...any) {
	t.Helper()
	type sample struct {
		MS   float64 `json:"Execution Time"`
		Plan map[string]any
		raw  json.RawMessage
	}
	var samples []sample
	for i := range n {
		var raw json.RawMessage
		check(t, p.QueryRow(t.Context(), "EXPLAIN (ANALYZE,BUFFERS,WAL,TIMING OFF,FORMAT JSON) "+sql, args...).Scan(&raw))
		if n > 1 && i == 0 {
			continue
		}
		var rows []sample
		check(t, json.Unmarshal(raw, &rows))
		rows[0].raw = raw
		samples = append(samples, rows[0])
	}
	slices.SortFunc(samples, func(a, b sample) int { return cmp.Compare(a.MS, b.MS) })
	m := samples[len(samples)/2]
	r.Plans[name] = m.raw
	r.Metrics[name+".execution_ms"] = m.MS
	for _, field := range []string{"Shared Hit Blocks", "Shared Read Blocks", "Temp Read Blocks", "Temp Written Blocks", "WAL Bytes"} {
		v, ok := m.Plan[field].(float64)
		if !ok {
			t.Fatalf("%s missing %s", name, field)
		}
		r.Metrics[name+"."+strings.ToLower(strings.ReplaceAll(field, " ", "_"))] = v
	}
}

func (r *releaseReport) save(t *testing.T) {
	t.Helper()
	var prev releaseReport
	data, err := os.ReadFile("/benchmark/previous.json")
	if !errors.Is(err, os.ErrNotExist) {
		check(t, err)
		check(t, json.Unmarshal(data, &prev))
		if prev.Fixture != r.Fixture {
			t.Fatal("fixture changed: use a new report directory")
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# FindASO %s · PostgreSQL %s · %s\n\n", r.Version, r.Postgres, r.Fixture)
	if prev.Version != "" {
		fmt.Fprintf(&b, "Önceki ölçüm %s · PostgreSQL %s\n\n", prev.Version, prev.Postgres)
	}
	b.WriteString(`BR / pt-BR · 1.001 anahtar kelime, 2.001 arama, 40.020 sonuç, 2 takipli uygulama,
50.000 aday, 10.000 belge ve 300.000 kelime kaydında 30.000 ayrı kelime.

İlk ısınma sonrası beş çalıştırmanın medyanı alınır. Aday ekleme bir kez çalışır.
Plan sayaçları kök düğümden gelir. Shared read, PostgreSQL tamponuna okunan blokları sayar.
Kilit aralığı, tur satırı için FOR UPDATE yanıtından belge yükleme ve COMMIT yanıtına kadarki
istemci süresidir. Kilit beklemeyi dışarıda bırakır. Veritabanı büyümesi ve küme WAL farkı
veri yükleme boyunca ölçülür. Eşzamanlı testler küme WAL farkını etkileyebilir.
insert.wal_bytes yalnızca aday ekleme planının ürettiği WAL miktarıdır.

| Ölçüm | Önceki | Güncel | Fark |
|---|---:|---:|---:|
`)
	for _, key := range slices.Sorted(maps.Keys(r.Metrics)) {
		cur := r.Metrics[key]
		if old, ok := prev.Metrics[key]; ok {
			fmt.Fprintf(&b, "| %s | %.3f | %.3f | %+.3f |\n", key, old, cur, cur-old)
		} else {
			fmt.Fprintf(&b, "| %s | — | %.3f | — |\n", key, cur)
		}
	}
	data, err = json.MarshalIndent(r, "", "  ")
	check(t, err)
	check(t, os.WriteFile("/benchmark/report.json", data, 0600))
	check(t, os.WriteFile("/benchmark/summary.md", []byte(b.String()), 0600))
}
