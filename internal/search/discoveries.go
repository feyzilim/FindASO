package search

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"time"

	"findaso/internal/catalog"
	"findaso/internal/jobs"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Compatibility for the original global switch. A legacy command cannot
// implicitly replace a different active discovery.
func (s *Service) GlobalSwitch(ctx context.Context, db jobs.CommandDB, enable bool, target *LoopTarget) (LoopSetting, error) {
	var out LoopSetting
	if target != nil {
		v, err := target.resolve()
		if err != nil {
			return out, err
		}
		target = &v
	}
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT singleton FROM loop_settings FOR UPDATE"); err != nil {
			return err
		}
		cur, err := LoopSettings(ctx, tx)
		if err != nil {
			return err
		}
		out = cur
		if target == nil {
			target = &cur.Target
		}
		var id, revision int64
		var app bool
		err = tx.QueryRow(ctx, "SELECT id,revision,track_id IS NOT NULL FROM discoveries WHERE state IN ('running','waiting')").Scan(&id, &revision, &app)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if app || cur.Enabled && cur.Target != *target {
			return ErrDiscoveryStale
		}
		if cur.Enabled == enable {
			return nil
		}
		c := DiscoveryChange{Action: "pause", ID: id, Revision: revision, RequestID: discoveryUUID()}
		if enable {
			err = tx.QueryRow(ctx, "SELECT id,revision FROM discoveries WHERE track_id IS NULL AND state='paused' AND coalesce(country,'')=$1 AND coalesce(locale,'')=$2 ORDER BY updated_at DESC,id DESC LIMIT 1", target.Country, target.Locale).Scan(&c.ID, &c.Revision)
			if errors.Is(err, pgx.ErrNoRows) {
				c.Action = "start"
				c.Country = target.Country
				c.Locale = target.Locale
			} else if err != nil {
				return err
			} else {
				c.Action = "resume"
			}
		} else if id == 0 {
			out, err = ConfigureLoop(ctx, tx, false, nil)
			return err
		}
		if _, err = s.ChangeDiscovery(ctx, tx, c); err != nil {
			return err
		}
		out, err = LoopSettings(ctx, tx)
		return err
	})
	return out, err
}
func discoveryUUID() string {
	var b [16]byte
	rand.Read(b[:])
	b[6] = b[6]&15 | 64
	b[8] = b[8]&63 | 128
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

var ErrDiscoveryChange = errors.New("invalid discovery change")
var ErrDiscoveryStale = errors.New("discovery changed; read current state again")

type DiscoveryConflict struct{ ID, Revision int64 }

func (*DiscoveryConflict) Error() string { return "confirm stopping the active discovery" }

type DiscoveryChange struct {
	RequestID    string `json:"request_id"`
	Action       string `json:"action"`
	ID           int64  `json:"id"`
	Revision     int64  `json:"revision"`
	App          int64  `json:"app_id"`
	Country      string `json:"country"`
	Locale       string `json:"locale"`
	AI           bool   `json:"ai"`
	AIRevision   int64  `json:"ai_revision,omitempty"`
	StopID       int64  `json:"stop_id"`
	StopRevision int64  `json:"stop_revision"`
}
type ChangedDiscovery struct {
	ID       int64  `json:"id"`
	Revision int64  `json:"revision"`
	State    string `json:"state"`
}

func (s *Service) ChangeDiscovery(ctx context.Context, db jobs.CommandDB, c DiscoveryChange) (ChangedDiscovery, error) {
	// Fetch workers can already hold a request while waiting on loop_settings.
	// Roll back the whole change on lock contention before trying again.
	for attempt := 0; ; attempt++ {
		out, err := s.changeDiscovery(ctx, db, c)
		var pg *pgconn.PgError
		if attempt >= 5 || !errors.As(err, &pg) || (pg.Code != "55P03" && pg.Code != "40P01") {
			return out, err
		}
		select {
		case <-ctx.Done():
			return ChangedDiscovery{}, ctx.Err()
		case <-time.After((10 * time.Millisecond) << attempt):
		}
	}
}
func (s *Service) changeDiscovery(ctx context.Context, db jobs.CommandDB, c DiscoveryChange) (ChangedDiscovery, error) {
	var out ChangedDiscovery
	start := c.Action == "start"
	activate := start || c.Action == "resume"
	if !receiptID.MatchString(c.RequestID) || c.App < 0 || c.AI && c.App == 0 ||
		(!activate && c.Action != "delete" && c.Action != "pause") ||
		start && (c.ID != 0 || c.Revision != 0) || !start && (c.ID <= 0 || c.Revision <= 0 || c.App != 0 || c.Country != "" || c.Locale != "" || c.AI) ||
		!activate && (c.StopID != 0 || c.StopRevision != 0) {
		return out, ErrDiscoveryChange
	}
	if start && (c.Country != "" || c.Locale != "") {
		t, err := (LoopTarget{"market", c.Country, c.Locale}).resolve()
		if err != nil {
			return out, ErrDiscoveryChange
		}
		c.Country, c.Locale = t.Country, t.Locale
	}
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		// Also serializes administrative changes with admission and physical permits.
		var enabled bool
		if err := tx.QueryRow(ctx, "SELECT enabled FROM loop_settings FOR UPDATE").Scan(&enabled); err != nil {
			return err
		}
		var same bool
		err := tx.QueryRow(ctx, "SELECT command=$2::jsonb,result FROM discovery_actions WHERE request_id=$1", c.RequestID, c).Scan(&same, &out)
		if err == nil {
			if !same {
				return ErrDiscoveryStale
			}
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		var active DiscoveryConflict
		err = tx.QueryRow(ctx, "SELECT id,revision FROM discoveries WHERE state IN ('running','waiting') FOR UPDATE").Scan(&active.ID, &active.Revision)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		var country, locale string
		var app int64
		if !start {
			var state string
			err = tx.QueryRow(ctx, `SELECT state,coalesce(track_id,0),coalesce(country,''),coalesce(locale,'') FROM discoveries
     WHERE id=$1 AND revision=$2 AND state<>'deleted' FOR UPDATE`, c.ID, c.Revision).Scan(&state, &app, &country, &locale)
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrDiscoveryStale
			}
			if err != nil {
				return err
			}
			if c.Action == "resume" && state != "paused" || c.Action == "pause" && active.ID != c.ID {
				return ErrDiscoveryStale
			}
		} else {
			app, country, locale = c.App, c.Country, c.Locale
		}
		if activate {
			if active.ID != c.StopID || active.Revision != c.StopRevision {
				if active.ID != 0 {
					return &active
				}
				return ErrDiscoveryStale
			}
			var legacy bool
			if err = tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM app_discovery_plans WHERE mode<>'off')").Scan(&legacy); err != nil {
				return err
			}
			if legacy || enabled && active.ID == 0 {
				return ErrDiscoveryStale
			}
			if app > 0 {
				if err = tx.QueryRow(ctx, "SELECT FROM tracked_apps WHERE track_id=$1 AND active FOR SHARE NOWAIT", app).Scan(); err != nil {
					return err
				}
			}
			var aiAt *time.Time
			if c.AI {
				if s.aiCipher == nil {
					return ErrAISettings
				}
				err = tx.QueryRow(ctx, "SELECT updated_at FROM openrouter_settings WHERE id=1 FOR SHARE").Scan(&aiAt)
				if err == nil && c.AIRevision != 0 && aiAt.UnixMicro() != c.AIRevision {
					return ErrDiscoveryStale
				}
				if errors.Is(err, pgx.ErrNoRows) {
					return ErrAISettings
				}
				if err != nil {
					return err
				}
			}
			if active.ID > 0 {
				if _, err = tx.Exec(ctx, "UPDATE discoveries SET state='paused',revision=revision+1,updated_at=clock_timestamp() WHERE id=$1", active.ID); err != nil {
					return err
				}
			}
			if start {
				err = tx.QueryRow(ctx, `INSERT INTO discoveries(track_id,country,locale,state,ai_settings_at)
      VALUES(nullif($1::bigint,0),nullif($2,''),nullif($3,''),'running',$4) RETURNING id,revision,state`, app, country, locale, aiAt).Scan(&out.ID, &out.Revision, &out.State)
				if err != nil {
					return err
				}
				_, err = tx.Exec(ctx, `INSERT INTO discovery_markets(discovery_id,country,locale,ordinal)
     SELECT $1,country,locale,ordinal FROM discovery_order WHERE $2::text='' OR (country,locale)=($2,$3)`, out.ID, country, locale)
				if err != nil {
					return err
				}
			}
		}
		if !start {
			next := map[string]string{"resume": "running", "pause": "paused", "delete": "deleted"}[c.Action]
			err = tx.QueryRow(ctx, `UPDATE discoveries SET state=$2,revision=revision+1,updated_at=clock_timestamp() WHERE id=$1 RETURNING id,revision,state`, c.ID, next).Scan(&out.ID, &out.Revision, &out.State)
			if err != nil {
				return err
			}
		}
		if activate || active.ID == out.ID {
			_, err = tx.Exec(ctx, `UPDATE loop_settings SET enabled=$1,target_country=nullif($2,''),target_locale=nullif($3,''),updated_at=clock_timestamp()`, activate, country, locale)
			if err != nil {
				return err
			}
		}
		if c.Action == "delete" {
			if err = cancelExclusive(ctx, tx, c.ID); err != nil {
				return err
			}
		}
		if activate && app == 0 {
			// A global scope can adopt existing detail tasks, never unrelated app-only work.
			if _, err = tx.Exec(ctx, `INSERT INTO discovery_details
 SELECT $1,k.kind,k.req FROM loop_detail_tasks t JOIN discovery_markets m USING(country,locale)
 CROSS JOIN LATERAL (VALUES('lookup_fetch',t.lookup_id),('product_subtitle',t.subtitle_id)) k(kind,req)
 WHERE m.discovery_id=$1 AND t.phase IN ('lookup_wait','subtitle_wait') AND k.req IS NOT NULL
 ON CONFLICT DO NOTHING`, out.ID); err != nil {
				return err
			}
		}
		if err = jobs.SyncLoop(ctx, tx); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO discovery_actions VALUES($1,$2,$3)`, c.RequestID, c, out)
		return err
	})
	if err == nil && activate {
		select {
		case s.discoveryWake <- struct{}{}:
		default:
		}
	}
	return out, err
}

func cancelExclusive(ctx context.Context, tx pgx.Tx, id int64) error {
	// Preserve in-flight receipts and shared owners. Lock ordering follows the fetch worker.
	_, err := tx.Exec(ctx, `WITH pending AS (
  SELECT r.id FROM discovery_hits h JOIN search_runs r ON r.id=h.run_id
  JOIN loop_requests l ON l.search_id=r.id AND l.shared_at IS NULL
  WHERE h.discovery_id=$1 AND r.state='queued'
  AND NOT EXISTS(SELECT FROM http_attempts a WHERE a.run_id=r.id)
  AND NOT EXISTS(SELECT FROM discovery_hits other JOIN discoveries d ON d.id=other.discovery_id
    WHERE other.run_id=r.id AND d.state<>'deleted')
  FOR UPDATE OF r,l NOWAIT)
 UPDATE search_runs SET state='cancelled',cancelled_at=clock_timestamp(),retry_at=NULL,
 error_message='superseded by loop evidence' WHERE id IN (SELECT id FROM pending)`, id)
	if err != nil {
		return err
	}
	if err = catalog.CancelDiscoveryDetails(ctx, tx, id); err != nil {
		return err
	}
	// A parked worker might never wake. Finalize only still-unclaimed River rows.
	_, err = tx.Exec(ctx, `UPDATE river_job SET state='cancelled',finalized_at=clock_timestamp()
 WHERE state IN ('pending','scheduled','retryable','available') AND id IN (
 SELECT r.job_id FROM discovery_hits h JOIN search_runs r ON r.id=h.run_id WHERE h.discovery_id=$1 AND r.state='cancelled'
 UNION ALL SELECT r.job_id FROM discovery_details h JOIN lookup_runs r ON r.id=h.request_id WHERE h.discovery_id=$1 AND h.kind='lookup_fetch' AND r.state='cancelled'
 UNION ALL SELECT r.job_id FROM discovery_details h JOIN subtitle_requests r ON r.id=h.request_id WHERE h.discovery_id=$1 AND h.kind='product_subtitle' AND r.state='cancelled')`, id)
	return err
}

func (s *Service) Discoveries(ctx context.Context, id int64, offset, limit int, out io.Writer) error {
	return s.DiscoveryPage(ctx, id, offset, limit, DiscoveryFilter{}, out)
}

type DiscoveryFilter struct {
	App               int64
	Progress, Results MetricRange
	Sort              string
}

func (s *Service) DiscoveryPage(ctx context.Context, id int64, offset, limit int, f DiscoveryFilter, out io.Writer) error {
	order := map[string]string{"": "", "progress": "progress,", "-progress": "progress DESC,", "results": "results,", "-results": "results DESC,"}[f.Sort]
	if (order == "" && f.Sort != "") || f.App < 0 || !f.Progress.valid(0, 10) || !f.Results.valid(0, 2147483647) || f.Progress.Unknown || f.Results.Unknown {
		return ErrWatchQuery
	}
	return writeObject(out, s.pool.QueryRow(ctx, `WITH rows AS (
 SELECT d.id,d.revision,d.state,d.track_id::text AS app_id,d.country,d.locale,d.ai_settings_at IS NOT NULL AS ai,
 d.created_at,d.updated_at,m.country AS current_country,m.locale AS current_locale,m.phase,m.pass,
 (SELECT count(*) FROM discovery_hits h JOIN search_runs r ON r.id=h.run_id WHERE h.discovery_id=d.id
   AND (h.country,h.locale,h.pass)=(m.country,m.locale,m.pass) AND h.fresh AND r.state<>'cancelled') AS progress,
 (SELECT count(*) FROM discovery_hits h WHERE h.discovery_id=d.id) AS results
 FROM discoveries d LEFT JOIN discovery_markets m ON m.discovery_id=d.id AND m.ordinal=d.focus
 WHERE d.state<>'deleted' AND ($1::bigint=0 OR d.id=$1) AND ($4::bigint=0 OR d.track_id=$4)),
 filtered AS (SELECT * FROM rows WHERE progress BETWEEN coalesce($5::bigint,0) AND coalesce($6::bigint,10)
 AND results BETWEEN coalesce($7::bigint,0) AND coalesce($8::bigint,9223372036854775807)),
 page AS (SELECT * FROM filtered ORDER BY `+order+` state IN ('running','waiting') DESC,updated_at DESC,id DESC LIMIT $2 OFFSET $3)
 SELECT json_build_object('total',(SELECT count(*) FROM filtered),
 'items',coalesce(json_agg(page),'[]'::json)) FROM page`, id, limit, offset, f.App, f.Progress.Min, f.Progress.Max, f.Results.Min, f.Results.Max))
}

func (s *Service) DiscoveryResults(ctx context.Context, id int64, offset, limit int, sort string, filters KeywordFilters, out io.Writer) error {
	order := map[string]string{"": "id DESC", "position": "position", "-position": "position DESC", "popularity_score": "popularity_score", "-popularity_score": "popularity_score DESC", "difficulty_score": "difficulty_score", "-difficulty_score": "difficulty_score DESC", "received_at": "received_at", "-received_at": "received_at DESC", "rank": "position", "popularity": "popularity_score", "difficulty": "difficulty_score", "-rank": "position DESC", "-popularity": "popularity_score DESC", "-difficulty": "difficulty_score DESC"}[sort]
	if order == "" || !filters.Valid(false) {
		return ErrHistorySort
	}
	args := []any{id, limit, offset, filters.TrackID}
	cond := filters.conditions("hit.position", &args)
	source, total, paging := "discovery_hits", "SELECT count(*) FROM results", "LIMIT $2 OFFSET $3"
	if sort == "" && cond == "" && filters.TrackID == 0 {
		source = "(SELECT * FROM discovery_hits WHERE discovery_id=$1 ORDER BY id DESC LIMIT $2 OFFSET $3)"
		total = "SELECT count(*) FROM discovery_hits h JOIN discoveries d ON d.id=h.discovery_id WHERE h.discovery_id=$1 AND d.state<>'deleted'"
		paging = ""
	}
	return writeObject(out, s.pool.QueryRow(ctx, `WITH results AS (
 SELECT h.id,h.run_id,h.country,h.locale,w.term,r.state,h.fresh,h.source,r.result_count,hit.position,
 pop.score AS popularity_score,kd.difficulty_score,b.received_at
 FROM `+source+` h JOIN discoveries d ON d.id=h.discovery_id
 JOIN search_runs r ON r.id=h.run_id JOIN search_watches w ON w.id=r.watch_id
 LEFT JOIN http_responses b ON b.attempt_id=r.attempt_id
 CROSS JOIN LATERAL (SELECT min(z.position) AS position FROM search_results z
 WHERE z.run_id=r.id AND (z.track_id=coalesce(nullif($4::bigint,0),d.track_id)
 OR ($4=0 AND d.track_id IS NULL AND EXISTS(SELECT FROM tracked_apps t WHERE t.track_id=z.track_id AND t.active)))) hit
 `+popularityJoin+difficultyJoin+`
 WHERE h.discovery_id=$1 AND d.state<>'deleted' AND ($4=0 OR hit.position IS NOT NULL) `+cond+`)
 SELECT json_build_object('total',(`+total+`),'items',coalesce(json_agg(page),'[]'::json))
 FROM (SELECT * FROM results ORDER BY `+order+` NULLS LAST,id DESC `+paging+`) page`, args...))
}
