// Package catalog owns application details, observations and the Lookup calendar.
package catalog

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"findaso/internal/apple"
	"findaso/internal/jobs"
)

const MinInterval = 24 * time.Hour

type Ticket struct {
	Shared  bool       `json:"-"`
	TrackID int64      `json:"track_id"`
	RunID   int64      `json:"lookup_run_id"`
	Source  string     `json:"source"`
	NextAt  *time.Time `json:"next_at,omitempty"`
	Active  bool       `json:"active"`
}

// Start handles manual requests and optional independent daily tracking.
func (s *Service) Start(ctx context.Context, q apple.LookupQuery, track bool) ([]Ticket, error) {
	tickets, e := s.StartIn(ctx, s.pool, q, track)
	for i := range tickets {
		tickets[i].Shared = false
	}
	return tickets, e
}

func (s *Service) StartIn(ctx context.Context, db jobs.CommandDB, q apple.LookupQuery, track bool) ([]Ticket, error) {
	requested := q.Locale
	if requested == "" {
		requested = q.Language
	}
	q, err := q.Resolve()
	if err != nil {
		return nil, err
	}
	var tickets []Ticket
	err = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		tickets, err = s.enqueue(ctx, tx, q, requested, track, false, jobs.LookupPriority)
		return err
	})
	return tickets, err
}

func (s *Service) Pause(ctx context.Context, q apple.LookupQuery) error {
	return s.PauseIn(ctx, s.pool, q)
}

func (s *Service) PauseIn(ctx context.Context, db jobs.CommandDB, q apple.LookupQuery) error {
	q, err := q.Resolve()
	if err != nil {
		return err
	}
	if len(q.IDs) != 1 {
		return errors.New("expected one app to pause")
	}
	tag, err := db.Exec(ctx, `UPDATE lookup_targets SET active=false
       WHERE track_id=$1 AND country=$2 AND locale=$3`, q.IDs[0], q.Country, q.Locale)
	if err == nil && tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return err
}

// Discover uses all ranks, even if a caller viewed only the first one.
// The caller commits these jobs with the ranking and search observations.
func (s *Service) Discover(ctx context.Context, tx pgx.Tx, country, locale, requested string, apps []apple.Result) ([]Ticket, error) {
	ids := make([]int64, len(apps))
	for i, a := range apps {
		ids[i] = a.TrackID
	}
	slices.Sort(ids)
	return s.enqueue(ctx, tx, apple.LookupQuery{IDs: slices.Compact(ids), Country: country, Locale: locale, Language: apple.SearchLang(locale)}, requested, false, false, jobs.LookupPriority)
}

// DiscoveryLookup fetches the selected app for keyword generation. An
// explicit request to look up all results uses Discover at normal priority.
func (s *Service) DiscoveryLookup(ctx context.Context, tx pgx.Tx, country, locale, requested string, trackID int64) ([]Ticket, error) {
	q := apple.LookupQuery{IDs: []int64{trackID}, Country: country, Locale: locale, Language: apple.SearchLang(locale)}
	return s.enqueue(ctx, tx, q, requested, false, false, jobs.DiscoveryPriority)
}

// Always acquire overlapping targets in the same order, even when they came
// from unrelated keywords. Re-read the owner after acquiring all row locks.
func (s *Service) enqueue(ctx context.Context, tx pgx.Tx, q apple.LookupQuery, requested string, track, scheduled bool, priority int) ([]Ticket, error) {
	if len(q.IDs) == 0 {
		return []Ticket{}, nil
	}
	if !scheduled {
		if _, err := tx.Exec(ctx, `INSERT INTO lookup_targets(track_id,country,locale)
            SELECT id,$2,$3 FROM unnest($1::bigint[]) id ORDER BY id ON CONFLICT DO NOTHING`, q.IDs, q.Country, q.Locale); err != nil {
			return nil, err
		}
	}
	if _, err := tx.Exec(ctx, `SELECT track_id FROM lookup_targets WHERE track_id=ANY($1) AND country=$2 AND locale=$3
        ORDER BY track_id FOR UPDATE`, q.IDs, q.Country, q.Locale); err != nil {
		return nil, err
	}
	if track {
		if _, err := tx.Exec(ctx, `UPDATE lookup_targets SET active=true,requested_locale=$4 WHERE track_id=ANY($1) AND country=$2 AND locale=$3`, q.IDs, q.Country, q.Locale, requested); err != nil {
			return nil, err
		}
	}
	rows, err := tx.Query(ctx, `SELECT t.track_id,coalesce(t.run_id,0),t.next_at,t.active,t.single_request,
        -- A first request has no owner to reuse. Its default now() can
        -- precede a clock correction between insertion and this statement.
        CASE WHEN t.run_id IS NULL AND NOT $4::bool THEN 'due'
             WHEN t.next_at IS NULL THEN 'queued'
             WHEN t.next_at<=statement_timestamp() THEN 'due'
             WHEN r.state='cancelled' AND NOT $4::bool THEN 'due'
             WHEN r.state<>'done' THEN 'backoff'
             WHEN h.fresh_until>statement_timestamp() THEN 'cache' ELSE 'archive' END
        FROM lookup_targets t LEFT JOIN lookup_runs r ON r.id=t.run_id
        LEFT JOIN http_responses h ON h.attempt_id=r.attempt_id
        WHERE t.track_id=ANY($1) AND t.country=$2 AND t.locale=$3 AND (NOT $4::bool OR (t.active AND t.requested_locale=$5))
        ORDER BY t.track_id`, q.IDs, q.Country, q.Locale, scheduled, requested)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tickets := make([]Ticket, 0, len(q.IDs))
	positions := make(map[int64]int)
	var batch, shared []int64
	var groups [][]int64
	for rows.Next() {
		var t Ticket
		var single bool
		if err = rows.Scan(&t.TrackID, &t.RunID, &t.NextAt, &t.Active, &single, &t.Source); err != nil {
			return nil, err
		}
		if t.Source == "due" {
			// A discovery pass can claim an already-due daily Lookup.
			// The calendar won't see it again until this run completes.
			if t.Active {
				priority = jobs.LookupPriority
			}
			positions[t.TrackID] = len(tickets)
			if single {
				groups = append(groups, []int64{t.TrackID})
			} else {
				batch = append(batch, t.TrackID)
			}
		} else if t.Source == "queued" {
			t.Shared = true
			shared = append(shared, t.RunID)
		}
		tickets = append(tickets, t)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if len(shared) != 0 && priority == jobs.DiscoveryPriority {
		if _, err = tx.Exec(ctx, `UPDATE lookup_targets t SET discovery_only=false
            WHERE track_id=ANY($1) AND country=$2 AND locale=$3 AND run_id=ANY($4)
            AND EXISTS(SELECT FROM loop_requests o WHERE o.lookup_id=t.run_id)`, q.IDs, q.Country, q.Locale, shared); err != nil {
			return nil, err
		}
		if err = jobs.LookupOwner.Share(ctx, tx, shared...); err != nil {
			return nil, err
		}
	} else if len(shared) != 0 {
		// Keep the promotion even if the River job is missing. Only the
		// selected targets are locked here, not unrelated batch members.
		if _, err = tx.Exec(ctx, `UPDATE lookup_targets SET discovery_only=false
			WHERE track_id=ANY($1) AND country=$2 AND locale=$3 AND run_id=ANY($4)
			AND discovery_only`, q.IDs, q.Country, q.Locale, shared); err != nil {
			return nil, err
		}
		if err = jobs.PromoteLookups(ctx, tx, shared); err != nil {
			return nil, err
		}
	}
	for chunk := range slices.Chunk(batch, apple.LookupBatchSize) {
		groups = append(groups, chunk)
	}
	for _, ids := range groups {
		q.IDs = ids
		id, err := s.queueBatch(ctx, tx, q, requested, nil, priority)
		if err != nil {
			return nil, err
		}
		for _, trackID := range ids {
			t := &tickets[positions[trackID]]
			t.RunID, t.Source, t.NextAt = id, "queued", nil
		}
	}
	return tickets, nil
}

// The caller has locked all these targets in track ID order. Manual retries
// share the ordinary River job and Apple budget with scheduled lookups.
func (s *Service) queueBatch(ctx context.Context, tx pgx.Tx, q apple.LookupQuery, requested string, retryOf *int64, priority int) (int64, error) {
	var id int64
	if err := tx.QueryRow(ctx, `INSERT INTO lookup_runs(country,locale,language,requested_locale,ids,retry_of)
        VALUES($1,$2,$3,$4,$5,$6) RETURNING id`, q.Country, q.Locale, q.Language, requested, q.IDs, retryOf).Scan(&id); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `UPDATE lookup_targets SET run_id=$4,next_at=NULL,discovery_only=$5
        WHERE track_id=ANY($1) AND country=$2 AND locale=$3`, q.IDs, q.Country, q.Locale, id, priority == jobs.DiscoveryPriority); err != nil {
		return 0, err
	}
	return id, s.linkJobAtPriority(ctx, tx, id, false, priority)
}

// The run row is locked by the caller. Only release targets still pointing at
// this run. Replaying an older archive cannot displace a newer lookup.
func (s *Service) finish(ctx context.Context, tx pgx.Tx, runID int64, state, message string, attemptID *int64, count *int) error {
	if _, err := tx.Exec(ctx, `UPDATE lookup_runs SET state=$2,error_message=$3,attempt_id=coalesce($4,attempt_id),
        result_count=$5,retry_at=NULL WHERE id=$1`, runID, state, message, attemptID, count); err != nil {
		return err
	}
	if _, err := lockTargets(ctx, tx, runID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE lookup_targets t SET
        next_at=CASE WHEN r.state='done' THEN r.reuse_until ELSE clock_timestamp()+interval '1 hour' END,
        single_request=CASE WHEN r.state='done' THEN NOT EXISTS (
           SELECT FROM app_observations o WHERE o.attempt_id=r.attempt_id AND o.track_id=t.track_id AND o.version_id IS NOT NULL
        ) ELSE t.single_request END
        FROM lookup_runs r WHERE t.run_id=r.id AND r.id=$1`, runID)
	return err
}
