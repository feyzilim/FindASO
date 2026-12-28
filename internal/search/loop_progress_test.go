package search

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type loopReadTrace struct {
	counts, documents atomic.Int32
}

func (tr *loopReadTrace) TraceQueryStart(ctx context.Context, _ *pgx.Conn, q pgx.TraceQueryStartData) context.Context {
	if q.SQL == pendingWordsSQL {
		tr.counts.Add(1)
	}
	if strings.Contains(q.SQL, "track_id,generation,tokens FROM loop_documents") {
		tr.documents.Add(1)
	}
	return ctx
}

func (*loopReadTrace) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func traceLoopReads(t *testing.T, p *pgxpool.Pool) (*pgxpool.Pool, *loopReadTrace) {
	t.Helper()
	cfg := p.Config()
	trace := new(loopReadTrace)
	cfg.ConnConfig.Tracer = trace
	read, err := pgxpool.NewWithConfig(t.Context(), cfg)
	check(t, err)
	t.Cleanup(read.Close)
	return read, trace
}

func TestLoopProgressInvalidation(t *testing.T) {
	ctx, s := t.Context(), lookupSearchService(t)
	p, trace := traceLoopReads(t, s.pool)
	loopSynced(t, p)
	queueMarket(t, s, "BR", "pt-BR", 0)
	now := time.Now()
	run := loopMeasurement(t, s, "seed", "", "", now, 200)
	exec := func(query string, args ...any) {
		t.Helper()
		_, err := p.Exec(ctx, query, args...)
		check(t, err)
	}
	exec(`INSERT INTO loop_ready_sources(country,locale,generation,track_id,source_id,word_refs,word_keys,ready_at)
            SELECT 'BR','pt-BR',2,n,attempt_id,ARRAY[attempt_id,NULL,NULL],
                   CASE n WHEN 1 THEN ARRAY['ar','terra'] ELSE ARRAY['terra','fogo'] END,
                   '2020-01-01'::timestamptz + n * interval '1 day'
            FROM search_runs CROSS JOIN generate_series(1,2) n WHERE id=$1`, run)
	verify := func(n int64, day int) {
		t.Helper()
		for range 2 {
			st, err := LoopProgress(ctx, p, "BR", "pt-BR")
			check(t, err)
			if n < 0 {
				if st.NextRoundWords != nil || st.OldestWord != nil {
					t.Fatal("incomplete input reported a count or date", st)
				}
				continue
			}
			if st.NextRoundWords == nil || *st.NextRoundWords != n || (day == 0) != (st.OldestWord == nil) {
				t.Fatal(st)
			}
			*st.NextRoundWords = 99 // No mutable result may escape from the cache.
			if day != 0 {
				if st.OldestWord.UTC().Day() != day {
					t.Fatal(st.OldestWord)
				}
				*st.OldestWord = time.Time{}
			}
		}
	}
	verify(3, 2)
	loopMeasurement(t, s, "ar", "en-GB", "", now, 200)
	loopMeasurement(t, s, "ar", "", "", now, 503)
	verify(3, 2)
	if trace.counts.Load() != 1 {
		t.Fatal("unrelated or invalid measurements triggered a recount")
	}
	// The response predates the latest receipt, but still excludes its word.
	loopMeasurement(t, s, "ar", "", "", now.Add(-time.Hour), 200)
	verify(2, 2)
	exec(`INSERT INTO loop_candidates(round_id,keyword_key,term,depth,origin,state,owner)
            VALUES (1,'terra','terra',1,'{}','ready','loop'),(1,'fogo','fogo',0,'{}','failed','archive')`)
	verify(1, 3)
	exec("UPDATE loop_candidates SET state='failed' WHERE depth=1")
	verify(1, 3)
	if trace.counts.Load() != 3 {
		t.Fatal("state-only changes triggered a recount")
	}
	exec(`INSERT INTO loop_candidates(round_id,keyword_key,term,depth,origin,state,owner)
            VALUES (1,'fogo','fogo',1,'{}','ready','loop')
            ON CONFLICT(round_id,keyword_key) DO UPDATE SET depth=excluded.depth`)
	verify(0, 0)
	exec("UPDATE loop_candidates SET depth=2 WHERE keyword_key='fogo'")
	verify(1, 3)
	// A legacy writer replaced only one of the two sources.
	exec("UPDATE loop_ready_sources SET word_refs=NULL WHERE track_id=1")
	verify(-1, 0)
	exec("UPDATE loop_ready_sources SET word_refs=ARRAY[source_id,NULL,NULL],word_keys='{}' WHERE track_id=1")
	verify(1, 3)
	exec("UPDATE loop_ready_sources SET word_keys='{}' WHERE track_id=2")
	verify(0, 0)
	exec("UPDATE loop_ready_sources SET word_keys=ARRAY['agua'] WHERE track_id=2")
	verify(1, 3)
	exec("UPDATE loop_markets SET intake=3 WHERE country='BR' AND locale='pt-BR'")
	verify(0, 0)
}

func TestLoopProgressSnapshot(t *testing.T) {
	ctx, s := t.Context(), lookupSearchService(t)
	p, trace := traceLoopReads(t, s.pool)
	run := loopMeasurement(t, s, "seed", "", "", time.Now(), 200)
	old, err := p.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	check(t, err)
	defer old.Rollback(context.Background())
	st := Progress{LoopStatus: LoopStatus{Country: "BR", Locale: "pt-BR"}}
	check(t, st.summary(ctx, old))
	_, err = p.Exec(ctx, `INSERT INTO loop_ready_sources(country,locale,generation,track_id,source_id,word_refs,word_keys)
        SELECT 'BR','pt-BR',1,1,attempt_id,ARRAY[attempt_id,NULL,NULL],ARRAY['novo'] FROM search_runs WHERE id=$1`, run)
	check(t, err)
	latest := func() {
		t.Helper()
		v, err := LoopProgress(ctx, p, "BR", "")
		check(t, err)
		if v.NextRoundWords == nil || *v.NextRoundWords != 1 {
			t.Fatal(v)
		}
	}
	latest()
	check(t, st.readMetrics(ctx, p, old))
	if st.NextRoundWords == nil || *st.NextRoundWords != 0 {
		t.Fatal(st)
	}
	latest()
	if trace.counts.Load() != 2 {
		t.Fatal("stale reader displaced newer cache entry")
	}
}

func TestLoopProgressUpgradeAndIsolation(t *testing.T) {
	// Two installations with the same generation and counters, but distinct inputs.
	ctx := t.Context()
	var p *pgxpool.Pool
	for _, keys := range [][]string{{"ar"}, {"sol", "lua"}} {
		p = databaseSeeded(t, func(owner *pgxpool.Pool) {
			seedDiscoverySchema(t, owner, "033_search_receipts.sql")
			_, err := owner.Exec(ctx, `INSERT INTO apple_storefront_locales VALUES ('BR','BRA','Brazil','pt-BR',true,'pt_br',current_date);
                INSERT INTO loop_markets(country,locale) VALUES('BR','pt-BR');
                CREATE UNIQUE INDEX search_keyword_locale ON search_watches(keyword_key,country,locale) WHERE alias_of IS NULL`)
			check(t, err)
			s, err := New(owner, testApple{})
			check(t, err)
			run := loopMeasurement(t, s, "seed", "", "titulo", time.Now(), 200)
			_, err = owner.Exec(ctx, `INSERT INTO loop_ready_sources(country,locale,generation,track_id,source_id,word_refs,word_keys)
                SELECT 'BR','pt-BR',1,91,attempt_id,ARRAY[attempt_id,NULL,NULL],$2 FROM search_runs WHERE id=$1`, run, keys)
			check(t, err)
		})
		assertDB(t, p, "SELECT count(*)=3 AND sum(revision)=0 FROM loop_word_revisions")
		v, err := LoopProgress(ctx, p, "BR", "")
		check(t, err)
		if v.NextRoundWords == nil || *v.NextRoundWords != int64(len(keys)) {
			t.Fatal("incorrect result for upgraded database", v)
		}
	}
	// A pre-031 binary can update the pinned source without changing the keys.
	_, err := p.Exec(ctx, "UPDATE loop_ready_sources SET description_id=source_id")
	check(t, err)
	v, err := LoopProgress(ctx, p, "BR", "")
	check(t, err)
	if v.NextRoundWords != nil || v.OldestWord != nil {
		t.Fatal("legacy write reused stale words", v)
	}
}

func TestLoopUnchangedDocuments(t *testing.T) {
	ctx, s := t.Context(), lookupSearchService(t)
	p, trace := traceLoopReads(t, s.pool)
	loopSynced(t, p)
	loopMeasurement(t, s, "cores", "", "cores", time.Now(), 200)
	loopMeasurement(t, s, "cores", "", "", time.Now().Add(time.Second), 200)
	_, err := AdvanceLoop(ctx, p, "BR", "", 10, 10)
	check(t, err)
	loopMeasurement(t, s, "outra", "", "", time.Now(), 200)
	_, err = AdvanceLoop(ctx, p, "BR", "", 10, 10)
	check(t, err)
	if trace.documents.Load() != 1 {
		t.Fatal("unchanged round fetched tokens")
	}
	loopMeasurement(t, s, "cores", "", "cores", time.Now().Add(time.Minute), 200)
	got, err := AdvanceLoop(ctx, p, "BR", "", 10, 10)
	check(t, err)
	if trace.documents.Load() != 2 || got.Counts["ready"] != 1 {
		t.Fatal("released block failed to rescan unchanged texts", got)
	}
}
