package jobs

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// Lower River priority numbers run first. The same fetch worker and Apple
// reservation gate serve all three classes, including automatic retries.
const (
	SearchPriority    = 1
	LookupPriority    = 2
	DiscoveryPriority = 4
)

func PromoteSearch(ctx context.Context, tx pgx.Tx, runID int64) error {
	if err := SearchOwner.Share(ctx, tx, runID); err != nil {
		return err
	}
	return promoteFetch(ctx, tx, "search_runs", "search_fetch", []int64{runID}, SearchPriority)
}

func PromoteLookups(ctx context.Context, tx pgx.Tx, runIDs []int64) error {
	if err := LookupOwner.Share(ctx, tx, runIDs...); err != nil {
		return err
	}
	return promoteFetch(ctx, tx, "lookup_runs", "lookup_fetch", runIDs, LookupPriority)
}

// A user or a calendar can join an existing discovery job. Change only its
// priority, preserving the run, scheduled backoff and attempt history. Skip
// rows already claimed by River or locked for cancellation (which may also
// be waiting for the caller's target lock). Table names are constants above.
func promoteFetch(ctx context.Context, tx pgx.Tx, table, kind string, runIDs []int64, priority int) error {
	_, err := tx.Exec(ctx, `WITH waiting AS (
		SELECT j.id FROM `+table+` r JOIN river_job j ON j.id=r.job_id
		WHERE r.id=ANY($1::bigint[]) AND r.state='queued'
			AND j.kind=$2 AND j.queue='fetch' AND j.args->>'run_id'=r.id::text
			AND j.priority=$3 AND j.state IN ('available','pending','scheduled','retryable')
		FOR UPDATE OF j SKIP LOCKED
	)
	UPDATE river_job j SET priority=$4 FROM waiting w WHERE w.id=j.id`,
		runIDs, kind, DiscoveryPriority, priority)
	return err
}
