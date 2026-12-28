package jobs

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrSort = errors.New("invalid job sort")

type ListOptions struct {
	Kind, State, Sort        string
	Limit, Offset            int
	MinAttempts, MaxAttempts *int
}

// Kind and RunID identify a measurement even after River cleans up its jobs.
// Each measurement can move from the fetch queue to a different parse job.
type Job struct {
	Kind             string     `json:"kind"`
	RunID            int64      `json:"run_id"`
	State            string     `json:"state"`
	Queue            string     `json:"queue,omitempty"`
	RiverJobID       *int64     `json:"river_job_id"`
	RiverState       string     `json:"river_state,omitempty"`
	Cancellable      bool       `json:"cancellable"`
	ScheduledAt      time.Time  `json:"scheduled_at"`
	RiverScheduledAt *time.Time `json:"river_scheduled_at,omitempty"`
	RetryAt          *time.Time `json:"retry_at,omitempty"`
	CancelledAt      *time.Time `json:"cancelled_at,omitempty"`
	RetryOf          *int64     `json:"retry_of,omitempty"`
	RetriedBy        *int64     `json:"retried_by,omitempty"`
	HTTPAttempts     int        `json:"http_attempts"`
	AttemptID        *int64     `json:"attempt_id,omitempty"`
	HTTPStatus       *int       `json:"http_status,omitempty"`
	Country          string     `json:"country"`
	Locale           string     `json:"locale"`
	Term             string     `json:"term,omitempty"`
	WatchID          *int64     `json:"watch_id,omitempty"`
	AutoLookup       *bool      `json:"auto_lookup,omitempty"`
	TrackIDs         []int64    `json:"track_ids,omitempty"`
	ErrorMessage     string     `json:"error_message,omitempty"`
}

type Page struct {
	Total int64 `json:"total"`
	Items []Job `json:"items"`
}

// ListPage reads the total and the rows from the same snapshot even when
// workers finish jobs between the count and the page query.
func ListPage(ctx context.Context, pool *pgxpool.Pool, opts ListOptions) (Page, error) {
	var result Page
	err := pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		var err error
		result.Items, err = list(ctx, tx, opts, &result.Total)
		return err
	})
	return result, err
}

// List shows oldest pending work first, and newest history first. Queue
// membership can change at any time, so cancellation rechecks under lock.
func List(ctx context.Context, pool *pgxpool.Pool, opts ListOptions) ([]Job, error) {
	return list(ctx, pool, opts, nil)
}

type listReader interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

func list(ctx context.Context, db listReader, opts ListOptions, total *int64) ([]Job, error) {
	if opts.Limit == 0 {
		opts.Limit = 50
	}
	if opts.Limit < 1 || opts.Limit > 200 || opts.Offset < 0 {
		return nil, errors.New("jobs requires a limit of 1 to 200 and a nonnegative offset")
	}
	if opts.MinAttempts != nil && *opts.MinAttempts < 0 || opts.MaxAttempts != nil && (*opts.MaxAttempts < 0 || opts.MinAttempts != nil && *opts.MinAttempts > *opts.MaxAttempts) {
		return nil, errors.New("invalid HTTP attempt bounds")
	}
	switch opts.Kind {
	case "":
		opts.Kind = "all"
	case "all", "search", "lookup":
	default:
		return nil, errors.New("jobs kind must be search, lookup or all")
	}

	// These fixed predicates match the partial indexes on each run table.
	// No user input is interpolated into SQL.
	var filter string
	order := "p.scheduled_at DESC, p.kind, p.run_id DESC"
	switch opts.State {
	case "", "pending":
		filter = "state IN ('queued','processing')"
		order = "p.scheduled_at, p.kind, p.run_id"
	case "failed":
		filter = "state IN ('failed','invalid')"
	case "cancelled":
		filter = "state='cancelled'"
	case "all":
		filter = "true"
	default:
		return nil, errors.New("jobs state must be pending, failed, cancelled or all")
	}

	// Only fixed expressions may precede the stable default order.
	if opts.Sort != "" {
		field, desc := strings.CutPrefix(opts.Sort, "-")
		column := map[string]string{"http_attempts": "http_attempts", "scheduled_at": "p.scheduled_at", "run_id": "p.run_id"}[field]
		if column == "" {
			return nil, ErrSort
		}
		if desc {
			column += " DESC"
		}
		order = column + ", " + order
	}

	// Page the two sources together before reading the associated records.
	// PostgreSQL can defer the count until after LIMIT unless it is the sort key.
	// An absent River row must not hide a failed or interrupted measurement.
	args := pgx.NamedArgs{"kind": opts.Kind, "limit": opts.Limit, "offset": opts.Offset}
	attempts := ""
	if opts.MinAttempts != nil || opts.MaxAttempts != nil {
		args["minAttempts"], args["maxAttempts"] = opts.MinAttempts, opts.MaxAttempts
		attempts = " WHERE (@minAttempts::int IS NULL OR http_attempts >= @minAttempts) AND (@maxAttempts::int IS NULL OR http_attempts <= @maxAttempts) "
	}
	source := `
		WITH counted AS (
			SELECT p.*,
			       CASE p.kind WHEN 'search' THEN (SELECT count(*) FROM http_attempts WHERE run_id=p.run_id)
			                    ELSE (SELECT count(*) FROM http_attempts WHERE lookup_run_id=p.run_id) END AS http_attempts
			FROM (
				SELECT 'search'::text AS kind,id AS run_id,state,job_id,scheduled_at,retry_at,
				       cancelled_at,retry_of,attempt_id,error_message,watch_id,auto_lookup,
				       NULL::text AS country,NULL::text AS locale,NULL::bigint[] AS track_ids
				FROM search_runs WHERE @kind::text IN ('all','search')
				UNION ALL
				SELECT 'lookup',id,state,job_id,scheduled_at,retry_at,
				       cancelled_at,retry_of,attempt_id,error_message,NULL,NULL,country,locale,ids
				FROM lookup_runs WHERE @kind::text IN ('all','lookup')
			) p WHERE ` + filter + `
        )`
	if total != nil {
		if err := db.QueryRow(ctx, source+" SELECT count(*) FROM counted"+attempts, args).Scan(total); err != nil {
			return nil, err
		}
	}
	rows, err := db.Query(ctx, source+`, page AS (
            SELECT * FROM counted p `+attempts+`
			ORDER BY `+order+` LIMIT @limit OFFSET @offset
		)
		SELECT p.kind,p.run_id,p.state,coalesce(j.queue,''),p.job_id,coalesce(j.state::text,''),
		       coalesce(p.state IN ('queued','processing')
		            AND j.state IN ('available','pending','retryable','scheduled')
		            AND j.queue=CASE p.state WHEN 'queued' THEN 'fetch' ELSE 'parse' END
		            AND j.kind=p.kind||'_'||j.queue
		            AND j.args->>'run_id'=p.run_id::text,false),
		       p.scheduled_at,j.scheduled_at,p.retry_at,p.cancelled_at,p.retry_of,
		       CASE p.kind WHEN 'search' THEN (SELECT id FROM search_runs WHERE retry_of=p.run_id)
		                    ELSE (SELECT id FROM lookup_runs WHERE retry_of=p.run_id) END,
		       p.http_attempts,p.attempt_id,h.status,coalesce(w.country,p.country),coalesce(w.locale,p.locale,''),
		       coalesce(w.term,''),p.watch_id,p.auto_lookup,p.track_ids,left(p.error_message,1024)
		FROM page p
		LEFT JOIN search_watches w ON w.id=p.watch_id
		LEFT JOIN river_job j ON j.id=p.job_id
		LEFT JOIN http_responses h ON h.attempt_id=p.attempt_id
		ORDER BY `+order, args)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Job])
}
