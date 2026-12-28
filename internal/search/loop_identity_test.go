package search

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"findaso/internal/apple"
	"findaso/internal/archive"
	"findaso/internal/catalog"
)

func freezeIdentityRound(t *testing.T, s *Service) {
	t.Helper()
	ctx := t.Context()
	check(t, pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		id, err := openLoop(ctx, tx, apple.Query{Country: "BR", Locale: "pt-BR"})
		if err == nil && id == 0 {
			t.Fatal("expected an open round")
		}
		return err
	}))
}

func TestLoopOfflineSubtitlePeriod(t *testing.T) {
	for _, test := range []string{"same timestamp", "late change"} {
		t.Run(test, func(t *testing.T) {
			s := lookupSearchService(t)
			ctx, p := t.Context(), s.pool
			at := time.Now().Add(-3 * time.Hour)
			loopMeasurement(t, s, "first", "", "cores", at.Add(-time.Hour), 200)
			check(t, pgx.BeginFunc(ctx, p, func(tx pgx.Tx) error {
				page := apple.ProductPage{ID: 91, Country: "BR", Locale: "pt-BR", Title: "cores", Link: "https://apps.apple.com/br/app/cores/id91"}
				id, _, err := catalog.RequestSubtitle(ctx, tx, page, "1")
				if err != nil {
					return err
				}
				a, err := archive.BeginSubtitle(ctx, tx, id, page.URL())
				if err != nil {
					return err
				}
				html := `<html lang="pt-BR"><link rel="canonical" href="` + page.URL() + `"><h1>cores</h1><p class="subtitle">obsolete</p>`
				if err = archive.Save(ctx, tx, a, archive.Response{ReceivedAt: at, Status: 200, Body: []byte(html)}); err != nil {
					return err
				}
				_, err = tx.Exec(ctx, "UPDATE subtitle_requests SET state='processing',attempt_id=$2 WHERE id=$1", id, a)
				return err
			}))
			check(t, s.parseSubtitle(ctx, 1))
			assertDB(t, p, "SELECT subtitle='obsolete' FROM app_subtitles")
			if test == "same timestamp" {
				// Break ties by physical attempt ID, including the subtitle.
				loopMeasurement(t, s, "other", "", "nova", at, 200)
				loopMeasurement(t, s, "back", "", "cores", at, 200)
				loopSynced(t, p)
			} else {
				loopMeasurement(t, s, "back", "", "cores", at.Add(time.Hour), 200)
				loopSynced(t, p)
				freezeIdentityRound(t, s)
				loopMeasurement(t, s, "other", "", "nova", at.Add(time.Minute), 200)
			}
			_, err := AdvanceLoop(ctx, p, "BR", "", 12, 100)
			check(t, err)
			if test == "same timestamp" {
				assertDB(t, p, "SELECT subtitle_id IS NULL FROM loop_documents")
				assertDB(t, p, "SELECT NOT EXISTS(SELECT FROM loop_candidates WHERE term='obsolete')")
			} else {
				assertDB(t, p, "SELECT subtitle_id=1 AND tokens::text LIKE '%obsolete%' FROM loop_documents WHERE generation=1")
				check(t, pgx.BeginFunc(ctx, p, func(tx pgx.Tx) error {
					docs, _, err := catalog.LoopSources(ctx, tx, "BR", "pt-BR", 2, 0, 10)
					if err == nil && (len(docs) != 1 || docs[0].SubtitleID != nil || docs[0].Title != "cores") {
						t.Fatal(docs)
					}
					return err
				}))
			}
			assertDB(t, p, "SELECT count(*)=1 FROM app_subtitles")
		})
	}
}

func TestLoopVersionWithoutText(t *testing.T) {
	s := detailService(t, 0)
	ctx, p := t.Context(), s.pool
	loopSynced(t, p)
	switchLoop(t, p, true)
	trackedSearch(t, s, apple.Query{Country: "BR", Term: "first"}, 1, detailBody(detailIDs(1), "1"))
	details(t, s)
	freezeIdentityRound(t, s)
	trackedSearch(t, s, apple.Query{Country: "BR", Term: "same"}, 2, detailBody(detailIDs(1), "1"))
	details(t, s)
	assertDB(t, p, "SELECT count(*)=2 AND bool_and('papel'=ANY(word_keys)) FROM loop_ready_sources")
	run := trackedSearch(t, s, apple.Query{Country: "BR", Term: "changed"}, 3,
		`{"resultCount":1,"results":[{"kind":"software","trackId":1,"version":"2"}]}`)
	details(t, s)
	current := `SELECT source_id=(SELECT attempt_id FROM search_runs WHERE id=$1) AND description_id IS NULL
		AND subtitle_id IS NULL AND word_keys='{}' AND word_refs=ARRAY[source_id,NULL,NULL]::bigint[]
		FROM loop_ready_sources WHERE generation=2`
	assertDB(t, p, current, run)
	dispatch(t, s)
	var lookup int64
	check(t, p.QueryRow(ctx, "SELECT id FROM lookup_runs").Scan(&lookup))
	completeDiscoveryLookup(t, s, lookup, detailBody(nil, "2"))
	details(t, s)
	assertDB(t, p, current, run)
	assertDB(t, p, "SELECT phase='done' AND lookup_missing AND subtitle_missing AND published FROM loop_detail_tasks")
	assertDB(t, p, "SELECT 'papel'=ANY(word_keys) FROM loop_ready_sources WHERE generation=1")
	assertDB(t, p, "SELECT count(*)=4 FROM http_responses")
	progress, err := LoopProgress(ctx, p, "BR", "pt-BR")
	check(t, err)
	if progress.NextRoundWords == nil || *progress.NextRoundWords != 0 {
		t.Fatal(progress)
	}
}

func TestLoopResumeSubtitle(t *testing.T) {
	for _, version := range []string{"1", "2"} {
		t.Run(version, func(t *testing.T) {
			ctx := t.Context()
			var owner *pgxpool.Pool
			p := databaseSeeded(t, func(db *pgxpool.Pool) { owner = db })
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if calls.Add(1) == 1 {
					http.Error(w, "wait", 429)
					return
				}
				fmt.Fprint(w, `<html lang="pt-BR"><link rel="canonical" href="https://apps.apple.com/br/app/cores/id1"><h1>cores 1</h1><p class="subtitle">desenhar</p>`)
			}))
			t.Cleanup(server.Close)
			s, err := New(p, detailClient{server})
			check(t, err)
			loopSynced(t, p)
			switchLoop(t, p, true)
			trackedSearch(t, s, apple.Query{Country: "BR", Term: "first"}, 1, detailBody(detailIDs(1), "1"))
			details(t, s)
			dispatch(t, s)
			switchLoop(t, p, false)
			assertDB(t, p, "SELECT state='pending' FROM river_job WHERE kind='product_subtitle'")
			trackedSearch(t, s, apple.Query{Country: "BR", Term: "latest"}, 2, detailBody(detailIDs(1), version))
			_, err = owner.Exec(ctx, `UPDATE subtitle_requests SET created_at=now()-interval '25 hours';
				UPDATE river_job SET state='completed',finalized_at=now() WHERE kind='search_fetch';
				UPDATE apple_budget SET next_at=now()`)
			check(t, err)
			switchLoop(t, p, true)
			wait, err := s.fetchSubtitle(ctx, 1)
			check(t, err)
			details(t, s)
			id := int64(1)
			if version == "2" {
				if calls.Load() != 0 {
					t.Fatal("fetched obsolete version")
				}
				assertDB(t, p, "SELECT state='failed' AND attempt_id IS NULL FROM subtitle_requests WHERE id=1")
				assertDB(t, p, "SELECT phase='lookup' AND subtitle_id IS NULL FROM loop_detail_tasks")
				dispatch(t, s)
				completeDiscoveryLookup(t, s, 1, detailBody(detailIDs(1), "2"))
				details(t, s)
				dispatch(t, s)
				id = 2
				wait, err = s.fetchSubtitle(ctx, id)
				check(t, err)
			}
			if wait < time.Minute || calls.Load() != 1 {
				t.Fatal(wait, calls.Load())
			}
			assertDB(t, p, "SELECT next_at>now() FROM apple_budget")
			// A manual consumer joins the same retry, even after a long pause.
			join := func() {
				t.Helper()
				check(t, pgx.BeginFunc(ctx, p, func(tx pgx.Tx) error {
					page := apple.ProductPage{ID: 1, Country: "BR", Locale: "pt-BR", Title: "cores 1", Link: "https://apps.apple.com/br/app/cores/id1"}
					got, created, err := catalog.RequestSubtitle(ctx, tx, page, version)
					if err == nil && (got != id || created) {
						t.Fatal(got, created)
					}
					return err
				}))
			}
			join()
			_, err = p.Exec(ctx, "UPDATE apple_budget SET next_at=now(); UPDATE subtitle_requests SET retry_at=now() WHERE state='queued'")
			check(t, err)
			_, err = s.fetchSubtitle(ctx, id)
			check(t, err)
			check(t, s.parseSubtitle(ctx, id))
			details(t, s)
			join()
			assertDB(t, p, "SELECT count(*)=2 AND bool_and(subtitle_id=$1) FROM http_attempts WHERE subtitle_id IS NOT NULL", id)
			assertDB(t, p, "SELECT count(*)=1 AND bool_and(state='done') FROM subtitle_requests WHERE version=$1", version)
			assertDB(t, p, "SELECT phase='done' AND subtitle_id=$1 AND NOT subtitle_missing FROM loop_detail_tasks", id)
			assertDB(t, p, "SELECT subtitle_id=$1 AND 'desenhar'=ANY(word_keys) FROM loop_ready_sources", id)
		})
	}
}

func TestLoopReinspectUpgrade(t *testing.T) {
	ctx := t.Context()
	p := databaseSeeded(t, func(owner *pgxpool.Pool) {
		seedDiscoverySchema(t, owner, "033_search_receipts.sql")
		_, err := owner.Exec(ctx, `INSERT INTO apple_storefront_locales VALUES ('BR','BRA','Brazil','pt-BR',true,'pt_br',current_date);
			INSERT INTO loop_markets(country,locale) VALUES('BR','pt-BR');
			INSERT INTO loop_turns(country,locale) VALUES('BR','pt-BR');
			INSERT INTO subtitle_requests(track_id,country,locale,title,version,url,state,created_at)
				SELECT i,'BR','pt-BR','cores','1','https://apps.apple.com/br/app/cores/id'||i,'failed',now()-interval '25 hours'
				FROM generate_series(1,3) i;
			INSERT INTO loop_requests(subtitle_id) VALUES (1),(2);
			INSERT INTO http_attempts(subtitle_id,url) SELECT id,url FROM subtitle_requests WHERE id=2;
			INSERT INTO loop_detail_tasks(country,locale,track_id,priority,eligible,phase,subtitle_id,subtitle_missing,published)
				SELECT country,locale,track_id,true,true,'done',id,true,true FROM subtitle_requests;
			INSERT INTO loop_detail_tasks(country,locale,track_id,priority,eligible,phase,word_refs)
				VALUES ('BR','pt-BR',4,true,true,'done',ARRAY[10,NULL,NULL]::bigint[])`)
		check(t, err)
	})
	assertDB(t, p, "SELECT phase='inspect' AND subtitle_id IS NULL FROM loop_detail_tasks WHERE track_id=1")
	assertDB(t, p, "SELECT bool_and(phase='done' AND subtitle_id=track_id) FROM loop_detail_tasks WHERE track_id IN (2,3)")
	assertDB(t, p, "SELECT phase='inspect' AND word_keys IS NULL FROM loop_detail_tasks WHERE track_id=4")
	assertDB(t, p, "SELECT count(*)=3 AND bool_and(state='failed') FROM subtitle_requests")
	assertDB(t, p, "SELECT count(*)=1 AND min(subtitle_id)=2 FROM http_attempts")
}
