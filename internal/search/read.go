package search

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"findaso/internal/apple"
	"findaso/internal/archive"
	"findaso/internal/catalog"
)

// Describe the request parameter separately from the optional response header.
const langSupport = `CASE
	WHEN r.id IS NULL THEN NULL
	WHEN coalesce(r.language, '') = '' THEN 'omitted'
	WHEN r.language IN ('en_us','ja_jp') THEN 'documented'
	ELSE 'best_effort' END`

const watchFields = `w.id AS watch_id, w.alias_of, w.term, w.country, w.locale, ` + popularityFields + `,` + difficultyFields + `,` + opportunity + ` AS opportunity,
		       w.requested_locale AS scheduled_locale,
		       w.interval_seconds, w.active, w.auto_lookup, w.next_at, w.created_at, w.hidden_from_searches,
		       r.id AS last_run_id, r.state AS last_run_state, r.result_limit AS last_result_limit,
		       r.requested_locale, r.language, ` + langSupport + ` AS lang_support,
		       NULLIF(h.content_language, '') AS content_language,
		       r.reuse_until, h.fresh_until, h.cache_control`
const lastWatchRun = ` LEFT JOIN LATERAL (
			SELECT m.id, m.state, m.result_limit, m.requested_locale, m.language, m.reuse_until, m.attempt_id
			FROM search_watches original JOIN search_runs m ON m.watch_id=original.id
            WHERE coalesce(original.alias_of,original.id)=coalesce(w.alias_of,w.id)
              AND (w.alias_of IS NULL OR original.id=w.id)
			ORDER BY m.scheduled_at DESC, m.id DESC LIMIT 1
		) r ON true `

// List streams the watches without loading the entire portfolio into memory.
func List(ctx context.Context, pool *pgxpool.Pool, out io.Writer) error {
	return writeRows(ctx, pool, out, `SELECT $1::int AS result_limit, `+watchFields+` FROM search_watches w `+popularityJoin+lastWatchRun+difficultyJoin+`
        LEFT JOIN http_responses h ON h.attempt_id = r.attempt_id
        ORDER BY w.id`, apple.MaxResults)
}

// History includes attempts without outcomes. These can be in flight or
// interrupted, and must not be mistaken for a successful empty search.
func History(ctx context.Context, pool *pgxpool.Pool, out io.Writer, watchID int64, limit int) error {
	return HistoryPage(ctx, pool, out, watchID, limit, 0)
}
func HistoryPage(ctx context.Context, pool *pgxpool.Pool, out io.Writer, watchID int64, limit, offset int) error {
	if limit < 1 || offset < 0 {
		return errors.New("history limit must be positive")
	}
	row := pool.QueryRow(ctx, `
		SELECT json_build_object(
			'watch_id', w.id, 'alias_of', w.alias_of, 'term', w.term, 'country', w.country,
			'locale', w.locale, 'scheduled_locale', w.requested_locale, 'auto_lookup', w.auto_lookup, 'language', w.language,
			'result_limit', $3::int,
			'runs', COALESCE((
				SELECT json_agg(t ORDER BY coalesce(t.received_at,t.scheduled_at) DESC, t.run_id DESC)
				FROM (
					SELECT r.id AS run_id, `+difficultyFields+`, r.scheduled_at, h.received_at, r.state, r.attempt_id, r.retry_at, r.retry_of, r.cancelled_at, r.auto_lookup, r.lookup_planned_at,
					       r.requested_locale, r.language, `+langSupport+` AS lang_support,
					       NULLIF(h.content_language, '') AS content_language,
					       r.reuse_until, h.fresh_until, h.cache_control,
					       r.result_limit, r.result_count, r.error_message, COALESCE((
						SELECT json_agg(json_build_object(
							'attempt_id', a.id, 'started_at', a.started_at,
							'received_at', resp.received_at, 'status', resp.status,
							'content_language', NULLIF(resp.content_language, ''),
							'cache_control', resp.cache_control, 'fresh_until', resp.fresh_until,
							'retry_after', resp.retry_after, 'error_message', resp.error_message
						) ORDER BY a.id)
						FROM http_attempts a
						LEFT JOIN http_responses resp ON resp.attempt_id = a.id
						WHERE a.run_id = r.id
					), '[]'::json) AS attempts
					FROM search_watches original JOIN search_runs r ON r.watch_id=original.id `+difficultyJoin+`
					LEFT JOIN http_responses h ON h.attempt_id = r.attempt_id
                    WHERE coalesce(original.alias_of,original.id)=coalesce(w.alias_of,w.id)
                      AND (w.alias_of IS NULL OR original.id=w.id)
					ORDER BY coalesce(h.received_at,r.scheduled_at) DESC, r.id DESC LIMIT $2 OFFSET $4
				) t
			), '[]'::json)
		)
		FROM search_watches w WHERE w.id = $1`, watchID, limit, apple.MaxResults, offset)
	err := writeObject(out, row)
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("watch %d not found: %w", watchID, err)
	}
	return err
}

// Results reads the measurement and its ranks in a single snapshot.
func Results(ctx context.Context, pool *pgxpool.Pool, out io.Writer, runID int64) error {
	return TicketResults(ctx, pool, out, Ticket{RunID: runID, Source: "archive"})
}

// TicketResults returns every archived rank, including on cache hits.
func TicketResults(ctx context.Context, pool *pgxpool.Pool, out io.Writer, t Ticket) error {
	args := []any{t.RunID, t.Source}
	requestFields := ""
	if t.WatchID != 0 {
		requestFields = "'requested_lookup', $3::bool,"
		args = append(args, t.RequestedLookup)
	}
	row := pool.QueryRow(ctx, `
		SELECT json_build_object(
			'run_id', r.id, 'watch_id', w.id, 'alias_of', w.alias_of, 'source', $2::text,
			'interval_seconds', coalesce(parent.interval_seconds,w.interval_seconds),
			'term', w.term, 'country', w.country, 'locale', w.locale,
			'requested_locale', r.requested_locale, 'language', r.language,
			'lang_support', `+langSupport+`, 'content_language', NULLIF(h.content_language, ''),
			'reuse_until', r.reuse_until, 'fresh_until', h.fresh_until, 'cache_control', h.cache_control,
			`+requestFields+difficultyDetail+`
			'result_limit', r.result_limit, 'result_count', r.result_count,
			'returned_count', ranks.returned_count,
			'scheduled_at', r.scheduled_at, 'received_at', h.received_at,
			'state', r.state, 'attempt_id', r.attempt_id, 'retry_of', r.retry_of, 'cancelled_at', r.cancelled_at,
            'auto_lookup', r.auto_lookup, 'lookup_planned_at', r.lookup_planned_at,
			'error_message', r.error_message, 'results', COALESCE(ranks.items, '[]'::json)
		)
		FROM search_runs r JOIN search_watches w ON w.id = r.watch_id
		LEFT JOIN search_watches parent ON parent.id=w.alias_of `+difficultyJoin+popularityJoin+`
		LEFT JOIN http_responses h ON h.attempt_id = r.attempt_id
		CROSS JOIN LATERAL (
			SELECT count(*) AS returned_count,
				json_agg(json_build_object(
					'position', s.position, 'track_id', s.track_id,
					'name', s.name, 'bundle_id', s.bundle_id, 'artist', s.artist,
					'icon', CASE
						WHEN art."artworkUrl100" LIKE 'https://%' THEN art."artworkUrl100"
						WHEN art."artworkUrl60" LIKE 'https://%' THEN art."artworkUrl60"
						WHEN art."artworkUrl512" LIKE 'https://%' THEN art."artworkUrl512"
					END
				) ORDER BY s.position) AS items
			FROM search_results s
			LEFT JOIN app_observations o ON o.attempt_id=r.attempt_id AND o.track_id=s.track_id
			LEFT JOIN app_versions v ON v.id=o.version_id
			-- PostgreSQL cannot decode escaped NULs, even in unrelated fields.
			-- Sanitize only the display copy and keep ranks for unreadable metadata.
			LEFT JOIN LATERAL json_to_record(
				CASE WHEN pg_input_is_valid(v.metadata::text, 'jsonb') THEN v.metadata
					WHEN pg_input_is_valid(replace(v.metadata::text, '\u0000', '\ufffd'), 'jsonb')
					THEN replace(v.metadata::text, '\u0000', '\ufffd')::json END
			) AS art("artworkUrl100" text, "artworkUrl60" text, "artworkUrl512" text) ON true
			WHERE s.run_id = r.id
		) ranks
		WHERE r.id = $1`, args...)
	err := writeObject(out, row)
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("run %d not found: %w", t.RunID, err)
	}
	return err
}

// Ranks reports actual sightings, ordered by collection time rather than
// processing time. An absent row says nothing about store availability.
func Ranks(ctx context.Context, pool *pgxpool.Pool, out io.Writer, trackID int64, limit int) error {
	return FilteredRanks(ctx, pool, out, trackID, limit, RankQuery{})
}

type RankQuery struct {
	Offset                int
	Country, Locale, Text string
	Filters               KeywordFilters
}

// Apply all constraints before the history window, so an older matching
// appearance is still visible after a thousand unrelated searches.
func FilteredRanks(ctx context.Context, pool *pgxpool.Pool, out io.Writer, trackID int64, limit int, q RankQuery) error {
	if limit < 1 {
		return errors.New("ranks limit must be positive")
	}
	country, err := filterCountry(q.Country, q.Locale)
	if err != nil || !q.Filters.Valid(false) || len(q.Text) > 1024 || strings.ContainsRune(q.Text, 0) {
		return ErrWatchQuery
	}
	text := strings.TrimSpace(q.Text)
	args := []any{trackID, limit, country, q.Locale, apple.LowerKeyword(text, ""), apple.LowerKeyword(text, "tr"), q.Offset}
	conditions := q.Filters.conditions("s.position", &args)
	return writeRows(ctx, pool, out, `
		SELECT s.track_id, s.name, s.position, w.id AS watch_id, w.term, w.country, `+popularityFields+`,`+difficultyFields+`,`+opportunity+` AS opportunity,
		       w.alias_of, w.locale, coalesce(parent.interval_seconds,w.interval_seconds) AS interval_seconds,
		       r.requested_locale, r.language, `+langSupport+` AS lang_support,
		       NULLIF(h.content_language, '') AS content_language,
		       r.reuse_until, h.fresh_until, h.cache_control,
		       r.result_limit, r.result_count, r.id AS run_id,
		       r.attempt_id, h.received_at
		FROM search_results s
		JOIN search_runs r ON r.id = s.run_id
		JOIN search_watches w ON w.id = r.watch_id
		LEFT JOIN search_watches parent ON parent.id=w.alias_of
		JOIN http_responses h ON h.attempt_id = r.attempt_id
		`+popularityJoin+difficultyJoin+` WHERE s.track_id = $1 AND r.state = 'done'
        AND ($3='' OR w.country=$3) AND ($4='' OR w.locale=$4)
        AND ($5='' OR strpos(w.term,CASE WHEN w.locale='tr' THEN $6 ELSE $5 END)>0)
        `+conditions+` ORDER BY h.received_at DESC, r.id DESC, s.position LIMIT $2 OFFSET $7`, args...)
}

func Status(ctx context.Context, pool *pgxpool.Pool, out io.Writer) error {
	lookup, err := catalog.Status(ctx, pool)
	if err != nil {
		return err
	}
	var free, age *int64
	storage := "not configured"
	path := os.Getenv("FINDASO_DISK_REPORT")
	verification, verifiedAt := restoreVerification(path)
	if path != "" {
		mib, reported, err := archive.DiskReport(path)
		if !reported.IsZero() {
			seconds := max(int64(0), int64(time.Since(reported)/time.Second))
			age = &seconds
		}
		if err != nil {
			storage = err.Error()
		} else {
			free = &mib
			storage = "ok"
		}
	}
	return writeObject(out, pool.QueryRow(ctx, `
		SELECT json_build_object(
			'build_id',nullif($7::text,''),
			'schema_version',(SELECT max(substring(filename FROM '^([0-9]{3})_')) FROM openaso_migrations),
			'restore_verification',$8::text,'restore_verified_at',$9::text,
			'lookup',$5::json,'db_free_mib', $1::bigint, 'storage', $2::text,
            'disk_report_age_seconds', $6::bigint, 'disk_paused', $2::text NOT IN ('ok','not configured'),
			'as_of', now(),
			'active_watches', (SELECT count(*) FROM search_watches WHERE active),
			'overdue_watches', (SELECT count(*) FROM search_watches WHERE active AND next_at < now() - interval '1 minute'),
			'queued', count(*) FILTER (WHERE state = 'queued'),
			'processing', count(*) FILTER (WHERE state = 'processing'),
			'oldest_pending_at', min(scheduled_at),
			'last_success_at', (
				SELECT h.received_at FROM http_responses h
				JOIN search_runs r ON r.attempt_id = h.attempt_id
				WHERE r.state = 'done' ORDER BY h.received_at DESC LIMIT 1
			),
			'failed_24h', (SELECT count(*) FROM search_runs WHERE state IN ('failed','invalid')
			               AND scheduled_at >= now() - interval '24 hours'),
			'http_429_24h', (SELECT count(*) FROM http_responses h JOIN http_attempts a ON a.id=h.attempt_id
			                 WHERE a.ads_run_id IS NULL AND h.status = 429
			                 AND received_at >= now() - interval '24 hours'),
			'apple_last_429_at', (SELECT max(received_at) FROM http_responses h JOIN http_attempts a ON a.id=h.attempt_id
			                       WHERE a.ads_run_id IS NULL AND h.status=429),
            'apple_requests_per_minute', $3::int,
            'apple_request_interval_seconds', $4::float8,
            'apple_wait_seconds', (SELECT greatest(0,ceil(extract(epoch FROM next_at-clock_timestamp()))) FROM apple_budget WHERE id=1),
            'apple_next_at', (SELECT next_at FROM apple_budget WHERE id=1)
		)
		FROM search_runs WHERE state IN ('queued','processing')`, free, storage, apple.RequestsPerMinute, apple.RequestInterval.Seconds(), lookup, age, buildID, verification, verifiedAt))
}

func writeObject(out io.Writer, row pgx.Row) error {
	var body json.RawMessage
	if err := row.Scan(&body); err != nil {
		return err
	}
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	return enc.Encode(body)
}

func writeRows(ctx context.Context, pool *pgxpool.Pool, out io.Writer, sql string, args ...any) error {
	rows, err := pool.Query(ctx, sql, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	if _, err := io.WriteString(out, "["); err != nil {
		return err
	}
	separator := "\n  "
	for rows.Next() {
		row, err := pgx.RowToMap(rows)
		if err != nil {
			return err
		}
		data, err := json.Marshal(row)
		if err != nil {
			return err
		}
		if _, err := io.WriteString(out, separator); err != nil {
			return err
		}
		if _, err := out.Write(data); err != nil {
			return err
		}
		separator = ",\n  "
	}
	if err := rows.Err(); err != nil {
		return err
	}
	_, err = io.WriteString(out, "\n]\n")
	return err
}
