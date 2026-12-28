package search

import (
	"slices"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"

	"findaso/internal/apple"
	"findaso/internal/archive"
)

func TestLookupCancelPending(t *testing.T) {
	ctx, p := t.Context(), database(t)
	s, err := New(p, testApple{})
	check(t, err)
	q := apple.LookupQuery{IDs: []int64{1, 2}, Country: "AT"}
	tickets, err := s.Catalog.Start(ctx, q, true)
	check(t, err)
	id := tickets[0].RunID
	_, err = p.Exec(ctx, `UPDATE river_job SET state='scheduled',scheduled_at=now()+interval '1 hour'
		WHERE id=(SELECT job_id FROM lookup_runs WHERE id=$1)`, id)
	check(t, err)
	v, err := s.Catalog.Cancel(ctx, id)
	check(t, err)
	if v.Action != "cancelled" || v.State != "cancelled" || !slices.Equal(v.TrackIDs, q.IDs) {
		t.Fatal(v)
	}
	again, err := s.Catalog.Cancel(ctx, id)
	check(t, err)
	if again.Action != "cancelled" || again.RunID != id {
		t.Fatal(again)
	}
	check(t, s.Schedule(ctx))
	assertDB(t, p, `SELECT count(*)=1 AND bool_and(r.state='cancelled' AND r.cancelled_at IS NOT NULL AND j.state='cancelled')
		FROM lookup_runs r JOIN river_job j ON j.id=r.job_id`)
	assertDB(t, p, `SELECT count(*)=2 AND bool_and(active AND next_at>now()+interval '23 hours') FROM lookup_targets`)
	if _, err = s.Catalog.Retry(ctx, id); err == nil {
		t.Fatal("retried cancelled lookup")
	}
	next, err := s.Catalog.Start(ctx, q, false)
	check(t, err)
	if next[0].RunID == id || !next[0].Active || next[0].Source != "queued" {
		t.Fatal(next)
	}
	_, err = p.Exec(ctx, `UPDATE river_job SET state='running',attempted_at=now()
		WHERE id=(SELECT job_id FROM lookup_runs WHERE id=$1)`, next[0].RunID)
	check(t, err)
	if _, err = s.Catalog.Cancel(ctx, next[0].RunID); err == nil {
		t.Fatal("cancelled running job")
	}
	assertDB(t, p, `SELECT state='queued' AND cancelled_at IS NULL FROM lookup_runs WHERE id=$1`, next[0].RunID)
}

// Simulate a failed terminal run after River has already removed its job.
func failedLookup(t *testing.T, s *Service, q apple.LookupQuery, response archive.Response) (int64, int64) {
	t.Helper()
	ctx := t.Context()
	tickets, err := s.Catalog.Start(ctx, q, true)
	check(t, err)
	id := tickets[0].RunID
	var attempt int64
	check(t, pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		attempt, err = archive.BeginLookup(ctx, tx, id, q.URL())
		if err != nil {
			return err
		}
		if err = archive.Save(ctx, tx, attempt, response); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `DELETE FROM river_job WHERE id=(SELECT job_id FROM lookup_runs WHERE id=$1)`, id); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `UPDATE lookup_runs SET state='failed',attempt_id=$2,error_message='aborted' WHERE id=$1`, id, attempt); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE lookup_targets SET next_at=now()+interval '1 hour' WHERE run_id=$1`, id)
		return err
	}))
	return id, attempt
}

func TestLookupRetryAfterRiverCleanup(t *testing.T) {
	ctx, p := t.Context(), database(t)
	s, err := New(p, testApple{})
	check(t, err)
	q := apple.LookupQuery{IDs: []int64{1, 2, 3}, Country: "AT", Locale: "en-GB"}
	id, attempt := failedLookup(t, s, q, archive.Response{Status: 400, ErrorMessage: "HTTP 400", Body: []byte("old")})
	// A newer independent lookup owns one of the original IDs.
	_, err = p.Exec(ctx, `UPDATE lookup_targets SET next_at=now() WHERE track_id=2`)
	check(t, err)
	q.IDs = []int64{2}
	newer, err := s.Catalog.Start(ctx, q, false)
	check(t, err)
	var wg sync.WaitGroup
	for range 5 {
		wg.Go(func() {
			v, err := s.Catalog.Retry(ctx, id)
			if err != nil || v.RunID == id || v.OriginalRunID != id ||
				(v.Action != "requeued" && v.Action != "existing") || !slices.Equal(v.TrackIDs, []int64{1, 3}) {
				t.Errorf("retry %+v, %v", v, err)
			}
		})
	}
	wg.Wait()
	assertDB(t, p, `SELECT count(*)=1 AND bool_and(r.ids=ARRAY[1,3]::bigint[] AND r.country='AT'
		AND r.locale='en-GB' AND r.language='en_gb' AND r.requested_locale='en-GB'
		AND j.kind='lookup_fetch' AND r.state='queued' AND r.attempt_id IS NULL)
		FROM lookup_runs r JOIN river_job j ON j.id=r.job_id WHERE r.retry_of=$1`, id)
	assertDB(t, p, `SELECT run_id=$1 AND active FROM lookup_targets WHERE track_id=2`, newer[0].RunID)
	assertDB(t, p, `SELECT state='failed' AND error_message='aborted' AND attempt_id=$2 FROM lookup_runs WHERE id=$1`, id, attempt)
	rec, err := archive.Load(ctx, p, attempt)
	check(t, err)
	if string(rec.Body) != "old" {
		t.Fatal("lost original response")
	}
}

func TestLookupRetryArchivedParse(t *testing.T) {
	for _, tc := range []string{"success", "cancel", "invalid"} {
		t.Run(tc, func(t *testing.T) {
			ctx, p := t.Context(), database(t)
			s, err := New(p, testApple{})
			check(t, err)
			q := apple.LookupQuery{IDs: []int64{1}, Country: "AT"}
			body := `{"resultCount":1,"results":[{"trackId":1,"kind":"software"}]}`
			if tc == "invalid" {
				body = "{"
			}
			id, attempt := failedLookup(t, s, q, archive.Response{Status: 200, Body: []byte(body)})
			if tc == "invalid" {
				check(t, s.Catalog.Process(ctx, id))
				assertDB(t, p, `SELECT state='invalid' FROM lookup_runs WHERE id=$1`, id)
			}
			v, err := s.Catalog.Retry(ctx, id)
			check(t, err)
			if tc == "invalid" {
				if v.Action != "requeued" || v.RunID == id {
					t.Fatal(v)
				}
				return
			}
			if v.Action != "reprocess" || v.RunID != id || v.State != "processing" {
				t.Fatal(v)
			}
			assertDB(t, p, `SELECT j.kind='lookup_parse' AND t.next_at IS NULL
				FROM lookup_runs r JOIN river_job j ON j.id=r.job_id JOIN lookup_targets t ON t.run_id=r.id WHERE r.id=$1`, id)
			if tc == "cancel" {
				_, err = s.Catalog.Cancel(ctx, id)
				check(t, err)
			}
			err = s.Catalog.Process(ctx, id)
			if tc == "cancel" {
				if err == nil {
					t.Fatal("manual replay succeeded after cancellation")
				}
			} else {
				check(t, err)
			}
			check(t, s.Schedule(ctx))
			if tc == "cancel" {
				assertDB(t, p, `SELECT state='cancelled' AND attempt_id=$2 FROM lookup_runs WHERE id=$1`, id, attempt)
				assertDB(t, p, `SELECT count(*)=0 FROM app_observations`)
			} else {
				assertDB(t, p, `SELECT state='done' AND result_count=1 FROM lookup_runs WHERE id=$1`, id)
				assertDB(t, p, `SELECT count(*)=1 FROM app_observations`)
			}
			assertDB(t, p, `SELECT count(*)=1 FROM http_attempts`)
			rec, err := archive.Load(ctx, p, attempt)
			check(t, err)
			if string(rec.Body) != body {
				t.Fatal("archived response changed")
			}
		})
	}
}
