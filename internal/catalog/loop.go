package catalog

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// Index only physical observations. Empty lookups are preserved in the
// archive but cannot erase a previous usable version.
func BackfillLoopApps(ctx context.Context, tx pgx.Tx, after, track, ceiling int64, size int) (id, last int64, n int, err error) {
	err = tx.QueryRow(ctx, `WITH page AS MATERIALIZED (
        SELECT attempt_id,track_id,country,locale,received_at,version_id FROM app_observations
        WHERE (attempt_id,track_id)>($1,$2) AND attempt_id<=$3 ORDER BY attempt_id,track_id LIMIT $4
    ), saved AS (
        INSERT INTO catalog_loop_inputs
        SELECT attempt_id,track_id,country,locale,1,received_at,'app' FROM page JOIN loop_markets USING(country,locale)
        WHERE version_id IS NOT NULL ON CONFLICT DO NOTHING
    )
    SELECT coalesce(max(attempt_id),$1),coalesce((SELECT track_id FROM page ORDER BY attempt_id DESC,track_id DESC LIMIT 1),$2),count(*) FROM page`,
		after, track, ceiling, size).Scan(&id, &last, &n)
	return
}

func BackfillLoopSubtitles(ctx context.Context, tx pgx.Tx, after, ceiling int64, size int) (id int64, n int, err error) {
	err = tx.QueryRow(ctx, `WITH page AS MATERIALIZED (
        SELECT request_id,attempt_id,observed_at FROM app_subtitles WHERE request_id>$1 AND request_id<=$2 ORDER BY request_id LIMIT $3
    ), saved AS (
        INSERT INTO catalog_loop_inputs
        SELECT p.attempt_id,q.track_id,q.country,q.locale,1,p.observed_at,'subtitle'
        FROM page p JOIN subtitle_requests q ON p.request_id=q.id JOIN loop_markets m USING(country,locale) ON CONFLICT DO NOTHING
    ) SELECT coalesce(max(request_id),$1),count(*) FROM page`, after, ceiling, size).Scan(&id, &n)
	return
}

// Before migration 007 some ranked apps had a name but no version object.
func BackfillLoopRanks(ctx context.Context, tx pgx.Tx, after, last int64) error {
	_, err := tx.Exec(ctx, `INSERT INTO catalog_loop_inputs
        SELECT i.attempt_id,s.track_id,i.country,i.locale,1,i.observed_at,'rank'
        FROM loop_search_inputs i JOIN search_results s ON s.run_id=i.run_id
        WHERE i.valid AND i.run_id>$1 AND i.run_id<=$2
          AND NOT EXISTS (SELECT FROM app_observations o WHERE o.attempt_id=i.attempt_id AND o.track_id=s.track_id)
        ON CONFLICT DO NOTHING`, after, last)
	return err
}

type LoopSource struct {
	ID, Attempt                  int64
	SubtitleID                   *int64
	Title, Subtitle, Description string
}

// Local rounds use the same uninterrupted title/version period as live
// detail tasks, bounded by the intake frozen when the round opened.
func LoopSources(ctx context.Context, tx pgx.Tx, country, locale string, generation, after int64, size int) ([]LoopSource, int64, error) {
	rows, err := tx.Query(ctx, `SELECT DISTINCT track_id FROM catalog_loop_inputs
        WHERE country=$1 AND locale=$2 AND generation=$3 AND track_id>$4
        ORDER BY track_id LIMIT $5`, country, locale, generation, after, size)
	if err != nil {
		return nil, after, err
	}
	changed, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil || len(changed) == 0 {
		return nil, after, err
	}
	after = changed[len(changed)-1]
	countries, locales := make([]string, len(changed)), make([]string, len(changed))
	for i := range changed {
		countries[i], locales[i] = country, locale
	}
	apps, err := inspectLoop(ctx, tx, countries, locales, changed, generation)
	if err != nil || len(apps) == 0 {
		return nil, after, err
	}
	var out []LoopSource
	var ids, starts []int64
	var titles, versions []string
	var since []time.Time
	for _, a := range apps {
		ids = append(ids, a.Page.ID)
		titles = append(titles, a.Page.Title)
		versions = append(versions, a.Version)
		since = append(since, a.IdentitySince)
		starts = append(starts, a.IdentityStart)
		out = append(out, LoopSource{ID: a.Page.ID, Attempt: a.Source, Title: a.Page.Title, Description: a.Description})
	}
	subs, err := tx.Query(ctx, `SELECT x.ord,s.request_id,s.subtitle
      FROM unnest($4::bigint[],$5::text[],$6::text[],$7::timestamptz[],$8::bigint[])
        WITH ORDINALITY x(id,title,version,since_at,start_id,ord)
      JOIN LATERAL (
        SELECT a.request_id,a.subtitle FROM subtitle_requests q JOIN app_subtitles a ON q.id=a.request_id
        JOIN catalog_loop_inputs i ON i.attempt_id=a.attempt_id AND i.track_id=q.track_id AND i.kind='subtitle'
        WHERE q.track_id=x.id AND q.country=$1 AND q.locale=$2 AND i.generation<=$3
          AND q.title=x.title AND q.version=x.version AND (a.observed_at,a.attempt_id)>=(x.since_at,x.start_id)
        ORDER BY a.observed_at DESC,a.attempt_id DESC LIMIT 1
      ) s ON true`, country, locale, generation, ids, titles, versions, since, starts)
	if err != nil {
		return nil, after, err
	}
	defer subs.Close()
	for subs.Next() {
		var ord int
		var id int64
		var text string
		if err = subs.Scan(&ord, &id, &text); err != nil {
			return nil, after, err
		}
		out[ord-1].SubtitleID = &id
		out[ord-1].Subtitle = text
	}
	return out, after, subs.Err()
}
