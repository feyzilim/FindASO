package search

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type LoopStatus struct {
	*LoopMetrics
	Target            LoopTarget       `json:"target"`
	InScope           bool             `json:"in_scope"`
	NeedsSeed         bool             `json:"needs_seed"`
	PendingFirst10    int64            `json:"pending_first10"`
	PendingBackground int64            `json:"pending_background"`
	PendingGroups     int64            `json:"pending_groups"`
	OldestPending     *time.Time       `json:"oldest_pending_at,omitempty"`
	MissingLookups    int64            `json:"missing_lookups"`
	MissingSubtitles  int64            `json:"missing_subtitles"`
	Country           string           `json:"country"`
	Locale            string           `json:"locale"`
	Enabled           bool             `json:"enabled"`
	Synced            bool             `json:"synced"`
	Round             int64            `json:"round"`
	Generation        int64            `json:"generation"`
	Phase             string           `json:"phase"`
	Wait              string           `json:"wait_reason,omitempty"`
	Depth             int              `json:"word_count"`
	Revision          int64            `json:"revision"`
	Inspected         int64            `json:"inspected"`
	Incoming          bool             `json:"incoming"`
	Counts            map[string]int64 `json:"counts"`
	Items             []LoopItem       `json:"items,omitempty"`
	After             int64            `json:"next_after,omitempty"`
}

type LoopItem struct {
	ID         int64         `json:"id"`
	Term       string        `json:"term"`
	State      string        `json:"state"`
	Owner      string        `json:"owner"`
	Run        *int64        `json:"run_id,omitempty"`
	Until      *time.Time    `json:"retry_at,omitempty"`
	Historical bool          `json:"historical"`
	Candidate  LoopCandidate `json:"candidate"`
}

const loopPageSQL = `SELECT id,term,state,
    CASE WHEN state='shared' AND owner='loop' AND (
        SELECT shared_at FROM loop_requests WHERE search_id=run_id
    ) IS NOT NULL THEN 'shared' ELSE owner END,run_id,retry_at,historical,origin FROM loop_candidates
    WHERE round_id=$1 AND id>$2 ORDER BY id LIMIT $3`

func ReadLoop(ctx context.Context, p *pgxpool.Pool, country, locale string, after int64, limit int) (LoopStatus, error) {
	return readLoop(ctx, p, country, locale, after, limit, true)
}

func readLoop(ctx context.Context, p *pgxpool.Pool, country, locale string, after int64, limit int, metrics bool) (LoopStatus, error) {
	var out LoopStatus
	if after < 0 || limit < 0 || limit > 100 {
		return out, errors.New("expected nonnegative --after and --limit 0..100")
	}
	q, err := loopMarket(country, locale)
	if err != nil {
		return out, err
	}
	out.Country, out.Locale = q.Country, q.Locale
	out.Counts = map[string]int64{}
	err = pgx.BeginTxFunc(ctx, p, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		if err := out.summary(ctx, tx); err != nil {
			return err
		}
		if metrics {
			if err := out.readMetrics(ctx, p, tx); err != nil {
				return err
			}
		}
		if out.Round == 0 {
			return nil
		}
		rows, err := tx.Query(ctx, `SELECT state,count(*) FROM loop_candidates WHERE round_id=$1 GROUP BY state`, out.Round)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var state string
			var n int64
			if err = rows.Scan(&state, &n); err != nil {
				return err
			}
			out.Counts[state] = n
		}
		if err = rows.Err(); err != nil || limit == 0 {
			return err
		}
		items, err := tx.Query(ctx, loopPageSQL, out.Round, after, limit+1)
		if err != nil {
			return err
		}
		defer items.Close()
		for items.Next() {
			var a LoopItem
			if err = items.Scan(&a.ID, &a.Term, &a.State, &a.Owner, &a.Run, &a.Until, &a.Historical, &a.Candidate); err != nil {
				return err
			}
			if len(out.Items) == limit {
				out.After = out.Items[limit-1].ID
				break
			}
			a.Candidate.Zero = a.State == "zero"
			out.Items = append(out.Items, a)
		}
		return items.Err()
	})
	return out, err
}

func (out *LoopStatus) summary(ctx context.Context, tx pgx.Tx) error {
	err := tx.QueryRow(ctx, `SELECT s.enabled,coalesce(s.target_country,''),coalesce(s.target_locale,''),
           NOT EXISTS(SELECT FROM loop_backfill WHERE NOT done),
           `+loopIncoming+`
           FROM loop_settings s CROSS JOIN loop_markets m WHERE m.country=$1 AND m.locale=$2`, out.Country, out.Locale).
		Scan(&out.Enabled, &out.Target.Country, &out.Target.Locale, &out.Synced, &out.Incoming)
	if err != nil {
		return err
	}
	out.Target.Mode = "all"
	if out.Target.Country != "" {
		out.Target.Mode = "market"
	}
	out.InScope = out.Target.Mode == "all" || (out.Country == out.Target.Country && out.Locale == out.Target.Locale)
	// Empty searches can open history-only rounds. Look for actual app
	// sources, including those waiting for detail processing, instead.
	if out.Synced && out.InScope && out.Target.Mode == "market" {
		err = tx.QueryRow(ctx, `SELECT NOT EXISTS (SELECT FROM catalog_loop_inputs
            WHERE country=$1 AND locale=$2 AND kind IN ('rank','app'))
            AND NOT EXISTS(SELECT FROM loop_detail_events WHERE country=$1 AND locale=$2 AND run_id IS NOT NULL AND released_at IS NULL)
            AND NOT EXISTS(SELECT FROM loop_ready_sources WHERE country=$1 AND locale=$2)`, out.Country, out.Locale).Scan(&out.NeedsSeed)
		if err != nil {
			return err
		}
	}
	err = tx.QueryRow(ctx, `SELECT count(*) FILTER(WHERE phase<>'done' AND priority),
            count(*) FILTER(WHERE phase<>'done' AND NOT priority),min(since) FILTER(WHERE phase<>'done'),
            count(*) FILTER(WHERE phase='done' AND lookup_missing),count(*) FILTER(WHERE phase='done' AND subtitle_missing),
            (SELECT count(*) FROM loop_detail_events WHERE country=$1 AND locale=$2 AND run_id IS NOT NULL AND released_at IS NULL)
            FROM loop_detail_tasks WHERE country=$1 AND locale=$2`, out.Country, out.Locale).Scan(&out.PendingFirst10, &out.PendingBackground, &out.OldestPending, &out.MissingLookups, &out.MissingSubtitles, &out.PendingGroups)
	if err != nil {
		return err
	}
	err = tx.QueryRow(ctx, `SELECT id,generation,phase,wait_reason,depth,revision,inspected
           FROM loop_rounds WHERE country=$1 AND locale=$2 ORDER BY generation DESC LIMIT 1`, out.Country, out.Locale).
		Scan(&out.Round, &out.Generation, &out.Phase, &out.Wait, &out.Depth, &out.Revision, &out.Inspected)
	if errors.Is(err, pgx.ErrNoRows) {
		out.Phase = "idle"
		return nil
	}
	if err != nil {
		return err
	}
	if out.Wait == "details" {
		out.Wait = ""
	}

	return nil
}
