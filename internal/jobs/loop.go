package jobs

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// FetchOwner refers to the durable request, not its replaceable River job.
// The unexported field permits only the three static SQL identifiers below.
type FetchOwner struct{ column string }

var (
	SearchOwner   = FetchOwner{"search_id"}
	LookupOwner   = FetchOwner{"lookup_id"}
	SubtitleOwner = FetchOwner{"subtitle_id"}
)

// MarkLoop is only called in the transaction that created a new request.
func (o FetchOwner) MarkLoop(ctx context.Context, tx pgx.Tx, id int64) error {
	_, err := tx.Exec(ctx, "INSERT INTO loop_requests("+o.column+") VALUES($1)", id)
	return err
}

// A join is permanent, including when the worker is waiting to retry.
// Lock the marker, never a Lookup run while already holding its targets.
func (o FetchOwner) Share(ctx context.Context, tx pgx.Tx, ids ...int64) error {
	if len(ids) == 0 {
		return nil
	}
	tag, err := tx.Exec(ctx, `UPDATE loop_requests SET shared_at=clock_timestamp()
        WHERE `+o.column+`=ANY($1::bigint[]) AND shared_at IS NULL`, ids)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	return SyncLoop(ctx, tx)
}

func (o FetchOwner) LoopOnly(ctx context.Context, tx pgx.Tx, id int64) (bool, error) {
	var only bool
	err := tx.QueryRow(ctx, "SELECT shared_at IS NULL FROM loop_requests WHERE "+o.column+"=$1 FOR UPDATE", id).Scan(&only)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return only, err
}

func SplitDiscoveryLookup(ctx context.Context, tx pgx.Tx, old, next int64, ids []int64) error {
	// Preserve global ownership on both batches. Move single-app ownership
	// together with the saved cursor so resuming cannot admit an unrelated ID.
	_, err := tx.Exec(ctx, `WITH moved AS (
 UPDATE discovery_details o SET request_id=$2 FROM discoveries d
 WHERE o.discovery_id=d.id AND o.kind='lookup_fetch' AND o.request_id=$1 AND d.track_id=ANY($3::bigint[])
 RETURNING o.discovery_id), cursors AS (
 UPDATE discovery_markets SET lookup_id=$2 WHERE lookup_id=$1 AND discovery_id IN (SELECT discovery_id FROM moved))
 INSERT INTO discovery_details SELECT d.id,'lookup_fetch',$2 FROM discoveries d JOIN discovery_details o ON o.discovery_id=d.id
 WHERE o.kind='lookup_fetch' AND o.request_id=$1 AND d.track_id IS NULL ON CONFLICT DO NOTHING`, old, next, ids)
	return err
}

// Park unclaimed jobs without polling each one for the duration of a pause.
// The scheduler also repairs a transition missed while River held a row
// lock (e.g. an in-flight retry). Never change retry timestamps or touch
// processing jobs. A shared owner wakes the fetch even with the loop off.
func SyncLoop(ctx context.Context, tx pgx.Tx) error {
	if _, err := tx.Exec(ctx, "SELECT singleton FROM loop_settings FOR SHARE"); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `WITH changes AS (
        SELECT j.id, (m.country IS NOT NULL OR w.shared_at IS NOT NULL) AS resume
        FROM loop_fetch_jobs w JOIN river_job j ON j.id=w.job_id AND j.queue='fetch'
        LEFT JOIN loop_active_waiting m ON w.job_id=m.job_id
        WHERE (j.state='pending' AND (m.country IS NOT NULL OR w.shared_at IS NOT NULL))
           OR (j.state IN ('available','retryable','scheduled') AND m.country IS NULL AND w.shared_at IS NULL)
        FOR UPDATE OF j SKIP LOCKED
    )
    UPDATE river_job j SET state=CASE WHEN NOT c.resume THEN 'pending'::river_job_state
        WHEN j.scheduled_at>statement_timestamp() THEN 'scheduled'::river_job_state
        ELSE 'available'::river_job_state END
    FROM changes c WHERE c.id=j.id`)
	return err
}
