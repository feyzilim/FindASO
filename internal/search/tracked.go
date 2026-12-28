package search

import (
	"context"
	"fmt"
	"io"

	"github.com/jackc/pgx/v5/pgxpool"
)

// TrackedRankings reports one row per keyword and storefront locale where
// this app has appeared. A newer successful search can supersede a sighting
// even if Apple returned no results. Never substitute a guessed position.
func TrackedRankings(ctx context.Context, pool *pgxpool.Pool, out io.Writer, id int64) error {
	var active bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS (
		SELECT FROM tracked_apps WHERE track_id=$1 AND active)`, id).Scan(&active); err != nil {
		return err
	}
	if !active {
		return fmt.Errorf("app %d is not tracked, use apps add %d first", id, id)
	}
	// Ads popularity is country-wide. For the latest available month take
	// the newest receipt, preserving Apple's row order if genres overlap.
	return writeRows(ctx, pool, out, `
		SELECT seen.track_id, seen.name, w.id AS watch_id, w.term, w.country, w.locale, w.interval_seconds,
		       CASE WHEN seen.run_id=r.id THEN seen.position END AS position,
		       seen.position AS last_seen_position, seen.received_at AS last_seen_at,
		       seen.run_id AS last_seen_run_id, r.id AS run_id, r.attempt_id, r.received_at,
		       r.result_count, r.result_limit, r.requested_locale, r.language,
		       `+difficultyFields+`,kd.evidence->'excluding'->(t.track_id::text) AS excluding_self, `+popularityFields+`, pop.genre AS popularity_genre, pop.rank_in_genre AS popularity_rank_in_genre
		`+trackedRankingsFrom+popularityJoin+difficultyJoin+`
		WHERE t.track_id=$1 AND t.active ORDER BY w.country, w.locale, w.term, w.id`, id)
}

// One row per app and canonical watch. Start with sightings indexed by
// track_id, then find the latest successful receipt even if the app vanished.
// The dashboard and detail page must agree about which positions are current.
const trackedRankingsFrom = `
		FROM tracked_apps t
		CROSS JOIN LATERAL (
			SELECT DISTINCT ON (coalesce(w.alias_of,w.id))
				coalesce(w.alias_of,w.id) AS watch_id, s.track_id, s.name,
				s.position, r.id AS run_id, h.received_at
			FROM search_results s
			JOIN search_runs r ON r.id=s.run_id
			JOIN search_watches w ON w.id=r.watch_id
			JOIN http_responses h ON h.attempt_id=r.attempt_id
			WHERE s.track_id=t.track_id AND r.state='done'
			ORDER BY coalesce(w.alias_of,w.id), h.received_at DESC, h.attempt_id DESC, s.position
		) seen
		JOIN search_watches w ON w.id=seen.watch_id
		CROSS JOIN LATERAL (
			SELECT m.id, m.attempt_id, h.received_at, m.result_count, m.result_limit,
			       m.requested_locale, m.language
			FROM search_watches original
			JOIN search_runs m ON m.watch_id=original.id
			JOIN http_responses h ON h.attempt_id=m.attempt_id
			WHERE coalesce(original.alias_of,original.id)=seen.watch_id AND m.state='done'
			ORDER BY h.received_at DESC, h.attempt_id DESC LIMIT 1
		) r `
