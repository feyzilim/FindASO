package search

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"findaso/internal/jobs"
)

// HideSearch removes only the listing for this exact keyword, country and locale.
// An existing schedule and any pending work remain independent of visibility.
func HideSearch(ctx context.Context, pool jobs.CommandDB, id int64) error {
	tag, err := pool.Exec(ctx, `UPDATE search_watches SET hidden_from_searches=true
		WHERE id=$1 AND alias_of IS NULL`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}

// Untrack removes the calendar from the canonical keyword. A single update
// serializes with scheduling and manual changes on the same watch row.
// Existing runs keep their history and any Lookup already requested.
func Untrack(ctx context.Context, pool jobs.CommandDB, id int64) error {
	tag, err := pool.Exec(ctx, `UPDATE search_watches
		SET active=false, interval_seconds=0, next_at=NULL, auto_lookup=false
		WHERE id=$1 AND alias_of IS NULL AND interval_seconds>0`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("recurring watch %d not found or merged", id)
	}
	return nil
}
