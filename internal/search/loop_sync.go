package search

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"findaso/internal/catalog"
)

type LoopSync struct {
	Pages   int  `json:"pages"`
	Scanned int  `json:"scanned"`
	Done    bool `json:"done"`
}

// Each page commits its links with its keyset position. Interrupted or
// overlapping scans therefore never require resetting a high-water mark.
func SyncLoop(ctx context.Context, p *pgxpool.Pool, pages int) (LoopSync, error) {
	if pages < 1 || pages > 1000 {
		return LoopSync{}, errors.New("expected --pages 1..1000")
	}
	var report LoopSync
	for i := 0; i < pages && !report.Done; i++ {
		var scanned int
		var done bool
		err := writeLoopPage(ctx, p, func(tx pgx.Tx) error {
			var err error
			scanned, done, err = syncLoopPage(ctx, tx, 500)
			return err
		})
		if err != nil {
			return report, err
		}
		report.Pages++
		report.Scanned += scanned
		report.Done = done
	}
	return report, nil
}

func syncLoopPage(ctx context.Context, tx pgx.Tx, size int) (int, bool, error) {
	var kind string
	var after, track, ceiling int64
	err := tx.QueryRow(ctx, `SELECT kind,after_id,after_track,coalesce(ceiling,CASE kind
       WHEN 'apps' THEN (SELECT max(attempt_id) FROM app_observations)
       WHEN 'search' THEN (SELECT max(id) FROM search_runs)
       ELSE (SELECT max(request_id) FROM app_subtitles) END,0)
       FROM loop_backfill WHERE NOT done ORDER BY kind LIMIT 1 FOR UPDATE`).Scan(&kind, &after, &track, &ceiling)
	if errors.Is(err, pgx.ErrNoRows) {
		// A concurrent synchronizer could have finished the row on which
		// this SELECT waited. Confirm readiness with a fresh statement.
		var done bool
		err = tx.QueryRow(ctx, "SELECT NOT EXISTS(SELECT FROM loop_backfill WHERE NOT done)").Scan(&done)
		return 0, done, err
	}
	if err != nil {
		return 0, false, err
	}
	var n int
	switch kind {
	case "apps":
		after, track, n, err = catalog.BackfillLoopApps(ctx, tx, after, track, ceiling, size)
	case "subtitles":
		after, n, err = catalog.BackfillLoopSubtitles(ctx, tx, after, ceiling, size)
	case "search":
		start := after
		err = tx.QueryRow(ctx, `WITH page AS MATERIALIZED (
            SELECT id FROM search_runs WHERE id>$1 AND id<=$2 ORDER BY id LIMIT $3
        ), saved AS (
            INSERT INTO loop_search_inputs
            SELECT e.run_id,e.valid,e.country,e.locale,1,e.term,e.keyword_key,
                e.attempt_id,e.observed_at,e.result_count,e.blocked_until
            FROM page JOIN loop_search_events e ON e.run_id=page.id JOIN loop_markets m USING(country,locale) ON CONFLICT DO NOTHING
        ) SELECT coalesce(max(id),$1),count(*) FROM page`, start, ceiling, size).Scan(&after, &n)
		if err == nil {
			err = catalog.BackfillLoopRanks(ctx, tx, start, after)
		}
	}
	if err != nil {
		return 0, false, err
	}
	_, err = tx.Exec(ctx, `UPDATE loop_backfill SET after_id=$2,after_track=$3,ceiling=$4,done=$5 WHERE kind=$1`, kind, after, track, ceiling, n < size)
	if err != nil {
		return 0, false, err
	}
	var done bool
	err = tx.QueryRow(ctx, "SELECT NOT EXISTS(SELECT FROM loop_backfill WHERE NOT done)").Scan(&done)
	return n, done, err
}
