package catalog

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"findaso/internal/apple"
	"findaso/internal/jobs"
)

// Cancel ends only this pending batch. Archive receipts, previous observations
// and the user's independent daily tracking choices remain intact.
func (s *Service) Cancel(ctx context.Context, runID int64) (jobs.Result, error) {
	return s.CancelIn(ctx, s.pool, runID)
}

func (s *Service) CancelIn(ctx context.Context, db jobs.CommandDB, runID int64) (jobs.Result, error) {
	out := jobs.Result{Kind: "lookup", RunID: runID, State: "cancelled", Action: "cancelled"}
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		var state string
		var jobID *int64
		if err := tx.QueryRow(ctx, `SELECT state,job_id,ids FROM lookup_runs
			WHERE id=$1 FOR UPDATE`, runID).Scan(&state, &jobID, &out.TrackIDs); err != nil {
			return err
		}
		if state == "cancelled" {
			return nil
		}
		if err := jobs.CancelPending(ctx, tx, s.jobs, "lookup", state, runID, jobID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE lookup_runs SET state='cancelled',
			cancelled_at=clock_timestamp(),retry_at=NULL WHERE id=$1`, runID); err != nil {
			return err
		}
		if _, err := lockTargets(ctx, tx, runID); err != nil {
			return err
		}
		// The next scheduler tick must not immediately recreate this batch.
		// New explicit requests may still proceed via enqueue.
		_, err := tx.Exec(ctx, `UPDATE lookup_targets t SET next_at=
			CASE WHEN t.active THEN greatest(r.reuse_until,r.cancelled_at+interval '24 hours')
			     ELSE r.cancelled_at END
			FROM lookup_runs r WHERE t.run_id=r.id AND r.id=$1`, runID)
		return err
	})
	if err != nil {
		return jobs.Result{}, err
	}
	return out, nil
}

// Retry serializes requests on the failed run. The child reference survives
// River cleanup so a repeated command cannot start another fetch.
func (s *Service) Retry(ctx context.Context, runID int64) (jobs.Result, error) {
	return s.RetryIn(ctx, s.pool, runID)
}

func (s *Service) RetryIn(ctx context.Context, db jobs.CommandDB, runID int64) (jobs.Result, error) {
	out := jobs.Result{Kind: "lookup", OriginalRunID: runID}
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		var state, requested string
		var q apple.LookupQuery
		var archived bool
		err := tx.QueryRow(ctx, `SELECT r.state,r.country,r.locale,r.language,r.requested_locale,r.ids,
			coalesce(h.status=200 AND h.error_message='',false)
			FROM lookup_runs r LEFT JOIN http_responses h ON h.attempt_id=r.attempt_id
			WHERE r.id=$1 FOR UPDATE OF r`, runID).
			Scan(&state, &q.Country, &q.Locale, &q.Language, &requested, &q.IDs, &archived)
		if err != nil {
			return err
		}
		if state != "failed" && state != "invalid" {
			return fmt.Errorf("lookup run %d is %s, expected failed or invalid", runID, state)
		}
		err = tx.QueryRow(ctx, "SELECT id,state,ids FROM lookup_runs WHERE retry_of=$1", runID).
			Scan(&out.RunID, &out.State, &out.TrackIDs)
		if err == nil {
			out.Action = "existing"
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}

		owned, err := lockTargets(ctx, tx, runID)
		if err != nil {
			return err
		}
		if state == "failed" && archived {
			// A failed local parser may be retried without calling Apple. Keep
			// the original attempt and all original IDs for source validation.
			if _, err := tx.Exec(ctx, `UPDATE lookup_runs r SET state='processing',retry_at=NULL,
				reuse_until=coalesce(r.reuse_until,greatest(h.received_at+interval '24 hours',h.fresh_until))
				FROM http_responses h WHERE r.id=$1 AND r.attempt_id=h.attempt_id`, runID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE lookup_targets SET next_at=NULL WHERE run_id=$1`, runID); err != nil {
				return err
			}
			out.RunID, out.State, out.Action, out.TrackIDs = runID, "processing", "reprocess", q.IDs
			return s.linkJob(ctx, tx, runID, true)
		}
		if len(owned) == 0 {
			return fmt.Errorf("lookup run %d has no remaining targets, check newer runs", runID)
		}
		// Only targets still pointing at the failed batch can bypass its
		// one-hour failure delay. Never displace another request or cache.
		q.IDs = owned
		out.State, out.Action, out.TrackIDs = "queued", "requeued", owned
		out.RunID, err = s.queueBatch(ctx, tx, q, requested, &runID, jobs.LookupPriority)
		return err
	})
	if err != nil {
		return jobs.Result{}, err
	}
	return out, nil
}

// The caller holds the run row lock. Use the same order as enqueue and finish.
func lockTargets(ctx context.Context, tx pgx.Tx, runID int64) ([]int64, error) {
	rows, err := tx.Query(ctx, `SELECT track_id FROM lookup_targets
		WHERE run_id=$1 ORDER BY track_id FOR UPDATE`, runID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[int64])
}
