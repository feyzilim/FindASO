package search

import (
	"context"
	"errors"
	"findaso/internal/apple"
	"findaso/internal/jobs"
	"github.com/jackc/pgx/v5"
	"time"
)

// A pass is a visit to each storefront. A generator cursor can span many passes.
type discoveryVisit struct {
	id, app, pass, lookup, subtitle int64
	ordinal, count                  int
	country, locale, phase, digest  string
	aiAt                            *time.Time
}

func (s *Service) rotate(ctx context.Context) (bool, error) {
	var busy, global bool
	err := writeLoopPage(ctx, s.pool, func(tx pgx.Tx) error {
		var v discoveryVisit
		var enabled bool
		if err := tx.QueryRow(ctx, "SELECT enabled AND pg_try_advisory_xact_lock(651239903) FROM loop_settings FOR SHARE").Scan(&enabled); err != nil || !enabled {
			return err
		}
		err := tx.QueryRow(ctx, `SELECT d.id,coalesce(d.track_id,0),d.ai_settings_at,m.ordinal,m.country,m.locale,m.pass,m.phase,
  coalesce(m.lookup_id,0),coalesce(m.subtitle_id,0),m.input_key FROM discoveries d JOIN discovery_markets m ON m.discovery_id=d.id
  WHERE d.state IN ('running','waiting') AND m.due_at<=now() ORDER BY m.turn,m.ordinal LIMIT 1 FOR UPDATE OF m`).
			Scan(&v.id, &v.app, &v.aiAt, &v.ordinal, &v.country, &v.locale, &v.pass, &v.phase, &v.lookup, &v.subtitle, &v.digest)
		if errors.Is(err, pgx.ErrNoRows) {
			_, err = tx.Exec(ctx, "UPDATE discoveries SET state='waiting' WHERE state='running'")
			return err
		}
		if err != nil {
			return err
		}
		global = v.app == 0
		if _, err = tx.Exec(ctx, `UPDATE discoveries SET focus=$2,state='running' WHERE id=$1 AND (focus IS DISTINCT FROM $2 OR state<>'running')`, v.id, v.ordinal); err != nil {
			return err
		}
		var pending bool
		err = tx.QueryRow(ctx, `SELECT count(*) FILTER(WHERE h.fresh AND (r.state<>'cancelled' OR EXISTS(SELECT FROM http_attempts a WHERE a.run_id=r.id))),
   coalesce(bool_or(r.state IN ('queued','processing')),false)
   FROM discovery_hits h JOIN search_runs r ON r.id=h.run_id WHERE h.discovery_id=$1 AND h.country=$2 AND h.locale=$3 AND h.pass=$4`,
			v.id, v.country, v.locale, v.pass).Scan(&v.count, &pending)
		if err != nil {
			return err
		}
		busy = true
		if pending {
			var delayed bool
			if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM discovery_hits h JOIN search_runs r ON r.id=h.run_id
 WHERE h.discovery_id=$1 AND h.country=$2 AND h.locale=$3 AND h.pass=$4 AND r.state='queued' AND r.retry_at>now()+interval '5 seconds')`, v.id, v.country, v.locale, v.pass).Scan(&delayed); err != nil {
				return err
			}
			if delayed {
				return v.finish(ctx, tx, "search", 5, false)
			}
			return nil
		}
		if v.count >= 10 {
			global = false
			return v.finish(ctx, tx, "ready", 0, true)
		}
		var delay int
		var phase string
		if global {
			phase, delay, err = s.globalVisit(ctx, tx, &v)
		} else {
			phase, delay, err = s.appVisit(ctx, tx, &v)
		}
		if err != nil {
			return err
		}
		if err = v.finish(ctx, tx, phase, delay, false); err != nil {
			return err
		}
		if !global {
			for kind, id := range map[string]int64{"lookup_fetch": v.lookup, "product_subtitle": v.subtitle} {
				if id > 0 {
					if _, err = tx.Exec(ctx, "INSERT INTO discovery_details VALUES($1,$2,$3) ON CONFLICT DO NOTHING", v.id, kind, id); err != nil {
						return err
					}
				}
			}
		}
		return jobs.SyncLoop(ctx, tx)
	})
	if err != nil || !global {
		return busy, err
	}
	// Bound local preparation exactly as in the legacy loop. Recheck ownership
	// at each transaction boundary so a switch cannot dispatch the old scope.
	if _, ok := s.apple.(productFetcher); ok && s.Catalog != nil {
		if _, err = s.prepareDetails(ctx); err != nil {
			return busy, err
		}
		if _, err = s.dispatchLoop(ctx); err != nil {
			return busy, err
		}
	}
	_, err = s.prepareLoop(ctx)
	return busy, err
}

func (v *discoveryVisit) finish(ctx context.Context, tx pgx.Tx, phase string, delay int, next bool) error {
	inc := 0
	if next {
		v.digest = ""
		inc = 1
	}
	_, err := tx.Exec(ctx, `UPDATE discovery_markets SET phase=$3,due_at=clock_timestamp()+make_interval(secs=>$4),
 turn=turn+CASE WHEN $4>0 OR $5>0 THEN 1 ELSE 0 END,pass=pass+$5,lookup_id=nullif($6::bigint,0),subtitle_id=nullif($7::bigint,0),input_key=$8
 WHERE discovery_id=$1 AND ordinal=$2`, v.id, v.ordinal, phase, delay, inc, v.lookup, v.subtitle, v.digest)
	return err
}

type pooledTerm struct {
	ID           int64
	Term, Source string
	Words        []string
	Priority     int
}

func (v *discoveryVisit) offer(ctx context.Context, tx pgx.Tx, s *Service, t pooledTerm) (bool, error) {
	q, err := (apple.Query{Country: v.country, Locale: v.locale, Term: t.Term}).Resolve()
	if err != nil {
		return false, err
	}
	key := apple.KeywordKey(q.Term)
	var run int64
	var until *time.Time
	err = tx.QueryRow(ctx, `SELECT run_id,blocked_until FROM loop_search_inputs WHERE country=$1 AND locale=$2 AND keyword_key=$3 AND valid
 ORDER BY observed_at DESC,attempt_id DESC LIMIT 1`, v.country, v.locale, key).Scan(&run, &until)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return false, err
	}
	if until != nil && time.Now().After(*until) {
		run = 0
		until = nil
	}
	blocked, err := loopBlocked(ctx, tx, q, t.Words)
	if err != nil {
		return false, err
	}
	if blocked {
		retry := time.Now().Add(time.Hour)
		until = &retry
	}
	fresh := false
	if !blocked && run == 0 {
		watch, e := insertWatch(ctx, tx, q, q.Locale)
		if e != nil {
			return false, e
		}
		if watch == 0 {
			err = tx.QueryRow(ctx, `SELECT id FROM search_watches WHERE country=$1 AND locale=$2 AND keyword_key=$3 AND alias_of IS NULL FOR UPDATE`, v.country, v.locale, key).Scan(&watch)
			if err != nil {
				return false, err
			}
		}
		var at time.Time
		if err = tx.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&at); err != nil {
			return false, err
		}
		ticket, e := s.enqueueSearch(ctx, tx, watch, at, q.Locale, q.Language, false, jobs.DiscoveryPriority, true)
		if e != nil {
			return false, e
		}
		run = ticket.RunID
		fresh = ticket.Source == "queued" && !ticket.Shared
	}
	if blocked {
		_, err = tx.Exec(ctx, `INSERT INTO discovery_seen VALUES($1,$2,$3,$4,$5,NULL)
   ON CONFLICT(discovery_id,country,locale,term_id) DO UPDATE SET retry_at=excluded.retry_at,run_id=NULL`, v.id, v.country, v.locale, t.ID, until)
		return false, err
	}
	// Bind all derivatives to the same receipt in one round trip.
	_, err = tx.Exec(ctx, `WITH hit AS (
 INSERT INTO discovery_hits(discovery_id,run_id,country,locale,pass,source,words,fresh)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT DO NOTHING), app AS (
 INSERT INTO app_discovery_searches(track_id,run_id,reason) SELECT $9,$2,$6 WHERE $9::bigint<>0 ON CONFLICT DO NOTHING), source AS (
 INSERT INTO search_watch_sources SELECT coalesce(w.alias_of,w.id),CASE WHEN $9=0 THEN 'loop' ELSE 'app' END
 FROM search_runs r JOIN search_watches w ON w.id=r.watch_id WHERE r.id=$2 ON CONFLICT DO NOTHING)
 INSERT INTO discovery_seen VALUES($1,$3,$4,$10,$11,$2)
 ON CONFLICT(discovery_id,country,locale,term_id) DO UPDATE SET retry_at=excluded.retry_at,run_id=excluded.run_id`,
		v.id, run, v.country, v.locale, v.pass, t.Source, t.Words, fresh, v.app, t.ID, until)
	return fresh, err
}

// Materialize one localized term once. A later, stronger source can promote it.
const poolInsert = `INSERT INTO discovery_terms(app,locale,keyword_key,term,words,source,priority,source_country,origin)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)
 ON CONFLICT(app,locale,keyword_key) DO UPDATE SET priority=excluded.priority,words=excluded.words,
 source=excluded.source,source_country=excluded.source_country,origin=excluded.origin
 WHERE excluded.priority<discovery_terms.priority`

func (v *discoveryVisit) nextTerm(ctx context.Context, tx pgx.Tx, lo, hi int) (pooledTerm, error) {
	var t pooledTerm
	err := tx.QueryRow(ctx, `SELECT p.id,p.term,p.source,p.words,p.priority FROM discovery_terms p
 WHERE p.app=$1 AND p.locale=$2 AND p.priority BETWEEN $3 AND $4
 AND NOT EXISTS(SELECT FROM discovery_seen x WHERE x.discovery_id=$5 AND x.country=$6 AND x.locale=$2 AND x.term_id=p.id
 AND (x.retry_at IS NULL OR x.retry_at>now()))
 ORDER BY p.priority,p.id LIMIT 1`, v.app, v.locale, lo, hi, v.id, v.country).Scan(&t.ID, &t.Term, &t.Source, &t.Words, &t.Priority)
	if errors.Is(err, pgx.ErrNoRows) {
		return t, nil
	}
	return t, err
}

func (s *Service) globalVisit(ctx context.Context, tx pgx.Tx, v *discoveryVisit) (string, int, error) {
	// Preserve already staged candidates and the archived round cursor.
	var t pooledTerm
	var id, round int64
	err := tx.QueryRow(ctx, `SELECT r.id,c.id,c.term,c.origin->'words',coalesce(c.origin->>'source','loop')
 FROM loop_rounds r JOIN loop_candidates c ON c.round_id=r.id
 WHERE r.country=$1 AND r.locale=$2 AND r.completed_at IS NULL AND r.phase='generate' AND r.wait_reason<>'recheck'
 AND (c.state='ready' OR (c.state='shared' AND EXISTS(SELECT FROM search_runs sr WHERE sr.id=c.run_id AND sr.state IN ('queued','processing'))
 AND NOT EXISTS(SELECT FROM discovery_hits h WHERE h.run_id=c.run_id AND h.discovery_id=$3))) ORDER BY c.depth,c.id LIMIT 1 FOR UPDATE OF r`, v.country, v.locale, v.id).Scan(&round, &id, &t.Term, &t.Words, &t.Source)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", 0, err
	}
	if id != 0 {
		if !apple.HasMinKeywordLength(t.Term) {
			_, err = tx.Exec(ctx, "UPDATE loop_candidates SET state='deferred' WHERE id=$1", id)
			return "preparing", 0, err
		}
		err = tx.QueryRow(ctx, poolInsert+` RETURNING id`, int64(0), v.locale, apple.KeywordKey(t.Term), t.Term, t.Words, t.Source, len(t.Words), v.country, round).Scan(&t.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			err = tx.QueryRow(ctx, "SELECT id FROM discovery_terms WHERE app=0 AND locale=$1 AND keyword_key=$2", v.locale, apple.KeywordKey(t.Term)).Scan(&t.ID)
		}
		if err != nil {
			return "", 0, err
		}
		blocked, err := loopBlocked(ctx, tx, apple.Query{Country: v.country, Locale: v.locale}, t.Words)
		if err != nil {
			return "", 0, err
		}
		if blocked {
			_, err = tx.Exec(ctx, "UPDATE loop_rounds SET wait_reason='recheck' WHERE id=$1", round)
			return "preparing", 0, err
		}
		if _, err = v.offer(ctx, tx, s, t); err != nil {
			return "", 0, err
		}
		r := loopRound{id: round, country: v.country, locale: v.locale}
		return "search", 0, r.reconcile(ctx, tx, false)
	}
	t, err = v.nextTerm(ctx, tx, 0, 30)
	if err != nil {
		return "", 0, err
	}
	if t.ID != 0 {
		_, err = v.offer(ctx, tx, s, t)
		return "shared", 0, err
	}
	var preparing bool
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM loop_markets m WHERE m.country=$1 AND m.locale=$2 AND (
 `+loopIncoming+` OR EXISTS(SELECT FROM loop_rounds WHERE country=$1 AND locale=$2 AND completed_at IS NULL)
 OR EXISTS(SELECT FROM loop_detail_events WHERE country=$1 AND locale=$2 AND indexed_at IS NULL)
 OR EXISTS(SELECT FROM loop_detail_tasks WHERE country=$1 AND locale=$2 AND phase='inspect')))`, v.country, v.locale).Scan(&preparing)
	if preparing {
		return "preparing", 0, err
	}
	return "waiting", 30, err
}
