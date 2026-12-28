// Package jobs exposes the durable FindASO runs and their current River jobs.
package jobs

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
)

type Result struct {
	Kind          string  `json:"kind"`
	RunID         int64   `json:"run_id"`
	OriginalRunID int64   `json:"original_run_id,omitempty"`
	State         string  `json:"state"`
	Action        string  `json:"action"`
	TrackIDs      []int64 `json:"track_ids,omitempty"`
}

// CancelPending is called with the owning run locked. The second row lock
// serializes with River claiming this job. Never send cancellation signals to
// a running worker, especially while it is saving a network response.
func CancelPending(ctx context.Context, tx pgx.Tx, client *river.Client[pgx.Tx], kind, state string, runID int64, jobID *int64) error {
	var queue string
	switch state {
	case "queued":
		queue = "fetch"
	case "processing":
		queue = "parse"
	default:
		return fmt.Errorf("%s run %d is %s, expected a pending run", kind, runID, state)
	}
	if jobID == nil {
		return errors.New("run has no linked queue job")
	}
	var riverState string
	err := tx.QueryRow(ctx, `SELECT state::text FROM river_job
      WHERE id=$1 AND kind=$2 AND queue=$3 AND args->>'run_id'=$4::bigint::text FOR UPDATE`,
		*jobID, kind+"_"+queue, queue, runID).Scan(&riverState)
	if errors.Is(err, pgx.ErrNoRows) {
		return errors.New("linked queue job is missing or belongs to a different run")
	}
	if err != nil {
		return err
	}
	switch riverState {
	case "available", "scheduled", "retryable", "pending":
	default:
		return fmt.Errorf("cannot cancel %s job %d in state %s", kind, *jobID, riverState)
	}
	row, err := client.JobCancelTx(ctx, tx, *jobID)
	if err != nil {
		return err
	}
	if row.State != "cancelled" {
		return fmt.Errorf("queue job %d did not transition to cancelled", *jobID)
	}
	return nil
}
