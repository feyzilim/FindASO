package migrations

import (
	"context"
	"encoding/json"
	"fmt"

	"findaso/internal/apple"
	"github.com/jackc/pgx/v5"
)

// Use the same Unicode casing implementation as live ingestion. SQL lower()
// depends on database collation, and the C locale only handles ASCII.
func lowercaseKeywords(ctx context.Context, tx pgx.Tx) error {
	// Keyset pages bound the client memory, including on large Ads archives.
	for _, src := range []struct {
		query, update string
		watch         bool
		lower         func(string, string) string
	}{
		{`SELECT id,0,term,coalesce(locale,'') FROM search_watches
           WHERE id>@id ORDER BY id LIMIT 2000`,
			`UPDATE search_watches SET term=@term, keyword_key=@key WHERE id=@id`, true, apple.LowerKeyword},
		{`SELECT run_id,row_number,term,country FROM ads_popularity
           WHERE (run_id,row_number)>(@id,@row) ORDER BY run_id,row_number LIMIT 2000`,
			`UPDATE ads_popularity SET term=@term, keyword_key=@key WHERE run_id=@id AND row_number=@row`, false, apple.AdsKeyword},
		{`SELECT id,0,query->>'term',query->>'country' FROM ads_runs
           WHERE id>@id AND query->>'term' IS NOT NULL ORDER BY id LIMIT 2000`,
			`UPDATE ads_runs SET query=jsonb_set(query,'{term}',to_jsonb(@term::text)) WHERE id=@id`, false, apple.AdsKeyword},
	} {
		var id int64
		var row int
		for {
			rows, err := tx.Query(ctx, src.query, pgx.NamedArgs{"id": id, "row": row})
			if err != nil {
				return err
			}
			var original, locale string
			batch := &pgx.Batch{}
			tag, err := pgx.ForEachRow(rows, []any{&id, &row, &original, &locale}, func() error {
				term := src.lower(original, locale)
				// Leave the old schema and schedule intact if converting a
				// historical watch would make it impossible to fetch.
				if src.watch && len(term) > 1024 {
					return fmt.Errorf("watch %d: lowercase term exceeds 1024 bytes", id)
				}
				if term != original {
					batch.Queue(src.update, pgx.NamedArgs{"id": id, "row": row, "term": term, "key": apple.KeywordKey(term)})
				}
				return nil
			})
			if err != nil {
				return err
			}
			if batch.Len() > 0 {
				if err = tx.SendBatch(ctx, batch).Close(); err != nil {
					return err
				}
			}
			if tag.RowsAffected() < 2000 {
				break
			}
		}
	}
	// Retain every old watch ID and run. Prefer an active calendar, then
	// a paused one. Flatten previous aliases to keep historical reads intact.
	if _, err := tx.Exec(ctx, `
        WITH owners AS (
          SELECT id, first_value(id) OVER (
            PARTITION BY keyword_key,country,locale
            ORDER BY active DESC, (interval_seconds>0) DESC, next_at, id
          ) AS keep_id
          FROM search_watches WHERE alias_of IS NULL AND locale IS NOT NULL
        )
        UPDATE search_watches w SET alias_of=o.keep_id,active=false,next_at=NULL
        FROM owners o WHERE coalesce(w.alias_of,w.id)=o.id AND o.keep_id<>o.id;
        CREATE UNIQUE INDEX search_keyword_locale ON search_watches(keyword_key,country,locale) WHERE alias_of IS NULL;
    `); err != nil {
		return err
	}
	return lowercaseBatches(ctx, tx)
}

// Keep the original order, progress and provenance of unfinished scans.
// RawMessage preserves numeric IDs even above the JavaScript safe range.
func lowercaseBatches(ctx context.Context, tx pgx.Tx) error {
	var id int64
	var country, locale string
	for {
		var batches [][]map[string]json.RawMessage
		err := tx.QueryRow(ctx, `SELECT track_id,country,locale,candidate_batches FROM app_discovery_plans
      WHERE candidate_batches IS NOT NULL AND (track_id,country,locale)>($1,$2,$3)
      ORDER BY track_id,country,locale LIMIT 1`, id, country, locale).Scan(&id, &country, &locale, &batches)
		if err == pgx.ErrNoRows {
			return nil
		}
		if err != nil {
			return err
		}
		for _, group := range batches {
			for _, entry := range group {
				var term string
				if err = json.Unmarshal(entry["term"], &term); err != nil {
					return err
				}
				entry["term"], err = json.Marshal(apple.LowerKeyword(term, locale))
				if err != nil {
					return err
				}
			}
		}
		if _, err = tx.Exec(ctx, `UPDATE app_discovery_plans SET candidate_batches=$4 WHERE track_id=$1 AND country=$2 AND locale=$3`, id, country, locale, batches); err != nil {
			return err
		}
	}
}
