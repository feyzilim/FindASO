package apple

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// The budget is shared by all workers and includes physical retries.
const (
	RequestsPerMinute = 20
	RequestInterval   = time.Minute / RequestsPerMinute
)

// Reserve locks the shared gate only while the attempt is being recorded.
// Time is measured by PostgreSQL, so restarts don't reset the budget.
func Reserve(ctx context.Context, tx pgx.Tx) (time.Duration, error) {
	return reserve(ctx, tx, "", "", "")
}

// ErrYield releases the single fetch worker for another ready job.
// It is a River snooze, never a failed attempt or an HTTP retry.
var ErrYield = errors.New("another fetch has priority")

// Pin the switch until the physical permit commits. A matching market alone
// is insufficient when two different apps share that market.
func ReserveLoopJob(ctx context.Context, tx pgx.Tx, table string, id int64, country, locale, kind string) (time.Duration, error) {
	switch table {
	case "search_runs", "lookup_runs", "subtitle_requests":
	default:
		return 0, ErrYield
	}
	if _, err := tx.Exec(ctx, "SELECT singleton FROM loop_settings FOR SHARE"); err != nil {
		return 0, err
	}
	var ok bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM "+table+" r JOIN loop_active_waiting w ON w.job_id=r.job_id WHERE r.id=$1)", id).Scan(&ok); err != nil {
		return 0, err
	}
	if !ok {
		return 15 * time.Second, nil
	}
	// loop_active_waiting has already required the enabled, exact target
	// beneath the same shared lock. Only the physical quota remains.
	return reserve(ctx, tx, country, locale, kind)
}

func ReserveLoop(ctx context.Context, tx pgx.Tx, country, locale, kind string) (time.Duration, error) {
	var enabled bool
	if err := tx.QueryRow(ctx, `SELECT enabled AND (target_country IS NULL OR (target_country,target_locale)=($1,$2))
        FROM loop_settings FOR SHARE`, country, locale).Scan(&enabled); err != nil {
		return 0, err
	}
	if !enabled {
		return 15 * time.Second, nil
	}
	return reserve(ctx, tx, country, locale, kind)
}

func reserve(ctx context.Context, tx pgx.Tx, country, locale, kind string) (time.Duration, error) {
	var remaining float64
	err := tx.QueryRow(ctx, "SELECT extract(epoch FROM next_at-clock_timestamp())::float8 FROM apple_budget WHERE id=1 FOR UPDATE").Scan(&remaining)
	if err != nil {
		return 0, err
	}
	if remaining > 0 {
		return time.Duration(remaining*float64(time.Second)) + time.Millisecond, nil
	}
	if country != "" {
		// Recheck the selected kind and market under the common quota lock.
		// Only a physical attempt advances the ring, including a retry.
		var turn bool
		err = tx.QueryRow(ctx, `SELECT NOT EXISTS(
            SELECT FROM river_job WHERE queue='fetch' AND state='available' AND priority<4
        ) AND coalesce((
            SELECT (o.country,o.locale,o.kind)=($1,$2,$3) FROM loop_kind_order o
            JOIN loop_active_waiting w USING(country,locale) JOIN river_job j ON j.id=w.job_id
            WHERE j.kind=o.kind AND (w.retry_at IS NULL OR w.retry_at<=statement_timestamp())
              AND (j.state IN ('available','running') OR
                   (j.state IN ('scheduled','retryable') AND j.scheduled_at<=statement_timestamp()))
            ORDER BY o.preference,o.country_slot,o.country,o.slot,o.locale LIMIT 1
        ),false)`, country, locale, kind).Scan(&turn)
		if err != nil {
			return 0, err
		}
		if !turn {
			return 0, ErrYield
		}
		// The budget lock serializes this counter. A rollback of archive.Begin
		// also rolls back the turn and the budget.
		if _, err = tx.Exec(ctx, `WITH turn AS (SELECT max(last_slot)+1 AS n FROM loop_turns)
            UPDATE loop_turns SET last_slot=n,last_detail=$3<>'search_fetch',
              search_slot=CASE WHEN $3='search_fetch' THEN n ELSE search_slot END,
              lookup_slot=CASE WHEN $3='lookup_fetch' THEN n ELSE lookup_slot END,
              page_slot=CASE WHEN $3='product_subtitle' THEN n ELSE page_slot END
            FROM turn WHERE country=$1 AND locale=$2`, country, locale, kind); err != nil {
			return 0, err
		}
	}
	_, err = tx.Exec(ctx, "UPDATE apple_budget SET next_at=clock_timestamp()+make_interval(secs=>$1) WHERE id=1", RequestInterval.Seconds())
	return 0, err
}

func Cooldown(ctx context.Context, tx pgx.Tx, d time.Duration) error {
	_, err := tx.Exec(ctx, `UPDATE apple_budget SET next_at=greatest(next_at,clock_timestamp()+make_interval(secs=>$1)) WHERE id=1`, d.Seconds())
	return err
}
