package migrations

import (
	"context"
	"time"

	"findaso/internal/apple"
	"findaso/internal/apple/locales"
	"github.com/jackc/pgx/v5"
)

// One-time bootstrap for 003. Future snapshot changes require a new migration.
func installLocales(ctx context.Context, tx pgx.Tx) error {
	day, err := time.Parse(time.DateOnly, locales.SnapshotDate)
	if err != nil {
		return err
	}
	var data [][]any
	for _, sf := range locales.All() {
		for _, code := range append([]string{sf.Default}, sf.Additional...) {
			data = append(data, []any{sf.Country, sf.ISO3, sf.Name, code, code == sf.Default, apple.SearchLang(code), day})
		}
	}
	if _, err = tx.CopyFrom(ctx, pgx.Identifier{"apple_storefront_locales"}, []string{"country", "iso3", "name", "locale", "is_default", "search_lang", "snapshot_date"}, pgx.CopyFromRows(data)); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, "SELECT id,term FROM search_watches")
	if err != nil {
		return err
	}
	type watch struct {
		ID   int64
		Term string
	}
	watches, err := pgx.CollectRows(rows, pgx.RowToStructByPos[watch])
	if err != nil {
		return err
	}
	for _, w := range watches {
		if _, err = tx.Exec(ctx, "UPDATE search_watches SET keyword_key=$2 WHERE id=$1", w.ID, apple.KeywordKey(w.Term)); err != nil {
			return err
		}
	}
	return nil
}
