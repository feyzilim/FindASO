package search

import (
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Opt-in because this creates a million rows on the temporary PostgreSQL
// volume. Use the real candidate table and indexes, never the app database.
func TestLoopSQLProfile(t *testing.T) {
	if os.Getenv("FINDASO_LOOP_SQL_PROFILE") != "1" {
		t.Skip("set FINDASO_LOOP_SQL_PROFILE=1 for the SQL profile")
	}
	var owner *pgxpool.Pool
	p := databaseSeeded(t, func(db *pgxpool.Pool) { owner = db })
	ctx := t.Context()
	_, err := owner.Exec(ctx, `INSERT INTO loop_rounds(country,locale,generation) VALUES('BR','pt-BR',1);
        INSERT INTO loop_candidates(round_id,keyword_key,term,depth,origin,state,owner)
         SELECT 1,'word'||i,'word'||i,1,'{"source":"title"}','reused','archive' FROM generate_series(1,1000000) i;
        ANALYZE loop_candidates`)
	check(t, err)
	var size int64
	check(t, p.QueryRow(ctx, "SELECT pg_total_relation_size('loop_candidates')").Scan(&size))
	t.Logf("candidate storage including indexes: %.1f MiB", float64(size)/(1<<20))
	for _, q := range []string{loopPageSQL, strings.Replace(loopPageSQL, "AND id>$2 ORDER BY id LIMIT $3", "ORDER BY id LIMIT $3 OFFSET $2", 1)} {
		rows, err := p.Query(ctx, "EXPLAIN (ANALYZE,BUFFERS,TIMING OFF) "+q, 1, 900000, 20)
		check(t, err)
		var plan string
		for rows.Next() {
			var line string
			check(t, rows.Scan(&line))
			plan += line + "\n"
		}
		check(t, rows.Err())
		t.Log(plan)
		if q == loopPageSQL && (!strings.Contains(plan, "Index Scan") || !strings.Contains(plan, "Index Cond:") ||
			strings.Count(plan, "actual rows=20 loops=1") < 2 || strings.Contains(plan, "Rows Removed") || strings.Contains(plan, "Seq Scan") || strings.Contains(plan, "Sort ")) {
			t.Fatal("unbounded page scan")
		}
	}
	// Place another market between the existing records, as concurrent
	// markets do. The sparse query must use both parts of the index.
	_, err = owner.Exec(ctx, `INSERT INTO loop_rounds(country,locale,generation) VALUES('US','en-US',1);
        INSERT INTO loop_candidates(round_id,keyword_key,term,depth,origin,state,owner)
        SELECT CASE WHEN i%1000=0 THEN 2 ELSE 1 END,'extra'||i,'extra'||i,1,'{}','reused','archive'
        FROM generate_series(1,100000) i;
        ANALYZE loop_candidates`)
	check(t, err)
	rows, err := p.Query(ctx, "EXPLAIN (ANALYZE,BUFFERS,TIMING OFF) "+loopPageSQL, 2, 1050000, 20)
	check(t, err)
	var plan string
	for rows.Next() {
		var line string
		check(t, rows.Scan(&line))
		plan += line + "\n"
	}
	check(t, rows.Err())
	t.Log(plan)
	if !strings.Contains(plan, "loop_candidates_page") || strings.Contains(plan, "Rows Removed") {
		t.Fatal("sparse round not bounded")
	}
}
