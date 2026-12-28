package search

import (
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"findaso/internal/apple"
	"findaso/internal/catalog"
)

// Keep the same three real River jobs ready for every grant. The isolated
// clock advances without HTTP so each policy sees exactly the same demand.
func TestLoopEfficiencyShares(t *testing.T) {
	for _, tc := range []struct {
		share int
		want  [3]int
	}{
		{20, [3]int{12, 12, 36}}, {33, [3]int{20, 10, 30}}, {60, [3]int{36, 6, 18}},
	} {
		t.Run(fmt.Sprint(tc.share), func(t *testing.T) {
			ctx := t.Context()
			var owner *pgxpool.Pool
			p := databaseSeeded(t, func(db *pgxpool.Pool) { owner = db })
			s, err := New(p, detailClient{})
			check(t, err)
			loopSynced(t, p)
			_, err = owner.Exec(ctx, "UPDATE loop_settings SET search_share=$1", tc.share)
			check(t, err)
			_, err = catalog.TrackApps(ctx, p, []int64{2})
			check(t, err)
			trackedSearch(t, s, apple.Query{Country: "BR", Term: "cores"}, 1, detailBody(detailIDs(2), "1"))
			// The synthetic Search was already parsed synchronously by the fixture.
			_, err = owner.Exec(ctx, "UPDATE river_job SET state='completed',finalized_at=now() WHERE queue='fetch'")
			check(t, err)
			switchLoop(t, p, true)
			queueMarket(t, s, "BR", "pt-BR", 5)
			details(t, s)
			assertDB(t, p, "SELECT phase='lookup' AND published FROM loop_detail_tasks WHERE track_id=2")
			assertDB(t, p, "SELECT phase='subtitle' AND published FROM loop_detail_tasks WHERE track_id=1")
			for range 4 {
				dispatch(t, s)
			}
			assertDB(t, p, "SELECT count(DISTINCT j.kind)=3 FROM loop_waiting w JOIN river_job j ON j.id=w.job_id")
			kinds := [3]string{"search_fetch", "lookup_fetch", "product_subtitle"}
			var got [3]int
			for i := range 60 {
				err = pgx.BeginFunc(ctx, p, func(tx pgx.Tx) error {
					if _, e := tx.Exec(ctx, "UPDATE apple_budget SET next_at=now()"); e != nil {
						return e
					}
					for offset := range kinds {
						k := (i + offset) % len(kinds)
						wait, e := apple.ReserveLoop(ctx, tx, "BR", "pt-BR", kinds[k])
						if errors.Is(e, apple.ErrYield) {
							continue
						}
						if e != nil {
							return e
						}
						if wait > 0 {
							return fmt.Errorf("unexpected wait %v", wait)
						}
						got[k]++
						return nil
					}
					return errors.New("all jobs yielded")
				})
				check(t, err)
			}
			t.Logf("60 grants, search/lookup/page = %v", got)
			if got != tc.want {
				t.Fatalf("want %v got %v", tc.want, got)
			}
			assertDB(t, p, "SELECT max(last_slot)=60 FROM loop_turns")
		})
	}
}

func TestLoopEfficiencyUpgrade(t *testing.T) {
	p := databaseSeeded(t, func(owner *pgxpool.Pool) {
		seedDiscoverySchema(t, owner, "031_loop_panel.sql")
		_, err := owner.Exec(t.Context(), `INSERT INTO apple_storefront_locales VALUES ('BR','BRA','Brazil','pt-BR',true,'pt_br',current_date);
            INSERT INTO loop_markets(country,locale) VALUES('BR','pt-BR');
            INSERT INTO loop_turns(country,locale,last_slot) VALUES('BR','pt-BR',56);
            INSERT INTO loop_detail_tasks(country,locale,track_id,priority,eligible,phase)
              VALUES ('BR','pt-BR',1,true,false,'lookup'),('BR','pt-BR',2,false,false,'subtitle_wait');
            INSERT INTO loop_rounds(country,locale,generation,phase,exhausted,wait_reason,detailed)
              VALUES('BR','pt-BR',1,'generate',true,'details',true)`)
		check(t, err)
	})
	assertDB(t, p, "SELECT last_slot=56 AND search_slot=0 FROM loop_turns WHERE country='BR' AND locale='pt-BR'")
	assertDB(t, p, "SELECT phase='inspect' FROM loop_detail_tasks WHERE track_id=1")
	assertDB(t, p, "SELECT phase='subtitle_wait' FROM loop_detail_tasks WHERE track_id=2")
	assertDB(t, p, "SELECT search_share=60 FROM loop_settings")
	s, err := New(p, testApple{})
	check(t, err)
	loopSynced(t, p)
	switchLoop(t, p, true)
	_, err = s.prepareLoop(t.Context())
	check(t, err)
	assertDB(t, p, "SELECT completed_at IS NOT NULL FROM loop_rounds")
}

func TestLoopEfficiencyLateVersionClearsOnlyOpenSubtitle(t *testing.T) {
	ctx, s := t.Context(), detailService(t, 0)
	p := s.pool
	loopSynced(t, p)
	switchLoop(t, p, true)
	record := func(term string, day int, version string) {
		trackedSearch(t, s, apple.Query{Country: "BR", Term: term}, day, detailBody(detailIDs(1), version))
	}
	record("first", 1, "1")
	_, err := p.Exec(ctx, `WITH q AS (
		INSERT INTO subtitle_requests(track_id,country,locale,title,version,url,state)
		VALUES (1,'BR','pt-BR','cores 1','1','test','done') RETURNING id
	), a AS (
		INSERT INTO http_attempts(subtitle_id,url) SELECT id,'test' FROM q RETURNING id,subtitle_id
	), h AS (
		INSERT INTO http_responses(attempt_id,received_at,status,content_type,body_gzip,body_sha256,error_message)
		SELECT id,'2020-01-01 12:00Z',200,'text/html','x',repeat('x',32)::bytea,'' FROM a RETURNING attempt_id,received_at
	) INSERT INTO app_subtitles SELECT a.subtitle_id,h.attempt_id,h.received_at,'pt-BR','desenhar' FROM h JOIN a ON a.id=h.attempt_id`)
	check(t, err)
	details(t, s)
	check(t, pgx.BeginFunc(ctx, p, func(tx pgx.Tx) error {
		_, e := openLoop(ctx, tx, apple.Query{Country: "BR", Locale: "pt-BR"})
		return e
	}))
	record("latest", 3, "1")
	details(t, s)
	assertDB(t, p, "SELECT count(*)=2 AND bool_and(subtitle_id IS NOT NULL) FROM loop_ready_sources")
	record("late", 2, "2")
	details(t, s)
	assertDB(t, p, "SELECT phase='lookup' AND published AND word_refs[3] IS NULL FROM loop_detail_tasks")
	assertDB(t, p, "SELECT subtitle_id IS NULL AND NOT ('desenhar'=ANY(word_keys)) FROM loop_ready_sources WHERE generation=2")
	assertDB(t, p, "SELECT subtitle_id IS NOT NULL AND 'desenhar'=ANY(word_keys) FROM loop_ready_sources WHERE generation=1")
}

func TestLoopEfficiencyLegacyPendingText(t *testing.T) {
	ctx := t.Context()
	var owner *pgxpool.Pool
	p := databaseSeeded(t, func(db *pgxpool.Pool) { owner = db })
	s, err := New(p, detailClient{})
	check(t, err)
	loopSynced(t, p)
	switchLoop(t, p, true)
	trackedSearch(t, s, apple.Query{Country: "BR", Term: "cores"}, 1, detailBody(detailIDs(1), "1"))
	trackedSearch(t, s, apple.Query{Country: "BR", Term: "papel"}, 2, incompleteBody([]int64{2}))
	details(t, s)
	dispatch(t, s)
	dispatch(t, s)
	// Emulate 031's two waiting tasks with no prepared text.
	_, err = owner.Exec(ctx, `DELETE FROM loop_ready_sources;
		UPDATE loop_detail_tasks SET published=false,word_refs=NULL,word_keys=NULL`)
	check(t, err)
	for range 2 {
		details(t, s)
		dispatch(t, s)
	}
	assertDB(t, p, "SELECT count(*)=2 AND bool_and(subtitle_id IS NULL AND 'cores'=ANY(word_keys)) FROM loop_ready_sources")
	assertDB(t, p, "SELECT phase='subtitle_wait' AND subtitle_id=(SELECT id FROM subtitle_requests) FROM loop_detail_tasks WHERE track_id=1")
	assertDB(t, p, "SELECT phase='lookup_wait' AND lookup_id=(SELECT id FROM lookup_runs) FROM loop_detail_tasks WHERE track_id=2")
	assertDB(t, p, "SELECT count(*)=2 FROM loop_waiting")
}

func TestLoopEfficiencyNewSearchWhileWaiting(t *testing.T) {
	s := detailService(t, 0)
	p := s.pool
	loopSynced(t, p)
	switchLoop(t, p, true)
	trackedSearch(t, s, apple.Query{Country: "BR", Term: "first"}, 1, incompleteBody([]int64{1}))
	trackedSearch(t, s, apple.Query{Country: "BR", Term: "second"}, 1, detailBody([]int64{2}, "1"))
	details(t, s)
	dispatch(t, s)
	dispatch(t, s)
	assertDB(t, p, "SELECT published AND phase='lookup_wait' FROM loop_detail_tasks WHERE track_id=1")
	assertDB(t, p, "SELECT published AND phase='subtitle_wait' FROM loop_detail_tasks WHERE track_id=2")
	// A later Search supplies a missing description and refreshes the
	// other app before either background response has arrived.
	run := trackedSearch(t, s, apple.Query{Country: "BR", Term: "third"}, 3, detailBody(detailIDs(2), "1"))
	details(t, s)
	dispatch(t, s)
	assertDB(t, p, `SELECT count(*)=2 AND bool_and(source_id=(SELECT attempt_id FROM search_runs WHERE id=$1)
	 AND 'papel'=ANY(word_keys)) FROM loop_ready_sources`, run)
	assertDB(t, p, "SELECT phase='lookup_wait' AND lookup_id=(SELECT id FROM lookup_runs) FROM loop_detail_tasks WHERE track_id=1")
	assertDB(t, p, "SELECT phase='subtitle_wait' AND subtitle_id=(SELECT id FROM subtitle_requests) FROM loop_detail_tasks WHERE track_id=2")
	// A late version break detaches the stale page, but preserves its job.
	trackedSearch(t, s, apple.Query{Country: "BR", Term: "middle"}, 2, detailBody([]int64{2}, "2"))
	details(t, s)
	assertDB(t, p, "SELECT phase='lookup' AND subtitle_id IS NULL AND published AND identity_start=source_id FROM loop_detail_tasks WHERE track_id=2")
	assertDB(t, p, "SELECT count(*)=2 FROM loop_waiting")
}
