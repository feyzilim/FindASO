package search

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"findaso/internal/apple"
	"findaso/internal/archive"
	"findaso/internal/jobs"
)

type LoopTarget struct {
	Mode    string `json:"mode"`
	Country string `json:"country,omitempty"`
	Locale  string `json:"locale,omitempty"`
}

type LoopSetting struct {
	Enabled   bool       `json:"enabled"`
	Target    LoopTarget `json:"target"`
	UpdatedAt time.Time  `json:"updated_at"`
}

var ErrLoopTarget = errors.New("invalid discovery target")

func (t LoopTarget) resolve() (LoopTarget, error) {
	switch t.Mode {
	case "all":
		if t.Country == "" && t.Locale == "" {
			return t, nil
		}
	case "market":
		if t.Country != "" && t.Locale != "" {
			q, err := loopMarket(t.Country, t.Locale)
			if err == nil {
				t.Country, t.Locale = q.Country, q.Locale
				return t, nil
			}
		}
	}
	return LoopTarget{}, ErrLoopTarget
}

// Existing CLI and API switches pause or resume the saved target.
func SetLoop(ctx context.Context, p *pgxpool.Pool, enabled bool) (LoopSetting, error) {
	return ConfigureLoop(ctx, p, enabled, nil)
}

// The same row is read FOR SHARE during admission and each physical
// reservation. An already granted HTTP request can finish and be archived.
func ConfigureLoop(ctx context.Context, p jobs.CommandDB, enabled bool, target *LoopTarget) (LoopSetting, error) {
	var out LoopSetting
	if target != nil {
		resolved, err := target.resolve()
		if err != nil {
			return out, err
		}
		target = &resolved
	}
	err := pgx.BeginFunc(ctx, p, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT enabled,coalesce(target_country,''),coalesce(target_locale,''),updated_at
            FROM loop_settings FOR UPDATE`).Scan(&out.Enabled, &out.Target.Country, &out.Target.Locale, &out.UpdatedAt); err != nil {
			return err
		}
		var managed bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM discoveries WHERE state IN ('running','waiting'))").Scan(&managed); err != nil {
			return err
		}
		if managed {
			return ErrDiscoveryStale
		}
		out.Target.Mode = "all"
		if out.Target.Country != "" {
			out.Target.Mode = "market"
		}
		if enabled != out.Enabled || (target != nil && *target != out.Target) {
			out.Enabled = enabled
			if target != nil {
				out.Target = *target
			}
			if err := tx.QueryRow(ctx, `UPDATE loop_settings SET enabled=$1,target_country=nullif($2,''),
                target_locale=nullif($3,''),updated_at=clock_timestamp() RETURNING updated_at`,
				enabled, out.Target.Country, out.Target.Locale).Scan(&out.UpdatedAt); err != nil {
				return err
			}
		}
		return jobs.SyncLoop(ctx, tx)
	})
	return out, err
}

var errLoopDisk = errors.New("global discovery paused: check PostgreSQL disk report and free space")

// Recheck before each new unit of work, even in a multi-page CLI command.
// Toggling the loop, reading progress and archiving receipts stay available.
func writeLoopPage(ctx context.Context, p *pgxpool.Pool, fn func(pgx.Tx) error) error {
	path := os.Getenv("FINDASO_DISK_REPORT")
	if path == "" {
		return pgx.BeginFunc(ctx, p, fn)
	}
	// A connection or row lock can outlive the disk report. Never advance
	// the cursor when the report goes stale while this page is waiting.
	return pgx.BeginFunc(ctx, p, func(tx pgx.Tx) error {
		if _, err := archive.FreeMiB(path); err != nil {
			return errLoopDisk
		}
		if err := fn(tx); err != nil {
			return err
		}
		if _, err := archive.FreeMiB(path); err != nil {
			return errLoopDisk
		}
		return nil
	})
}

// Keep local CPU work away from the scheduler for watches and manual jobs.
// Only ordinary River jobs perform network work. There is one producer on
// this server, and the DB serializes overlapping starts during a restart.
func (s *Service) runLoop(ctx context.Context, done chan struct{}) {
	defer close(done)
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.discoveryWake:
			timer.Reset(0)
		case <-timer.C:
			tick, cancel := context.WithTimeout(ctx, 30*time.Second)
			busy, err := s.loopTick(tick)
			cancel()
			if err != nil && ctx.Err() == nil {
				slog.Error("loop schedule", "error", err)
			}
			delay := 5 * time.Second
			if busy && err == nil {
				delay = time.Second
			}
			timer.Reset(delay)
		}
	}
}

func (s *Service) loopTick(ctx context.Context) (bool, error) {
	busy, err := s.runLoopWork(ctx)
	if errors.Is(err, errLoopDisk) {
		// Leave the switch and committed cursors intact. Retry on the idle timer.
		return false, nil
	}
	return busy, err
}

func (s *Service) runLoopWork(ctx context.Context) (bool, error) {
	var enabled, synced bool
	if err := s.pool.QueryRow(ctx, `SELECT enabled,NOT EXISTS(SELECT FROM loop_backfill WHERE NOT done)
        FROM loop_settings`).Scan(&enabled, &synced); err != nil || !enabled {
		return false, err
	}
	if !synced {
		err := writeLoopPage(ctx, s.pool, func(tx pgx.Tx) error {
			if err := tx.QueryRow(ctx, "SELECT enabled FROM loop_settings FOR SHARE").Scan(&enabled); err != nil || !enabled {
				return err
			}
			_, _, err := syncLoopPage(ctx, tx, 500)
			return err
		})
		return true, err
	}
	var managed bool
	if err := s.pool.QueryRow(ctx, "SELECT EXISTS(SELECT FROM discoveries WHERE state IN ('running','waiting'))").Scan(&managed); err != nil {
		return false, err
	}
	if managed {
		return s.rotate(ctx)
	}
	details := false
	if _, ok := s.apple.(productFetcher); ok && s.Catalog != nil {
		var err error
		details, err = s.prepareDetails(ctx)
		if err != nil {
			return false, err
		}
	}
	// Admit at most one more request per tick, even during a long cooldown.
	busy, err := s.dispatchLoop(ctx)
	if err != nil {
		return false, err
	}
	work, err := s.prepareLoop(ctx)
	return details || busy || work, err
}

// Metadata and subtitle intake continue independently of a running round.
// A legacy round waiting for details can resume on the first tick.
// Do not rebuild the generation index while a window is draining. Once
// the last pending job settles, reconcile the whole page with one snapshot.
const nextLoopMarket = `SELECT m.country,m.locale
    FROM loop_markets m JOIN loop_active_markets a USING(country,locale) LEFT JOIN loop_rounds r ON r.country=m.country AND r.locale=m.locale AND r.completed_at IS NULL
    WHERE NOT EXISTS(SELECT FROM discoveries d LEFT JOIN discovery_markets f ON f.discovery_id=d.id AND f.ordinal=d.focus
 WHERE d.state IN ('running','waiting') AND (d.track_id IS NOT NULL OR (f.country,f.locale) IS DISTINCT FROM (m.country,m.locale))) AND ((r.id IS NULL AND (` + loopIncoming + `))
       OR (r.id IS NOT NULL AND (r.wait_reason IN ('','recheck','details') OR EXISTS (
            SELECT FROM loop_candidates c JOIN search_runs s ON s.id=c.run_id
            WHERE c.round_id=r.id AND c.state='shared' AND s.state='cancelled'
              AND s.error_message='superseded by loop evidence'
        ) OR NOT EXISTS (
            SELECT FROM loop_candidates c LEFT JOIN search_runs s ON s.id=c.run_id
            WHERE c.round_id=r.id AND c.state IN ('ready','shared')
              AND (c.state='ready' OR s.state IN ('queued','processing')))))
    ) ORDER BY r.updated_at NULLS FIRST,m.country,m.locale LIMIT 1`

func (s *Service) prepareLoop(ctx context.Context) (bool, error) {
	var q apple.Query
	err := s.pool.QueryRow(ctx, nextLoopMarket).Scan(&q.Country, &q.Locale)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var id int64
	err = writeLoopPage(ctx, s.pool, func(tx pgx.Tx) error {
		if err := checkLoopMarket(ctx, tx, q.Country, q.Locale); err != nil {
			if errors.Is(err, errLoopPaused) {
				return nil
			}
			return err
		}
		var err error
		id, err = openLoop(ctx, tx, q)
		return err
	})
	if err != nil || id == 0 {
		return false, err
	}
	var session loopSession
	// Bound both memory and work. Only one market's generator lives at a
	// time. Do not hold the switch lock while loading a large vocabulary.
	for range 5 {
		var stop bool
		err = writeLoopPage(ctx, s.pool, func(tx pgx.Tx) error {
			var err error
			stop, err = session.step(ctx, tx, id, 100)
			if err != nil {
				return err
			}
			return checkLoopMarket(ctx, tx, q.Country, q.Locale)
		})
		if errors.Is(err, errLoopPaused) {
			return false, nil
		}
		if err != nil || stop {
			return true, err
		}
	}
	return true, nil
}

var errLoopPaused = errors.New("global discovery paused")

func checkLoopMarket(ctx context.Context, tx pgx.Tx, country, locale string) error {
	var enabled bool
	if err := tx.QueryRow(ctx, `SELECT enabled AND (target_country IS NULL OR (target_country,target_locale)=($1,$2))
        FROM loop_settings FOR SHARE`, country, locale).Scan(&enabled); err != nil {
		return err
	}
	if !enabled {
		return errLoopPaused
	}
	return nil
}

const loopCovered = `SELECT coalesce((SELECT result_count>0 OR blocked_until>statement_timestamp()
    FROM loop_search_inputs WHERE country=$1 AND locale=$2 AND keyword_key=$3 AND valid
    ORDER BY observed_at DESC,attempt_id DESC LIMIT 1),false)`

// Prime each eligible kind before adding extra jobs of the same kind.
// Physical grants choose again because work can join, expire or be delayed.
const nextLoopWork = `WITH waiting AS MATERIALIZED (
    SELECT w.country,j.kind,w.retry_at IS NULL OR w.retry_at<=statement_timestamp() AS due
    FROM loop_active_waiting w JOIN river_job j ON j.id=w.job_id
)
SELECT o.country,o.locale,o.phase
FROM loop_kind_order o JOIN loop_active_markets a USING(country,locale)
WHERE NOT EXISTS(SELECT FROM discoveries d WHERE d.state IN ('running','waiting') AND (d.track_id IS NOT NULL OR o.phase='search' OR NOT EXISTS (
 SELECT FROM discovery_markets m WHERE m.discovery_id=d.id AND m.country=o.country AND m.locale=o.locale
 AND (m.ordinal=d.focus OR m.turn>1))))
 AND (SELECT count(*)<8 AND count(*) FILTER(WHERE due)<4 FROM waiting)
  AND NOT EXISTS(SELECT FROM waiting w WHERE w.country=o.country AND w.kind=o.kind AND w.due)
  AND CASE WHEN o.phase='search' THEN EXISTS(
        SELECT FROM loop_rounds r WHERE r.country=o.country AND r.locale=o.locale
          AND r.completed_at IS NULL AND r.phase='generate' AND r.wait_reason<>'recheck'
          AND EXISTS(SELECT FROM loop_candidates c WHERE c.round_id=r.id AND c.state='ready')
      ) ELSE EXISTS(
        SELECT FROM loop_detail_tasks d WHERE d.country=o.country AND d.locale=o.locale
          AND d.phase IN ('lookup','subtitle') AND d.phase=o.phase AND d.due_at<=now()
      ) END
ORDER BY EXISTS(SELECT FROM waiting w WHERE w.kind=o.kind AND w.due),
         o.preference,o.country_slot,o.country,o.slot,o.locale LIMIT 1`

const nextLoopCandidate = `SELECT r.id,c.id,c.term,c.keyword_key,CASE WHEN c.depth>1 THEN c.origin->'words' END
FROM loop_rounds r JOIN loop_candidates c ON c.round_id=r.id
WHERE r.country=$1 AND r.locale=$2 AND r.completed_at IS NULL AND r.phase='generate' AND r.wait_reason<>'recheck'
  AND c.state='ready' ORDER BY c.depth,c.id LIMIT 1 FOR UPDATE OF r SKIP LOCKED`

func (s *Service) dispatchLoop(ctx context.Context) (bool, error) {
	var busy bool
	err := writeLoopPage(ctx, s.pool, func(tx pgx.Tx) error {
		var enabled bool
		if err := tx.QueryRow(ctx, "SELECT enabled AND pg_try_advisory_xact_lock(651239903) FROM loop_settings FOR SHARE").Scan(&enabled); err != nil || !enabled {
			return err
		}
		var r loopRound
		var id int64
		var term, key string
		var words []string
		var kind string
		err := tx.QueryRow(ctx, nextLoopWork).Scan(&r.country, &r.locale, &kind)
		if errors.Is(err, pgx.ErrNoRows) {
			return tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM loop_active_waiting)").Scan(&busy)
		}
		if err != nil {
			return err
		}
		busy = true
		if kind != "search" {
			if err = s.dispatchDetails(ctx, tx, r.country, r.locale, kind); err != nil {
				return err
			}
			return checkLoopMarket(ctx, tx, r.country, r.locale)
		}
		err = tx.QueryRow(ctx, nextLoopCandidate, r.country, r.locale).Scan(&r.id, &id, &term, &key, &words)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		q, err := (apple.Query{Term: term, Country: r.country, Locale: r.locale}).Resolve()
		if errors.Is(err, apple.ErrShortKeyword) {
			// Pages saved by older versions must not block the next depth.
			_, err = tx.Exec(ctx, `UPDATE loop_candidates w SET state='deferred'
				WHERE round_id=$1 AND state='ready' AND (id=$2 OR NOT (`+searchableWatchTerm+`))`, r.id, id)
			return err
		}
		if err != nil {
			return err
		}
		blocked, err := loopBlocked(ctx, tx, q, words)
		if err != nil {
			return err
		}
		if blocked {
			// A shorter zero arrived while this page was draining. Wake
			// generation to refresh blocks before offering any more of it.
			// Keep the candidate ready until the generator confirms the
			// zero. A newer positive might arrive before that transaction.
			if _, err = tx.Exec(ctx, `UPDATE loop_rounds SET wait_reason='recheck' WHERE id=$1`, r.id); err != nil {
				return err
			}
			return checkLoopMarket(ctx, tx, r.country, r.locale)
		}
		if _, err = insertWatch(ctx, tx, q, q.Locale); err != nil {
			return err
		}
		var watch int64
		var at time.Time
		err = tx.QueryRow(ctx, `SELECT id,clock_timestamp() FROM search_watches
            WHERE country=$1 AND locale=$2 AND keyword_key=$3 AND alias_of IS NULL FOR UPDATE`,
			r.country, r.locale, key).Scan(&watch, &at)
		if err != nil {
			return err
		}
		var covered bool
		if err = tx.QueryRow(ctx, loopCovered, r.country, r.locale, key).Scan(&covered); err != nil {
			return err
		}
		if covered {
			if err = r.reconcile(ctx, tx, false); err != nil {
				return err
			}
			return checkLoopMarket(ctx, tx, r.country, r.locale)
		}
		t, err := s.enqueueSearch(ctx, tx, watch, at, q.Locale, q.Language, false, jobs.DiscoveryPriority, true)
		if err != nil {
			return err
		}
		// Shared is the pending state. Owner distinguishes an exclusive
		// loop job from a watch, a manual search or an app discovery.
		_, err = tx.Exec(ctx, `UPDATE loop_candidates SET state='shared',run_id=$2,
            owner=CASE WHEN EXISTS(SELECT FROM loop_requests WHERE search_id=$2 AND shared_at IS NULL)
                THEN 'loop' ELSE 'shared' END
            WHERE id=$1`, id, t.RunID)
		if err != nil {
			return err
		}
		return checkLoopMarket(ctx, tx, r.country, r.locale)
	})
	if errors.Is(err, errLoopPaused) {
		return false, nil
	}
	return busy, err
}

// Reuse the generator's script boundaries and spelling rules. Query only
// the actual proper contiguous spans (at most 464, even for dense scripts).
func loopBlocked(ctx context.Context, tx pgx.Tx, q apple.Query, words []string) (bool, error) {
	if len(words) < 2 {
		return false, nil
	}
	var g LoopGenerator
	ids := make([]int, len(words))
	for i, w := range words {
		r, _ := utf8.DecodeRuneInString(w)
		ids[i] = i
		g.vocab = append(g.vocab, loopWord{key: apple.KeywordKey(w), dense: loopScript(r, q.Locale) != 0})
	}
	var keys []string
	for start := range ids {
		for end := start + 1; end <= len(ids); end++ {
			if end-start < len(ids) {
				keys = append(keys, g.render(ids[start:end], false))
			}
		}
	}
	var blocked bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(
        SELECT FROM unnest($3::text[]) AS k(key)
        CROSS JOIN LATERAL (
            SELECT blocked_until FROM loop_search_inputs
            WHERE country=$1 AND locale=$2 AND keyword_key=k.key AND valid
            ORDER BY observed_at DESC,attempt_id DESC LIMIT 1
        ) v WHERE v.blocked_until>statement_timestamp()
    )`, q.Country, q.Locale, keys).Scan(&blocked)
	return blocked, err
}
