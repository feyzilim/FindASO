package search

import (
	"context"
	"errors"
	"strings"
	"time"

	"findaso/internal/apple"
	"findaso/internal/catalog"
	"github.com/jackc/pgx/v5"
)

// Expand at most 16 receipts here, never on the worker archiving a response.
const indexLoopEvents = `WITH pending AS (
    SELECT attempt_id FROM loop_detail_events WHERE indexed_at IS NULL
        AND ($1::text='' OR (country,locale)=($1,$2)) ORDER BY attempt_id LIMIT 16 FOR UPDATE
), events AS (
    UPDATE loop_detail_events e SET indexed_at=clock_timestamp(),needs_check=run_id IS NOT NULL,
      released_at=CASE WHEN run_id IS NULL THEN clock_timestamp() END
    FROM pending p WHERE e.attempt_id=p.attempt_id RETURNING e.*
), incoming AS (
    SELECT e.country,e.locale,s.track_id,s.position<=10 AS priority,true AS ranked
    FROM events e JOIN search_results s ON s.run_id=e.run_id
    UNION ALL
    SELECT e.country,e.locale,i.track_id,false,false FROM events e
    JOIN catalog_loop_inputs i ON i.attempt_id=e.attempt_id WHERE e.run_id IS NULL
      AND EXISTS(SELECT FROM catalog_loop_inputs x WHERE x.country=i.country AND x.locale=i.locale
                 AND x.track_id=i.track_id AND x.kind IN ('app','rank'))
)
INSERT INTO loop_detail_tasks AS t(country,locale,track_id,priority,eligible)
SELECT country,locale,track_id,bool_or(priority),NOT bool_or(ranked)
FROM incoming GROUP BY country,locale,track_id ORDER BY country,locale,track_id
ON CONFLICT(country,locale,track_id) DO UPDATE SET
    priority=excluded.priority OR (t.priority AND (t.phase<>'done' OR EXISTS(
        SELECT FROM search_results s JOIN loop_detail_events e ON e.run_id=s.run_id
        WHERE s.track_id=t.track_id AND s.position<=10 AND e.country=t.country AND e.locale=t.locale AND e.released_at IS NULL))),
    eligible=t.eligible AND excluded.eligible,
    since=CASE WHEN t.phase='done' THEN clock_timestamp() ELSE t.since END,
    -- Even a waiting job can receive fresher Search text. Keep both job IDs
    -- so inspection can rejoin compatible work without resubmitting it.
    phase='inspect'`

// Group completion is still tracked for the dashboard and priority. It
// does not gate search scheduling or metadata publication.
const releaseLoopGroups = `WITH batch AS (
    SELECT run_id FROM loop_detail_events WHERE needs_check
        AND ($1::text='' OR (country,locale)=($1,$2)) ORDER BY attempt_id LIMIT 100 FOR UPDATE
), checked AS (
    UPDATE loop_detail_events e SET needs_check=false,released_at=CASE WHEN NOT EXISTS (
        SELECT FROM search_results s LEFT JOIN loop_detail_tasks t
          ON t.country=e.country AND t.locale=e.locale AND t.track_id=s.track_id
        WHERE s.run_id=e.run_id AND s.position<=10 AND t.phase IS DISTINCT FROM 'done'
    ) THEN clock_timestamp() END
    FROM batch b WHERE e.run_id=b.run_id RETURNING e.*
)
UPDATE loop_detail_tasks t SET eligible=true FROM checked e JOIN search_results s ON s.run_id=e.run_id
WHERE e.released_at IS NOT NULL AND t.country=e.country AND t.locale=e.locale AND t.track_id=s.track_id AND NOT t.eligible`

const publishLoopSources = `WITH batch AS (
    SELECT t.*,m.intake FROM loop_detail_tasks t JOIN loop_markets m USING(country,locale)
    WHERE t.phase<>'inspect' AND NOT t.published AND t.word_keys IS NOT NULL
        AND ($1::text='' OR (t.country,t.locale)=($1,$2))
    ORDER BY t.country,t.locale,t.track_id LIMIT 200 FOR SHARE OF m
), saved AS (
    INSERT INTO loop_ready_sources(country,locale,generation,track_id,source_id,lookup_attempt,description_id,subtitle_id,word_keys,word_refs)
    SELECT country,locale,intake,track_id,source_id,lookup_attempt,description_id,
        word_refs[3],word_keys,word_refs FROM batch
    ON CONFLICT(country,locale,generation,track_id) DO UPDATE SET source_id=excluded.source_id,
        lookup_attempt=excluded.lookup_attempt,description_id=excluded.description_id,subtitle_id=excluded.subtitle_id,word_keys=excluded.word_keys,word_refs=excluded.word_refs,ready_at=clock_timestamp()
)
UPDATE loop_detail_tasks t SET published=true,word_keys=NULL FROM batch b
WHERE (t.country,t.locale,t.track_id)=(b.country,b.locale,b.track_id)`

type detailTask struct {
	country, locale                        string
	id, source, lookup, subtitle, identity int64
	since                                  *time.Time
	app                                    catalog.LoopCheck
	tracked                                bool
}

const taskColumns = `SELECT t.country,t.locale,t.track_id,coalesce(t.source_id,0),
    coalesce(t.lookup_id,0),coalesce(t.subtitle_id,0),coalesce(t.identity_start,0),t.identity_since,
    EXISTS(SELECT FROM tracked_apps w WHERE w.track_id=t.track_id AND w.active)
    OR EXISTS(SELECT FROM lookup_targets l WHERE l.country=t.country AND l.locale=t.locale AND l.track_id=t.track_id AND l.active)
    FROM loop_detail_tasks t `

// Recheck a terminal job before a new item. A partial manual join may
// have moved an ID into another batch, so follow the current target.
// Pre-032 pending jobs have no reference array yet. Publish their available
// text once without waiting for the network job or creating a duplicate.
const inspectLoopTasks = `WITH batch AS (
    (SELECT country,locale,track_id,0 AS ordering FROM loop_detail_tasks WHERE phase='inspect'
        AND ($1::text='' OR (country,locale)=($1,$2))
        ORDER BY priority DESC,since,track_id LIMIT 100)
    UNION ALL
    (SELECT t.country,t.locale,t.track_id,1 FROM loop_detail_tasks t JOIN lookup_runs r ON r.id=t.lookup_id
        WHERE t.phase='lookup_wait' AND ($1::text='' OR (t.country,t.locale)=($1,$2)) AND (r.state NOT IN ('queued','processing') OR (NOT t.published AND t.word_refs IS NULL)) LIMIT 100)
    UNION ALL
    (SELECT t.country,t.locale,t.track_id,1 FROM loop_detail_tasks t JOIN subtitle_requests q ON q.id=t.subtitle_id
        WHERE t.phase='subtitle_wait' AND ($1::text='' OR (t.country,t.locale)=($1,$2)) AND (q.state NOT IN ('queued','processing') OR (NOT t.published AND t.word_refs IS NULL)) LIMIT 100)
) ` + taskColumns + `JOIN batch b USING(country,locale,track_id)
    ORDER BY b.ordering DESC,t.priority DESC,t.since,t.track_id LIMIT 100 FOR UPDATE OF t`

func readDetails(ctx context.Context, tx pgx.Tx, query string, args ...any) ([]detailTask, error) {
	rows, err := tx.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var tasks []detailTask
	var countries, locales []string
	var ids []int64
	for rows.Next() {
		var t detailTask
		if err = rows.Scan(&t.country, &t.locale, &t.id, &t.source, &t.lookup, &t.subtitle, &t.identity, &t.since, &t.tracked); err != nil {
			return nil, err
		}
		countries = append(countries, t.country)
		locales = append(locales, t.locale)
		ids = append(ids, t.id)

		tasks = append(tasks, t)
	}
	if err = rows.Err(); err != nil || len(tasks) == 0 {
		return nil, err
	}
	apps, err := catalog.InspectLoop(ctx, tx, countries, locales, ids)
	if err != nil {
		return nil, err
	}
	if len(tasks) != len(apps) {
		return nil, errors.New("missing loop source observation")
	}
	for i, a := range apps {
		tasks[i].app = a
	}
	return tasks, nil
}

func (t *detailTask) inspect(ctx context.Context, tx pgx.Tx) error {
	a := t.app
	if t.since != nil && (a.IdentitySince.After(*t.since) || (a.IdentitySince.Equal(*t.since) && a.IdentityStart > t.identity)) {
		t.subtitle = 0
		t.lookup = 0
	}
	// A complete Search observation is already an archived metadata source.
	// Identity changes, incomplete records and watched apps retain Lookup.
	complete := strings.TrimSpace(a.Page.Title) != "" && strings.TrimSpace(a.Version) != "" &&
		strings.TrimSpace(a.Description) != "" && a.Page.URL() != ""
	fromSearch := complete && !a.Changed && !t.tracked && a.LookupAttempt == 0
	phase := "lookup"
	switch {
	case a.LookupAttempt != 0:
		t.lookup = a.LookupRun
		phase = "subtitle"
	case a.LookupState == "queued" || a.LookupState == "processing":
		t.lookup = a.LookupRun
		phase = "lookup_wait"
		if err := attachDetail(ctx, tx, "lookup_fetch", t.lookup); err != nil {
			return err
		}
	case fromSearch:
		t.lookup = 0
		phase = "subtitle"
	case t.lookup != 0 && t.lookup == a.LookupRun,
		a.LookupReceived != nil && (a.LookupReceived.After(a.Observed) || (a.LookupReceived.Equal(a.Observed) && a.LastLookup >= a.Source)) && a.LookupState == "done":
		// A valid batch can omit this ID. Keep the last usable Search.
		t.lookup = a.LookupRun
		phase = "subtitle"
	default:
		t.lookup = 0
	}
	var verified bool
	var subtitle string
	if phase == "subtitle" {
		var id int64
		err := tx.QueryRow(ctx, `SELECT s.request_id,s.subtitle FROM subtitle_requests q
            JOIN app_subtitles s ON s.request_id=q.id
            WHERE q.country=$1 AND q.locale=$2 AND q.track_id=$3 AND q.title=$4 AND q.version=$5
              AND (s.observed_at,s.attempt_id)>=($6,$7)
            ORDER BY s.observed_at DESC,s.attempt_id DESC LIMIT 1`,
			t.country, t.locale, t.id, a.Page.Title, a.Version, a.IdentitySince, a.IdentityStart).Scan(&id, &subtitle)
		if err == nil {
			t.subtitle = id
			verified = true
			phase = "done"
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		} else if t.subtitle != 0 {
			var pending bool
			if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM subtitle_requests
			    WHERE id=$1 AND state IN ('queued','processing'))`, t.subtitle).Scan(&pending); err != nil {
				return err
			}
			phase = "done"
			if pending {
				phase = "subtitle_wait"
			}
		} else if a.Page.URL() == "" {
			phase = "done"
		}
	}
	// Even a source with no usable text supersedes the previous identity.
	// An empty array means these references yielded no words. NULL remains
	// reserved for uncomputed keys. Later evidence can still add words.
	words := loopWordKeys(t.locale, a.Page.Title, subtitle, a.Description)
	// A new event resets the phase to inspect. Keep the actual published
	// references across that transition, including a verified subtitle.
	// A delayed A -> B -> A can invalidate just the subtitle.
	const refs = `ARRAY[$5::bigint,nullif($13::bigint,0),CASE WHEN $4='done' AND NOT $11 THEN nullif($8::bigint,0) END]`
	const unchanged = `published AND word_refs IS NOT DISTINCT FROM ` + refs + `
          AND lookup_attempt IS NOT DISTINCT FROM nullif($7::bigint,0)`
	_, err := tx.Exec(ctx, `UPDATE loop_detail_tasks SET phase=$4,source_id=$5,
        word_keys=CASE WHEN `+unchanged+` THEN NULL ELSE $14::text[] END,
        word_refs=`+refs+`,
        lookup_id=nullif($6::bigint,0),
        lookup_attempt=nullif($7::bigint,0),subtitle_id=nullif($8::bigint,0),identity_since=$9,
        lookup_missing=$10,subtitle_missing=$11,due_at=now(),identity_start=$12,description_id=nullif($13::bigint,0),
        published=`+unchanged+`
        WHERE country=$1 AND locale=$2 AND track_id=$3`,
		t.country, t.locale, t.id, phase, a.Source, t.lookup, a.LookupAttempt, t.subtitle, a.IdentitySince,
		!fromSearch && (a.LookupAttempt == 0 || a.LookupAttempt != a.LastLookup) && (phase == "subtitle" || phase == "done"), phase == "done" && !verified, a.IdentityStart, a.DescriptionID, words)
	return err
}

func (s *Service) prepareDetails(ctx context.Context) (bool, error) {
	busy := false
	err := writeLoopPage(ctx, s.pool, func(tx pgx.Tx) error {
		var ok bool
		// Pin the target across this bounded, local batch. Filter before LIMIT
		// so a parked market cannot starve indexing in the selected one.
		var country, locale string
		if err := tx.QueryRow(ctx, `SELECT enabled AND NOT EXISTS(SELECT FROM discoveries WHERE state IN ('running','waiting') AND track_id IS NOT NULL) AND pg_try_advisory_xact_lock(651239903),
            coalesce(target_country,''),coalesce(target_locale,'') FROM loop_settings FOR SHARE`).Scan(&ok, &country, &locale); err != nil || !ok {
			return err
		}
		tag, err := tx.Exec(ctx, indexLoopEvents, country, locale)
		if err != nil {
			return err
		}
		tasks, err := readDetails(ctx, tx, inspectLoopTasks, country, locale)
		if err != nil {
			return err
		}
		busy = tag.RowsAffected() > 0 || len(tasks) > 0
		var tracks []int64
		var countries, locales []string
		for i := range tasks {
			if err = tasks[i].inspect(ctx, tx); err != nil {
				return err
			}
			tracks = append(tracks, tasks[i].id)
			countries = append(countries, tasks[i].country)
			locales = append(locales, tasks[i].locale)
		}
		if len(tracks) > 0 {
			if _, err = tx.Exec(ctx, `UPDATE loop_detail_events e SET needs_check=true
                FROM unnest($1::bigint[],$2::text[],$3::text[]) c(id,country,locale)
                JOIN search_results s ON s.track_id=c.id AND s.position<=10
                WHERE s.run_id=e.run_id AND e.country=c.country AND e.locale=c.locale
                AND e.indexed_at IS NOT NULL AND e.released_at IS NULL AND NOT e.needs_check`, tracks, countries, locales); err != nil {
				return err
			}
		}
		for _, query := range []string{releaseLoopGroups, publishLoopSources} {
			tag, err = tx.Exec(ctx, query, country, locale)
			if err != nil {
				return err
			}
			busy = busy || tag.RowsAffected() > 0
		}
		return nil
	})
	if errors.Is(err, errLoopPaused) {
		return false, nil
	}
	return busy, err
}

func attachDetail(ctx context.Context, tx pgx.Tx, kind string, id int64) error {
	_, err := tx.Exec(ctx, "INSERT INTO discovery_details SELECT id,$1,$2 FROM discoveries WHERE state IN ('running','waiting') AND track_id IS NULL ON CONFLICT DO NOTHING", kind, id)
	return err
}
func (s *Service) dispatchDetails(ctx context.Context, tx pgx.Tx, country, locale, phase string) error {
	limit := apple.LookupBatchSize
	if phase == "subtitle" {
		limit = 1
	}
	tasks, err := readDetails(ctx, tx, taskColumns+`WHERE country=$1 AND locale=$2 AND phase=$3 AND due_at<=now()
        ORDER BY priority DESC,since,track_id LIMIT $4 FOR UPDATE`, country, locale, phase, limit)
	if err != nil || len(tasks) == 0 {
		return err
	}
	var ids []int64
	for _, t := range tasks {
		if t.source != t.app.Source || t.identity != t.app.IdentityStart {
			if _, err = tx.Exec(ctx, `UPDATE loop_detail_tasks SET phase='inspect' WHERE country=$1 AND locale=$2 AND track_id=$3`, country, locale, t.id); err != nil {
				return err
			}
			continue
		}
		if phase == "subtitle" {
			a := t.app
			sub, created, err := catalog.RequestLoopSubtitle(ctx, tx, a.Page, a.Version, t.since)
			if err != nil {
				return err
			}
			if err = attachDetail(ctx, tx, "product_subtitle", sub); err != nil {
				return err
			}
			if created {
				if err = s.subtitleJob(ctx, tx, sub, false); err != nil {
					return err
				}
			}
			_, err = tx.Exec(ctx, `UPDATE loop_detail_tasks SET subtitle_id=$4,phase='subtitle_wait'
                WHERE country=$1 AND locale=$2 AND track_id=$3`, country, locale, t.id, sub)
			return err
		}
		ids = append(ids, t.id)
	}
	if len(ids) == 0 {
		return nil
	}
	tickets, err := s.Catalog.LoopLookups(ctx, tx, country, locale, ids)
	if err != nil {
		return err
	}
	for _, ticket := range tickets {
		if ticket.Source == "queued" {
			if err = attachDetail(ctx, tx, "lookup_fetch", ticket.RunID); err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `UPDATE loop_detail_tasks SET lookup_id=$4,phase='lookup_wait'
               WHERE country=$1 AND locale=$2 AND track_id=$3`, country, locale, ticket.TrackID, ticket.RunID)
		} else {
			_, err = tx.Exec(ctx, `UPDATE loop_detail_tasks SET due_at=$4
               WHERE country=$1 AND locale=$2 AND track_id=$3`, country, locale, ticket.TrackID, ticket.NextAt)
		}
		if err != nil {
			return err
		}
	}
	return nil
}
