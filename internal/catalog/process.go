package catalog

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"findaso/internal/apple"
	"findaso/internal/archive"
	"findaso/internal/jobs"
)

var errLookupCancelled = errors.New("lookup run was cancelled")

// Process only consumes a committed archive. It never requests a refill or
// guesses which app an item represents based on its position in the array.
func (s *Service) Process(ctx context.Context, id int64) error {
	return s.ProcessIn(ctx, s.pool, id)
}

func (s *Service) ProcessIn(ctx context.Context, db jobs.CommandDB, id int64) error {
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		var state, country, locale string
		var ids []int64
		var attempt *int64
		if err := tx.QueryRow(ctx, `SELECT state,country,locale,ids,attempt_id
            FROM lookup_runs WHERE id=$1 FOR UPDATE`, id).Scan(&state, &country, &locale, &ids, &attempt); err != nil {
			return err
		}
		// A late delivery or a replay must not revive a cancelled run.
		if state == "cancelled" {
			return errLookupCancelled
		}
		if attempt == nil {
			return errors.New("no archived lookup response")
		}
		rec, err := archive.Load(ctx, tx, *attempt)
		if err != nil {
			return err
		}
		if rec.Status != 200 || rec.ErrorMessage != "" {
			return errors.New("cannot replay an incomplete or unsuccessful lookup")
		}
		apps, err := apple.ParseLookup(rec.Body, ids)
		if err != nil {
			if state == "done" {
				return fmt.Errorf("archived lookup no longer parses: %w", err)
			}
			if state == "invalid" {
				return nil
			}
			return s.finish(ctx, tx, id, "invalid", err.Error(), attempt, nil)
		}
		if err = Observe(ctx, tx, *attempt, country, locale, 0, ids, apps); err != nil {
			return err
		}
		if state == "done" {
			return nil
		}
		n := len(apps)
		return s.finish(ctx, tx, id, "done", "", attempt, &n)
	})
}
