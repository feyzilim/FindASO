package search

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"findaso/internal/apple"
	"findaso/internal/archive"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func loopMeasurement(t *testing.T, s *Service, term, locale, title string, when time.Time, status int) int64 {
	t.Helper()
	ctx := t.Context()
	q, err := (apple.Query{Country: "BR", Locale: locale, Term: term}).Resolve()
	check(t, err)
	var run int64
	check(t, pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var watch int64
		err := tx.QueryRow(ctx, `INSERT INTO search_watches(term,country,language,result_limit,interval_seconds,active,keyword_key,locale)
        VALUES($1,'BR',$2,200,0,false,$3,$4)
        ON CONFLICT(keyword_key,country,locale) WHERE alias_of IS NULL DO UPDATE SET term=excluded.term RETURNING id`,
			q.Term, q.Language, apple.KeywordKey(q.Term), q.Locale).Scan(&watch)
		if err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `INSERT INTO search_runs(watch_id,scheduled_at) VALUES($1,clock_timestamp()) RETURNING id`, watch).Scan(&run)
		if err != nil {
			return err
		}
		attempt, err := archive.Begin(ctx, tx, run, "https://example.invalid/search")
		if err != nil {
			return err
		}
		body := `{"resultCount":0,"results":[]}`
		if title != "" {
			body = fmt.Sprintf(`{"resultCount":1,"results":[{"trackId":91,"kind":"software","version":"1","trackName":%q}]}`, title)
		}
		if err = archive.Save(ctx, tx, attempt, archive.Response{Status: status, ReceivedAt: when, Body: []byte(body)}); err != nil {
			return err
		}
		state := "processing"
		if status != 200 {
			state = "failed"
		}
		_, err = tx.Exec(ctx, "UPDATE search_runs SET state=$2,attempt_id=$3 WHERE id=$1", run, state, attempt)
		return err
	}))
	if status == 200 {
		check(t, s.Process(ctx, run))
	}
	return run
}

func loopSynced(t *testing.T, p *pgxpool.Pool) {
	t.Helper()
	v, err := SyncLoop(t.Context(), p, 100)
	check(t, err)
	if !v.Done {
		t.Fatal(v)
	}
}

func TestLoopStoredEvidence(t *testing.T) {
	s := lookupSearchService(t)
	ctx, p, now := t.Context(), s.pool, time.Now()
	if _, err := AdvanceLoop(ctx, p, "BR", "", 1, 1); err == nil {
		t.Fatal("round before backfill")
	}
	positive := loopMeasurement(t, s, "papel", "", "cores papel galeria", now.Add(-365*24*time.Hour), 200)
	zero := loopMeasurement(t, s, "cores", "", "", now.Add(-29*24*time.Hour), 200)
	loopMeasurement(t, s, "cores", "", "", now, 503)
	loopMeasurement(t, s, "galeria", "", "", now.Add(-31*24*time.Hour), 200)
	loopMeasurement(t, s, "cores", "en-GB", "other", now, 200)
	check(t, HideSearch(ctx, p, 1))
	check(t, s.Process(ctx, positive))
	loopSynced(t, p)
	got, err := AdvanceLoop(ctx, p, "BR", "pt-BR", 30, 2)
	check(t, err)
	if got.Enabled || got.Wait != "results" || got.Counts["ready"] != 1 || got.Counts["reused"] != 1 || got.Counts["zero"] != 1 {
		t.Fatal(got)
	}
	assertDB(t, p, `SELECT count(*)=1 AND bool_and(run_id=$1 AND retry_at>now()) FROM loop_candidates WHERE state='zero'`, zero)
	assertDB(t, p, `SELECT hidden_from_searches FROM search_watches WHERE id=1`)
	assertDB(t, p, `SELECT count(*)=1 AND bool_and(run_id=$1) FROM loop_candidates WHERE state='reused'`, positive)
	assertDB(t, p, `SELECT count(*)=5 FROM loop_search_inputs`)
	assertDB(t, p, `SELECT count(*)=0 FROM river_job`)
	other, err := ReadLoop(ctx, p, "BR", "en-GB", 0, 20)
	check(t, err)
	if !other.Incoming || other.Round != 0 {
		t.Fatal(other)
	}
	latest := loopMeasurement(t, s, "cores", "", "novidade", now, 200)
	loopMeasurement(t, s, "galeria", "", "", now, 200)
	got, err = AdvanceLoop(ctx, p, "BR", "", 20, 3)
	check(t, err)
	if !got.Incoming || got.Counts["ready"] != 4 {
		t.Fatal(got)
	}
	assertDB(t, p, `SELECT state='reused' AND run_id=$1 FROM loop_candidates WHERE term='cores'`, latest)
	assertDB(t, p, `SELECT released_at IS NOT NULL FROM loop_blocks WHERE run_id=$1`, zero)
	assertDB(t, p, `SELECT NOT EXISTS(SELECT FROM loop_candidates WHERE term LIKE '%novidade%' OR term LIKE '%other%')`)
	assertDB(t, p, `SELECT NOT EXISTS(SELECT FROM loop_candidates WHERE depth>1 AND term LIKE '%galeria%')`)
}

func TestLoopRollbackResumeAndWindow(t *testing.T) {
	s := lookupSearchService(t)
	ctx, p := t.Context(), s.pool
	loopSynced(t, p)
	var terms []string
	for i := 0; i < 530; i++ {
		terms = append(terms, fmt.Sprintf("item%04d", i))
	}
	ts, err := s.Catalog.Start(ctx, apple.LookupQuery{IDs: []int64{91}, Country: "BR"}, false)
	check(t, err)
	completeDiscoveryLookup(t, s, ts[0].RunID, fmt.Sprintf(`{"resultCount":1,"results":[{"trackId":91,"kind":"software","trackName":"item0000","description":%q}]}`, strings.Join(terms, " ")))
	start, err := AdvanceLoop(ctx, p, "BR", "", 3, 3)
	check(t, err)
	if start.Phase != "generate" {
		t.Fatal(start)
	}
	aborted := errors.New("stop before commit")
	err = pgx.BeginFunc(ctx, p, func(tx pgx.Tx) error {
		_, err := new(loopSession).step(ctx, tx, start.Round, 3)
		if err != nil {
			return err
		}
		var n int
		if err = tx.QueryRow(ctx, "SELECT count(*) FROM loop_candidates").Scan(&n); err != nil {
			return err
		}
		if n != 3 {
			t.Fatalf("count=%d", n)
		}
		return aborted
	})
	if !errors.Is(err, aborted) {
		t.Fatal(err)
	}
	assertDB(t, p, "SELECT count(*)=0 FROM loop_candidates")
	assertDB(t, p, "SELECT cursor='' AND revision=3 FROM loop_rounds")
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			if _, err := AdvanceLoop(ctx, p, "BR", "", 1, 3); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	first, err := ReadLoop(ctx, p, "BR", "", 0, 3)
	check(t, err)
	second, err := ReadLoop(ctx, p, "BR", "", first.After, 3)
	check(t, err)
	if first.Counts["ready"] != 6 || first.After == 0 || len(second.Items) != 3 || second.Items[0].Term != "item0003" {
		t.Fatal(first, second)
	}
	blocked, err := AdvanceLoop(ctx, p, "BR", "", 10, 100)
	check(t, err)
	if blocked.Wait != "window" || blocked.Counts["ready"] != 500 {
		t.Fatal(blocked)
	}
	assertDB(t, p, "SELECT count(*)=1 FROM river_job")
	assertDB(t, p, "SELECT NOT EXISTS(SELECT FROM search_watches)")
}

func TestUpgradeLoopAndInterleavedBackfill(t *testing.T) {
	for _, old := range []bool{false, true} {
		t.Run(fmt.Sprint(old), func(t *testing.T) {
			ctx := t.Context()
			var schemaOwner *pgxpool.Pool
			var pending Ticket
			var job int64
			stamp := time.Now().UTC().Truncate(time.Microsecond).Add(-7 * 24 * time.Hour)
			p := databaseSeeded(t, func(owner *pgxpool.Pool) {
				schemaOwner = owner
				seedDiscoverySchema(t, owner, "027_ads_session_retry.sql")
				_, err := owner.Exec(ctx, `INSERT INTO apple_storefront_locales VALUES ('BR','BRA','Brazil','pt-BR',true,'pt_br',current_date);
                   CREATE UNIQUE INDEX search_keyword_locale ON search_watches(keyword_key,country,locale) WHERE alias_of IS NULL`)
				check(t, err)
				if old {
					_, err = owner.Exec(ctx, `INSERT INTO openaso_migrations(filename,checksum) VALUES ('026_ads_chrome.sql','legacy');
                        ALTER TABLE ads_session ADD COLUMN chrome boolean NOT NULL DEFAULT false`)
					check(t, err)
				}
				svc, err := New(owner, testApple{})
				check(t, err)
				loopMeasurement(t, svc, "primeiro", "", "Cores", stamp, 200)
				loopMeasurement(t, svc, "segundo", "", "", stamp, 200)
				check(t, HideSearch(ctx, owner, 1))
				pending, err = legacyQueuedSearch(t, svc, apple.Query{Country: "BR", Term: "queued"})
				check(t, err)
				check(t, owner.QueryRow(ctx, "SELECT job_id FROM search_runs WHERE id=$1", pending.RunID).Scan(&job))
			})
			svc, err := New(p, testApple{})
			check(t, err)
			check(t, pgx.BeginFunc(ctx, p, func(tx pgx.Tx) error {
				_, _, err := syncLoopPage(ctx, tx, 1)
				return err
			}))
			loopMeasurement(t, svc, "terceiro", "", "Também", time.Now(), 200)
			loopSynced(t, p)
			assertDB(t, p, `SELECT count(*)=3 FROM loop_search_inputs`)
			assertDB(t, p, `SELECT count(*)=2 FROM catalog_loop_inputs`)
			assertDB(t, p, `SELECT w.hidden_from_searches AND i.observed_at=$1 AND h.received_at=$1 AND octet_length(h.body_gzip)>0
               FROM search_watches w JOIN search_runs r ON r.watch_id=w.id JOIN http_responses h ON r.attempt_id=h.attempt_id
               JOIN loop_search_inputs i ON i.run_id=r.id WHERE w.id=1`, stamp)
			assertDB(t, p, `SELECT EXISTS(SELECT FROM river_job j JOIN search_runs r ON j.id=r.job_id WHERE r.id=$1 AND j.id=$2 AND r.state='queued')`, pending.RunID, job)
			assertDB(t, p, `SELECT NOT EXISTS(SELECT FROM loop_search_inputs WHERE run_id=$1)`, pending.RunID)
			if old {
				assertDB(t, schemaOwner, `SELECT EXISTS(SELECT FROM openaso_migrations WHERE filename='026_ads_chrome.sql')
            AND EXISTS(SELECT FROM information_schema.columns WHERE table_name='ads_session' AND column_name='chrome')`)
			}
			check(t, svc.Process(ctx, 1))
			loopSynced(t, p)
			assertDB(t, p, `SELECT count(*)=3 FROM loop_search_inputs`)
			if _, err = p.Exec(ctx, `DELETE FROM loop_search_inputs`); err == nil {
				t.Fatal("mutable history")
			}
		})
	}
}

func TestLoopBoundaryAndRestart(t *testing.T) {
	s := lookupSearchService(t)
	ctx, p := t.Context(), s.pool
	loopSynced(t, p)
	loopMeasurement(t, s, "cores", "", "", time.Now(), 200)
	q, err := loopMarket("BR", "")
	check(t, err)
	tx, err := p.Begin(ctx)
	check(t, err)
	defer tx.Rollback(context.Background())
	id, err := openLoop(ctx, tx, q)
	check(t, err)
	if id == 0 {
		t.Fatal("no round")
	}
	// The next write must join the following round even before the first
	// page of the old one has been prepared.
	check(t, tx.Commit(ctx))
	loopMeasurement(t, s, "selo", "", "selo", time.Now(), 200)
	first, err := AdvanceLoop(ctx, p, "BR", "", 10, 1)
	check(t, err)
	if first.Phase != "complete" || first.Counts["zero"] != 1 || !first.Incoming {
		t.Fatal(first)
	}
	second, err := AdvanceLoop(ctx, p, "BR", "", 10, 1)
	check(t, err)
	if second.Generation != 2 || second.Incoming || second.Counts["reused"] != 1 {
		t.Fatal(second)
	}
	assertDB(t, p, "SELECT count(*)=1 FROM loop_candidates WHERE round_id=$1", id)
}

func TestLoopBlockingAndReopening(t *testing.T) {
	ctx, s := t.Context(), lookupSearchService(t)
	p, now := s.pool, time.Now()
	loopSynced(t, p)
	loopMeasurement(t, s, "cores", "", "cores papel", now, 200)
	loopMeasurement(t, s, "papel", "", "cores papel", now, 200)
	before, err := AdvanceLoop(ctx, p, "BR", "", 12, 100)
	check(t, err)
	if before.Counts["ready"] != 4 {
		t.Fatal(before)
	}
	loopMeasurement(t, s, "cores", "", "", now.Add(time.Second), 200)
	during, err := AdvanceLoop(ctx, p, "BR", "", 12, 100)
	check(t, err)
	if during.Counts["ready"] != 1 || during.Counts["deferred"] != 3 {
		t.Fatal(during)
	}
	loopMeasurement(t, s, "cores", "", "cores papel", now.Add(2*time.Second), 200)
	after, err := AdvanceLoop(ctx, p, "BR", "", 12, 100)
	check(t, err)
	if after.Counts["ready"] != 4 || after.Counts["deferred"] != 0 {
		t.Fatal(after)
	}
	assertDB(t, p, "SELECT count(*)=6 FROM loop_candidates")
}

func TestLoopCompletedRoundReopens(t *testing.T) {
	ctx, s := t.Context(), lookupSearchService(t)
	p, now := s.pool, time.Now()
	loopSynced(t, p)
	loopMeasurement(t, s, "cores", "", "cores", now, 200)
	loopMeasurement(t, s, "cores", "", "", now.Add(time.Second), 200)
	first, err := AdvanceLoop(ctx, p, "BR", "", 10, 10)
	check(t, err)
	if first.Phase != "complete" || first.Counts["zero"] != 1 {
		t.Fatal(first)
	}
	same, err := AdvanceLoop(ctx, p, "BR", "", 10, 10)
	check(t, err)
	if same.Round != first.Round {
		t.Fatal(same)
	}
	loopMeasurement(t, s, "cores", "", "cores", now.Add(2*time.Second), 200)
	next, err := AdvanceLoop(ctx, p, "BR", "", 10, 10)
	check(t, err)
	if next.Generation != 2 || next.Counts["ready"] != 1 {
		t.Fatal(next)
	}
	assertDB(t, p, `SELECT count(*)=1 FROM loop_documents`)
	assertDB(t, p, `SELECT term='cores cores' FROM loop_candidates WHERE round_id=$1 AND state='ready'`, next.Round)
}

func TestLoopSharesJobsAndFreezesScores(t *testing.T) {
	ctx, s := t.Context(), lookupSearchService(t)
	p := s.pool
	loopSynced(t, p)
	loopMeasurement(t, s, "seed", "", "cores papel", time.Now(), 200)
	ticket, err := s.Start(ctx, apple.Query{Country: "BR", Term: "papel"}, Options{})
	check(t, err)
	add := func(app int64, score int) {
		q := apple.KeywordQuery{App: app, Country: "BR", Terms: []string{"papel"}}
		a, err := s.Ads.FetchKeywords(ctx, keywordAnswer(score), testAdsCookie, q)
		check(t, err)
		check(t, s.Ads.Finish(ctx, a.RunID))
	}
	add(1, 5)
	_, err = AdvanceLoop(ctx, p, "BR", "", 1, 2)
	check(t, err)
	add(2, 90)
	got, err := AdvanceLoop(ctx, p, "BR", "", 10, 1)
	check(t, err)
	if got.Counts["shared"] != 1 || got.Counts["ready"] != 1 {
		t.Fatal(got)
	}
	assertDB(t, p, `SELECT run_id=$1 AND owner='shared' AND (origin->>'score')::int=5 FROM loop_candidates WHERE term='papel'`, ticket.RunID)
	assertDB(t, p, `SELECT count(*)=1 FROM river_job WHERE kind='search_fetch'`)
}

func TestLoopInheritedExpiry(t *testing.T) {
	// Move only a test copy of the expiry into the past to avoid depending
	// on wall-clock synchronization or sleeping for thirty days.
	var owner *pgxpool.Pool
	p := databaseSeeded(t, func(db *pgxpool.Pool) { owner = db })
	ctx := t.Context()
	s, err := New(p, testApple{})
	check(t, err)
	loopSynced(t, p)
	loopMeasurement(t, s, "seed", "", "cores", time.Now(), 200)
	zero := loopMeasurement(t, s, "cores", "", "", time.Now(), 200)
	first, err := AdvanceLoop(ctx, p, "BR", "", 10, 10)
	check(t, err)
	if first.Phase != "complete" {
		t.Fatal(first)
	}
	loopMeasurement(t, s, "other", "", "", time.Now(), 200)
	second, err := AdvanceLoop(ctx, p, "BR", "", 10, 10)
	check(t, err)
	if second.Phase != "complete" || second.Generation != 2 {
		t.Fatal(second)
	}
	assertDB(t, p, `SELECT NOT EXISTS(SELECT FROM loop_candidates WHERE round_id=$1 AND term='cores')`, second.Round)
	for _, table := range []string{"loop_search_inputs", "loop_blocks"} {
		_, err = owner.Exec(ctx, "UPDATE "+table+" SET blocked_until=now()-interval '1 second' WHERE run_id=$1", zero)
		check(t, err)
	}
	status, err := ReadLoop(ctx, p, "BR", "", 0, 0)
	check(t, err)
	if !status.Incoming {
		t.Fatal("expiry did not wake market")
	}
	third, err := AdvanceLoop(ctx, p, "BR", "", 10, 10)
	check(t, err)
	if third.Generation != 3 || third.Counts["ready"] != 1 {
		t.Fatal(third)
	}
	assertDB(t, p, `SELECT term='cores' FROM loop_candidates WHERE round_id=$1 AND state='ready'`, third.Round)
}

func TestLoopSubtitleBoundToVersion(t *testing.T) {
	s := lookupSearchService(t)
	p, ctx := s.pool, t.Context()
	loopMeasurement(t, s, "seed", "", "cores", time.Now(), 200)
	for i, version := range []string{"1", "2"} {
		_, err := p.Exec(ctx, `WITH q AS (
            INSERT INTO subtitle_requests(track_id,country,locale,title,version,url) VALUES (91,'BR','pt-BR','cores',$1,'test') RETURNING id
        ), a AS (
            INSERT INTO http_attempts(subtitle_id,url) SELECT id,'test' FROM q RETURNING id,subtitle_id
        ), h AS (
            INSERT INTO http_responses(attempt_id,received_at,status,content_type,body_gzip,body_sha256,error_message)
            SELECT id,now(),200,'text/html','x',repeat('x',32)::bytea,'' FROM a RETURNING attempt_id
        ) INSERT INTO app_subtitles SELECT a.subtitle_id,h.attempt_id,now(),'pt-BR',$2 FROM h JOIN a ON a.id=h.attempt_id`, version, []string{"papel", "wrong"}[i])
		check(t, err)
	}
	loopSynced(t, p)
	st, err := AdvanceLoop(ctx, p, "BR", "", 10, 10)
	check(t, err)
	if st.Counts["ready"] != 2 {
		t.Fatal(st)
	}
	assertDB(t, p, `SELECT subtitle_id=1 AND tokens::text LIKE '%papel%' AND tokens::text NOT LIKE '%wrong%' FROM loop_documents`)
}

func TestLoopCLIValidation(t *testing.T) {
	ctx := t.Context()
	if _, err := AdvanceLoop(ctx, nil, "BR", "ja", 1, 10); err == nil {
		t.Fatal("bad locale")
	}
	if _, err := AdvanceLoop(ctx, nil, "BR", "", 1, 101); err == nil {
		t.Fatal("oversize")
	}
	if _, err := ReadLoop(ctx, nil, "BR", "", -1, 1); err == nil {
		t.Fatal("negative after")
	}
	if _, err := SyncLoop(ctx, nil, 0); err == nil {
		t.Fatal("invalid page count")
	}
}

func TestLoopPreviouslyGeneratedTermCanExpire(t *testing.T) {
	var owner *pgxpool.Pool
	p := databaseSeeded(t, func(db *pgxpool.Pool) { owner = db })
	ctx := t.Context()
	s, err := New(p, testApple{})
	check(t, err)
	loopSynced(t, p)
	const long = "abcdefghijklmnop"
	loopMeasurement(t, s, long, "", long, time.Now(), 200)
	first, err := AdvanceLoop(ctx, p, "BR", "", 10, 10)
	check(t, err)
	if first.Phase != "complete" || first.Counts["reused"] != 1 {
		t.Fatal(first)
	}
	zero := loopMeasurement(t, s, long, "", "", time.Now(), 200)
	second, err := AdvanceLoop(ctx, p, "BR", "", 10, 10)
	check(t, err)
	if second.Phase != "complete" || second.Counts["zero"] != 1 {
		t.Fatal(second)
	}
	assertDB(t, p, "SELECT depth=0 FROM loop_candidates WHERE round_id=$1", second.Round)
	for _, table := range []string{"loop_search_inputs", "loop_blocks"} {
		_, err = owner.Exec(ctx, "UPDATE "+table+" SET blocked_until=now()-interval '1 second' WHERE run_id=$1", zero)
		check(t, err)
	}
	next, err := AdvanceLoop(ctx, p, "BR", "", 10, 10)
	check(t, err)
	if next.Generation != 3 || next.Counts["ready"] != 1 {
		t.Fatal(next)
	}
}
