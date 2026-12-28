package search

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

type FirstSeenPage struct {
	Total int64           `json:"total"`
	Items json.RawMessage `json:"items"`
	Stats json.RawMessage `json:"stats"`
}

var ErrFirstSeenQuery = errors.New("invalid first-seen query")

// Resolve aliases before picking the first receipt. A late import or a replay
// corrects history without ever writing a second "first" event. The app can
// have entered the top ten on a different day from its first appearance.
const firstSeenBase = `WITH hits AS MATERIALIZED (
    SELECT t.track_id, hit.* FROM tracked_apps t CROSS JOIN LATERAL (
        SELECT DISTINCT ON (coalesce(w.alias_of,w.id))
            coalesce(w.alias_of,w.id) AS watch_id, s.name, s.position, r.id AS run_id,
            h.received_at, h.attempt_id,
            min(h.received_at) FILTER (WHERE s.position<=10)
                OVER (PARTITION BY coalesce(w.alias_of,w.id)) AS first_top10_at
        FROM search_results s JOIN search_runs r ON r.id=s.run_id AND r.state='done'
        JOIN search_watches w ON w.id=r.watch_id
        JOIN http_responses h ON h.attempt_id=r.attempt_id
        WHERE s.track_id=t.track_id AND h.received_at<=now()
        ORDER BY coalesce(w.alias_of,w.id), h.received_at, h.attempt_id, s.position
    ) hit WHERE t.active
), recent AS MATERIALIZED (
    SELECT a.run_id,h.attempt_id FROM http_responses h JOIN http_attempts a ON a.id=h.attempt_id
    WHERE h.received_at > now()-interval '24 hours' AND h.received_at<=now()
      AND (a.run_id IS NOT NULL OR a.lookup_run_id IS NOT NULL OR a.subtitle_id IS NOT NULL)
), keywords AS (
    SELECT DISTINCT coalesce(w.alias_of,w.id) AS watch_id FROM recent a
    JOIN search_runs r ON r.id=a.run_id AND r.attempt_id=a.attempt_id AND r.state='done'
    JOIN search_watches w ON w.id=r.watch_id
    WHERE NOT EXISTS (
        SELECT FROM search_watches old JOIN search_runs earlier ON earlier.watch_id=old.id
        JOIN http_responses h ON h.attempt_id=earlier.attempt_id
        WHERE coalesce(old.alias_of,old.id)=coalesce(w.alias_of,w.id) AND earlier.state='done'
          AND h.received_at<=now()-interval '24 hours'
    )
), counts AS (
    SELECT count(*) AS total,
        count(*) FILTER (WHERE received_at>now()-interval '24 hours') AS matches,
        count(*) FILTER (WHERE first_top10_at>now()-interval '24 hours') AS top10,
        (SELECT count(*) FROM recent) AS requests,
        (SELECT count(*) FROM keywords) AS new_keywords
    FROM hits
), `

// The denominator is every completed physical call on the shared Apple
// budget, including failed responses and retries. Ads has a separate budget.
// Keep this off the common dashboard path. Compute scores only for the page
// unless one of them is the requested sort key.
func FirstSeen(ctx context.Context, pool *pgxpool.Pool, limit, offset int, sort string) (FirstSeenPage, error) {
	return FilteredFirstSeen(ctx, pool, limit, offset, sort, KeywordFilters{})
}

func FilteredFirstSeen(ctx context.Context, pool *pgxpool.Pool, limit, offset int, sort string, filters KeywordFilters) (FirstSeenPage, error) {
	var page FirstSeenPage
	if limit < 1 || limit > 100 || offset < 0 || !filters.Valid(false) {
		return page, ErrFirstSeenQuery
	}
	args := []any{limit, offset}
	stmt, err := filteredFirstSeenSQL(sort, filters, &args)
	if err != nil {
		return page, err
	}
	err = pool.QueryRow(ctx, stmt, args...).Scan(&page.Total, &page.Stats, &page.Items)
	return page, err
}

func firstSeenSQL(sort string) (string, error) {
	return filteredFirstSeenSQL(sort, KeywordFilters{}, nil)
}

func filteredFirstSeenSQL(sort string, filters KeywordFilters, args *[]any) (string, error) {
	if sort == "" {
		sort = "-received_at"
	}
	direction := " ASC NULLS LAST"
	if strings.HasPrefix(sort, "-") {
		sort = sort[1:]
		direction = " DESC NULLS LAST"
	}
	var key, extra string
	switch sort {
	case "received_at", "position", "first_top10_at":
		key = "f." + sort
	case "popularity_score":
		key = "pop.score"
	case "difficulty_score":
		key = "kd.difficulty_score"
	default:
		return "", ErrFirstSeenQuery
	}
	if sort == "popularity_score" || filters.Popularity.active() {
		extra += " JOIN search_watches w ON w.id=f.watch_id " + popularityJoin
	}
	if sort == "difficulty_score" || filters.Difficulty.active() {
		extra += " JOIN search_runs r ON r.id=f.run_id " + difficultyJoin
	}
	// The 24h summary is independent of the all-time table filters.
	source := "SELECT f.*," + key + " AS seq FROM hits f " + extra
	prefix, total := firstSeenBase, "total"
	if filters != (KeywordFilters{}) {
		where := " WHERE true"
		if filters.TrackID > 0 {
			*args = append(*args, filters.TrackID)
			where += " AND f.track_id=$3"
		}
		prefix += "matches AS MATERIALIZED (" + source + where + filters.conditions("f.position", args) + "), "
		source = "SELECT * FROM matches f"
		total = "(SELECT count(*) FROM matches)"
	}
	stmt := prefix + `selected AS MATERIALIZED (` + source + ` ORDER BY seq` + direction + `,
		f.attempt_id DESC,f.track_id,f.watch_id LIMIT $1 OFFSET $2
	), details AS (
		SELECT f.track_id,f.name,f.watch_id,w.term,w.country,w.locale,f.run_id,f.position,
			f.received_at,f.first_top10_at,pop.score AS popularity_score,kd.difficulty_score,
			f.seq,f.attempt_id
		FROM selected f JOIN search_runs r ON r.id=f.run_id JOIN search_watches w ON w.id=f.watch_id
		` + popularityJoin + difficultyJoin + `
	)
	SELECT ` + total + `,json_build_object('as_of',now(),'new_keywords',new_keywords,'matches',matches,
		'top10',top10,'requests',requests,
		'matches_per_100',round(100.0*matches/nullif(requests,0),2),
		'top10_per_100',round(100.0*top10/nullif(requests,0),2)),
		(SELECT coalesce(jsonb_agg(to_jsonb(d)-'seq'-'attempt_id' ORDER BY seq` + direction + `,
		attempt_id DESC,track_id,watch_id),'[]') FROM details d) FROM counts`
	return stmt, nil
}
