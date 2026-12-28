package catalog

import (
	"context"
	"slices"
	"time"

	"findaso/internal/apple"
	"findaso/internal/jobs"
	"github.com/jackc/pgx/v5"
)

// LoopLookups admits at most one physical batch. The input order is
// priority order, but target locks and the outbound IDs are always sorted.
// A partial/missing batch may have left an ID requiring a single Lookup.
func (s *Service) LoopLookups(ctx context.Context, tx pgx.Tx, country, locale string, ids []int64) ([]Ticket, error) {
	q, err := (apple.LookupQuery{IDs: ids, Country: country, Locale: locale}).Resolve()
	if err != nil {
		return nil, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO lookup_targets(track_id,country,locale)
        SELECT id,$2,$3 FROM unnest($1::bigint[]) id ORDER BY id ON CONFLICT DO NOTHING`, q.IDs, country, locale); err != nil {
		return nil, err
	}
	if _, err = tx.Exec(ctx, `SELECT track_id FROM lookup_targets WHERE track_id=ANY($1) AND country=$2 AND locale=$3
        ORDER BY track_id FOR UPDATE`, q.IDs, country, locale); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT t.track_id,coalesce(t.run_id,0),t.next_at,t.active,t.single_request,
        CASE WHEN t.run_id IS NOT NULL AND t.next_at IS NULL THEN 'queued'
             WHEN t.run_id IS NOT NULL AND t.next_at>statement_timestamp() THEN 'wait'
             WHEN t.active THEN 'calendar' ELSE 'new' END
        FROM lookup_targets t WHERE t.track_id=ANY($1) AND t.country=$2 AND t.locale=$3
        ORDER BY array_position($1::bigint[],t.track_id)`, ids, country, locale)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var tickets []Ticket
	var batch []int64
	var solo bool
	for rows.Next() {
		var t Ticket
		var single bool
		if err = rows.Scan(&t.TrackID, &t.RunID, &t.NextAt, &t.Active, &single, &t.Source); err != nil {
			return nil, err
		}
		if t.Source == "new" {
			if solo || single && len(batch) > 0 {
				continue
			}
			solo = single
			batch = append(batch, t.TrackID)
		}
		if t.Source == "calendar" {
			// A due tracking job belongs to the calendar even if the
			// global loop initiated this check first.
			due := time.Now().Add(15 * time.Second)
			t.NextAt = &due
		}
		tickets = append(tickets, t)
	}
	if err = rows.Err(); err != nil || len(batch) == 0 {
		return tickets, err
	}
	slices.Sort(batch)
	q.IDs = batch
	run, err := s.queueBatch(ctx, tx, q, locale, nil, jobs.DiscoveryPriority)
	if err != nil {
		return nil, err
	}
	if err = jobs.LookupOwner.MarkLoop(ctx, tx, run); err != nil {
		return nil, err
	}
	for i, t := range tickets {
		if t.Source == "new" {
			tickets[i].RunID = run
			tickets[i].Source = "queued"
		}
	}
	return tickets, nil
}

// A manual join can own part of a queued loop batch. Under the run lock,
// serialize with joins by taking the targets before the ownership marker.
// Keep the requested IDs on the run the user was given. The remaining
// IDs retain a separate, pausable job; archived attempt URLs are immutable.
func (s *Service) splitLoopBatch(ctx context.Context, tx pgx.Tx, run int64, q *apple.LookupQuery) error {
	if len(q.IDs) < 2 {
		return nil
	}
	var marked bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM loop_requests WHERE lookup_id=$1)", run).Scan(&marked); err != nil || !marked {
		return err
	}
	if _, err := lockTargets(ctx, tx, run); err != nil {
		return err
	}
	var ordinary, background []int64
	err := tx.QueryRow(ctx, `SELECT array_agg(track_id ORDER BY track_id) FILTER(WHERE NOT discovery_only OR active OR selected),
        array_agg(track_id ORDER BY track_id) FILTER(WHERE discovery_only AND NOT active AND NOT selected)
        FROM (SELECT t.*,EXISTS(SELECT FROM discoveries d JOIN discovery_details o ON o.discovery_id=d.id
         WHERE d.state IN ('running','waiting') AND d.track_id=t.track_id AND o.kind='lookup_fetch' AND o.request_id=$1
         AND NOT EXISTS(SELECT FROM lookup_targets u WHERE u.run_id=$1 AND (NOT u.discovery_only OR u.active))) selected
         FROM lookup_targets t WHERE t.run_id=$1) x`, run).Scan(&ordinary, &background)
	if err != nil || len(ordinary) == 0 || len(background) == 0 {
		return err
	}
	if _, err = tx.Exec(ctx, "UPDATE lookup_runs SET ids=$2 WHERE id=$1", run, ordinary); err != nil {
		return err
	}
	q.IDs = ordinary
	spare := *q
	spare.IDs = background
	next, err := s.queueBatch(ctx, tx, spare, q.Locale, nil, jobs.DiscoveryPriority)
	if err != nil {
		return err
	}
	if err = jobs.LookupOwner.MarkLoop(ctx, tx, next); err != nil {
		return err
	}
	if err = jobs.SplitDiscoveryLookup(ctx, tx, run, next, background); err != nil {
		return err
	}
	return jobs.SyncLoop(ctx, tx)
}

// CancelDiscoveryDetails leaves joined, already attempted and in-flight requests alone.
func CancelDiscoveryDetails(ctx context.Context, tx pgx.Tx, id int64) error {
	const exclusive = ` WHERE h.discovery_id=$1 AND l.shared_at IS NULL AND r.state='queued'
 AND NOT EXISTS (SELECT FROM discovery_details o JOIN discoveries d ON d.id=o.discovery_id
 WHERE o.kind=h.kind AND o.request_id=h.request_id AND d.state<>'deleted') `
	_, err := tx.Exec(ctx, `WITH candidates AS (
 SELECT r.id FROM discovery_details h JOIN lookup_runs r ON r.id=h.request_id AND h.kind='lookup_fetch'
 JOIN loop_requests l ON l.lookup_id=r.id `+exclusive+`
 AND NOT EXISTS (SELECT FROM http_attempts a WHERE a.lookup_run_id=r.id)
 FOR UPDATE OF r,l NOWAIT), cancelled AS (
 UPDATE lookup_runs SET state='cancelled',cancelled_at=clock_timestamp(),retry_at=NULL
 WHERE id IN (SELECT id FROM candidates) RETURNING id)
 UPDATE lookup_targets SET next_at=clock_timestamp() WHERE run_id IN (SELECT id FROM cancelled)`, id)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `WITH candidates AS (
 SELECT r.id FROM discovery_details h JOIN subtitle_requests r ON r.id=h.request_id AND h.kind='product_subtitle'
 JOIN loop_requests l ON l.subtitle_id=r.id `+exclusive+`
 AND NOT EXISTS (SELECT FROM http_attempts a WHERE a.subtitle_id=r.id)
 FOR UPDATE OF r,l NOWAIT)
 UPDATE subtitle_requests SET state='cancelled',retry_at=NULL WHERE id IN (SELECT id FROM candidates)`, id)
	return err
}
