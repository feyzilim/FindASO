package search

import (
	"os"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Only run on the isolated PostgreSQL volume. Keep the number of distinct
// words fixed while increasing duplicate support across applications.
func TestLoopProgressProfile(t *testing.T) {
	if os.Getenv("FINDASO_LOOP_PROGRESS_PROFILE") != "1" {
		t.Skip("set FINDASO_LOOP_PROGRESS_PROFILE=1 for the intake and document profile")
	}
	ctx := t.Context()
	var db *pgxpool.Pool
	p := databaseSeeded(t, func(owner *pgxpool.Pool) { db = owner })
	s, err := New(p, detailClient{})
	check(t, err)
	loopSynced(t, p)
	run := loopMeasurement(t, s, "seed", "", "calma", time.Now(), 200)
	for _, n := range []int{300, 3000} {
		_, err := db.Exec(ctx, `INSERT INTO loop_ready_sources(country,locale,generation,track_id,source_id,word_keys,word_refs)
            SELECT 'BR','pt-BR',1,k,r.attempt_id,ARRAY(SELECT 'w'||((k-1)%300)||'x'||j FROM generate_series(1,100) j),
                   ARRAY[r.attempt_id,NULL,NULL]
            FROM generate_series(1,$1::int) k CROSS JOIN search_runs r WHERE r.id=$2 ON CONFLICT DO NOTHING`, n, run)
		check(t, err)
		_, err = db.Exec(ctx, "ANALYZE loop_ready_sources")
		check(t, err)
		var samples []time.Duration
		for range 6 {
			start := time.Now()
			st, err := LoopProgress(ctx, p, "BR", "pt-BR")
			samples = append(samples, time.Since(start))
			check(t, err)
			if st.NextRoundWords == nil || *st.NextRoundWords != 30000 || st.OldestWord == nil {
				t.Fatal(st)
			}
		}
		slices.Sort(samples[1:])
		t.Logf("terms=%d distinct=30000 first=%v repeat_median=%v", n*100, samples[0], samples[3])
	}

	_, err = db.Exec(ctx, `INSERT INTO loop_rounds(country,locale,generation,phase,completed_at)
            VALUES('BR','pt-BR',1,'complete',now()),('BR','pt-BR',2,'generate',NULL);
        INSERT INTO loop_documents(country,locale,generation,track_id,attempt_id,tokens)
            SELECT 'BR','pt-BR',1,k,r.attempt_id,'[[["calma"]],[],[]]'::jsonb
            FROM generate_series(1,100000) k CROSS JOIN search_runs r;
        ANALYZE loop_documents`)
	check(t, err)
	for _, rescan := range []bool{false, true} {
		r := loopRound{country: "BR", locale: "pt-BR", generation: 2, rescan: rescan}
		check(t, pgx.BeginFunc(ctx, p, func(tx pgx.Tx) error {
			if err := tx.QueryRow(ctx, "SELECT id FROM loop_rounds WHERE generation=2 FOR UPDATE").Scan(&r.id); err != nil {
				return err
			}
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			start := time.Now()
			g, err := r.load(ctx, tx)
			elapsed := time.Since(start)
			runtime.ReadMemStats(&after)
			t.Logf("documents=100000 rescan=%t load=%v allocated_bytes=%d", rescan, elapsed, after.TotalAlloc-before.TotalAlloc)
			if err != nil {
				return err
			}
			if (g != nil) != rescan {
				t.Fatalf("rescan=%t generator missing=%t", rescan, g == nil)
			}
			if rescan {
				b := loopStep(t, g, "", 1, 5000)
				if len(b.Candidates) != 1 || b.Candidates[0].Term != "calma" || len(g.vocab[0].apps) != 100000 {
					t.Fatal("missing rescan candidate or application support")
				}
			}
			return nil
		}))
	}
}
