package search

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"findaso/internal/apple"
	"findaso/internal/archive"
	"findaso/internal/catalog"
)

type processMode int

const (
	replaySearch processMode = iota
	liveSearch
	lookupSearch
)

// Process reads only archived bytes. The run lock serializes a manual replay
// with a worker retry. A complete run can be replayed without mutating history.
func (s *Service) Process(ctx context.Context, runID int64) error {
	_, err := s.process(ctx, runID, replaySearch)
	return err
}

// LookupSearch is the explicit opt-in for discoveries from an archived search.
func (s *Service) LookupSearch(ctx context.Context, runID int64) ([]catalog.Ticket, error) {
	if s.Catalog == nil {
		return nil, errors.New("lookup is not configured")
	}
	tickets, e := s.process(ctx, runID, lookupSearch)
	for i := range tickets {
		tickets[i].Shared = false
	}
	return tickets, e
}

func (s *Service) process(ctx context.Context, runID int64, mode processMode) ([]catalog.Ticket, error) {
	var tickets []catalog.Ticket
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		tickets, err = s.processTx(ctx, tx, runID, mode)
		return err
	})
	return tickets, err
}

// Claim the canonical watch before its run, in the same order as Start and
// Refresh. This serializes an opt-in with a parser finishing that shared run.
func (s *Service) processTx(ctx context.Context, tx pgx.Tx, runID int64, mode processMode) ([]catalog.Ticket, error) {
	var watchID int64
	var country, locale, requested string
	if err := tx.QueryRow(ctx, `SELECT w.id,w.country,coalesce(w.locale,''),coalesce(r.requested_locale,'')
        FROM search_runs r JOIN search_watches original ON original.id=r.watch_id
        JOIN search_watches w ON w.id=coalesce(original.alias_of,original.id)
        WHERE r.id=$1 FOR UPDATE OF w`, runID).Scan(&watchID, &country, &locale, &requested); err != nil {
		return nil, err
	}
	var state string
	var attemptID *int64
	var planned, autoLookup bool
	if err := tx.QueryRow(ctx, "SELECT state,attempt_id,auto_lookup,lookup_planned_at IS NOT NULL FROM search_runs WHERE id=$1 FOR UPDATE", runID).Scan(&state, &attemptID, &autoLookup, &planned); err != nil {
		return nil, err
	}
	if state == "cancelled" {
		if mode == liveSearch {
			return nil, nil
		}
		return nil, errors.New("search run was cancelled")
	}
	if mode == lookupSearch && state != "done" {
		return nil, errors.New("expected a successful search run")
	}
	if attemptID == nil {
		return nil, errors.New("no archived response for this run")
	}
	rec, err := archive.Load(ctx, tx, *attemptID)
	if err != nil {
		return nil, err
	}
	if rec.Status != 200 || rec.ErrorMessage != "" {
		return nil, errors.New("cannot replay an incomplete or unsuccessful request")
	}
	apps, err := apple.Parse(rec.Body)
	if err != nil {
		if state == "done" {
			return nil, fmt.Errorf("archived result no longer parses: %w", err)
		}
		_, err = tx.Exec(ctx, "UPDATE search_runs SET state='invalid', error_message=$2 WHERE id=$1", runID, err.Error())
		return nil, err
	}

	if err = storeRanks(ctx, tx, runID, state, apps); err != nil {
		return nil, err
	}
	if state != "done" {
		if _, err = tx.Exec(ctx, "INSERT INTO difficulty_pending(run_id,due_at) VALUES ($1,least($2,now())) ON CONFLICT DO NOTHING", runID, rec.ReceivedAt); err != nil {
			return nil, err
		}
	}
	if locale == "" {
		if mode == lookupSearch {
			return nil, errors.New("unsupported legacy storefront")
		}
		return nil, nil
	}
	// Search observations always belong to the archive, even with no Lookup.
	if err = catalog.Observe(ctx, tx, *attemptID, country, locale, watchID, nil, apps); err != nil {
		return nil, err
	}
	if mode != lookupSearch && !(mode == liveSearch && autoLookup && !planned) {
		return nil, nil
	}
	if s.Catalog == nil {
		return nil, errors.New("lookup is not configured")
	}
	tickets, err := s.Catalog.Discover(ctx, tx, country, locale, requested, apps)
	if err == nil && !planned {
		_, err = tx.Exec(ctx, "UPDATE search_runs SET lookup_planned_at=clock_timestamp() WHERE id=$1", runID)
	}
	return tickets, err
}

func storeRanks(ctx context.Context, tx pgx.Tx, runID int64, state string, apps []apple.Result) error {
	if state == "done" {
		// A changed parser must never silently rewrite existing positions.
		rows, err := tx.Query(ctx, "SELECT position,track_id FROM search_results WHERE run_id=$1 ORDER BY position", runID)
		if err != nil {
			return err
		}
		defer rows.Close()
		n := 0
		for rows.Next() {
			var pos int
			var id int64
			if err := rows.Scan(&pos, &id); err != nil {
				return err
			}
			if n >= len(apps) || pos != n+1 || apps[n].TrackID != id {
				return errors.New("replay rank mismatch")
			}
			n++
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if len(apps) != n {
			return errors.New("replay count mismatch")
		}
		return nil
	}
	if len(apps) > 0 {
		_, err := tx.CopyFrom(ctx, pgx.Identifier{"search_results"}, []string{"run_id", "position", "track_id", "name", "bundle_id", "artist"},
			pgx.CopyFromSlice(len(apps), func(i int) ([]any, error) {
				v := apps[i]
				return []any{runID, i + 1, v.TrackID, clean(v.Name), clean(v.BundleID), clean(v.Artist)}, nil
			}))
		if err != nil {
			return err
		}
	}
	_, err := tx.Exec(ctx, `UPDATE search_runs SET state='done',result_count=$2,error_message='' WHERE id=$1`, runID, len(apps))
	if err != nil {
		return err
	}
	// A plain one-off search can satisfy the next Search measurement,
	// but the opted-in watch must still get its turn to request details.
	_, err = tx.Exec(ctx, `UPDATE search_watches w SET next_at=r.reuse_until
            FROM search_runs r WHERE r.id=$1 AND w.id=coalesce(
                (SELECT alias_of FROM search_watches WHERE id=r.watch_id),r.watch_id)
            AND w.active AND w.next_at<r.reuse_until AND (NOT w.auto_lookup OR r.auto_lookup)`, runID)
	return err
}

func clean(s string) string { return strings.ReplaceAll(s, "\x00", "�") }
