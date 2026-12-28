package search

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"findaso/internal/apple"
	"github.com/jackc/pgx/v5/pgxpool"
)

type WatchQuery struct {
	Source, Country, Locale, Text, Exact, View, Sort string
	Limit, Offset                                    int
	Filters                                          KeywordFilters
}
type WatchPage struct {
	Total int64           `json:"total"`
	Items json.RawMessage `json:"items"`
}

var ErrWatchQuery = errors.New("invalid watch filter")

// A keyword has no rank of its own. Take the best active tracked app
// from the latest successful receipt, including aliases. A later empty
// result clears that rank; a queued retry must not hide it.
func bestRankJoin(selected bool) string {
	app := ""
	if selected {
		app = " AND s.track_id=$8"
	}
	return ` LEFT JOIN LATERAL (
 SELECT s.position,s.name,s.track_id
 FROM search_results s JOIN tracked_apps t ON t.track_id=s.track_id AND t.active
 WHERE s.run_id=(
   SELECT m.id FROM search_watches original JOIN search_runs m ON m.watch_id=original.id
   JOIN http_responses h ON h.attempt_id=m.attempt_id
   WHERE coalesce(original.alias_of,original.id)=w.id AND m.state='done'
   ORDER BY h.received_at DESC,h.attempt_id DESC LIMIT 1
 )` + app + `
 ORDER BY s.position LIMIT 1
) best ON true `
}

// Only fixed SQL fragments may enter ORDER BY. In the default view, join
// popularity, difficulty and history after selecting the requested IDs.
func ListWatches(ctx context.Context, p *pgxpool.Pool, q WatchQuery) (WatchPage, error) {
	var page WatchPage
	if q.Limit < 1 || q.Limit > 100 || q.Offset < 0 || len(q.Text) > 1024 || len(q.Exact) > 1024 || strings.ContainsRune(q.Text+q.Exact, 0) {
		return page, ErrWatchQuery
	}
	if !q.Filters.Valid(false) {
		return page, ErrWatchQuery
	}
	country, err := filterCountry(q.Country, q.Locale)
	if err != nil {
		return page, err
	}
	q.Country = country
	where := "w.alias_of IS NULL"
	switch q.View {
	case "", "search", "quick":
		// Keep legacy single-character results addressable by run ID.
		where += " AND NOT w.hidden_from_searches AND " + searchableWatchTerm
	case "tracking":
		where += " AND w.interval_seconds>0"
	default:
		return page, ErrWatchQuery
	}
	switch q.Source {
	case "", "all":
	case "manual":
		where += " AND EXISTS(SELECT FROM search_watch_sources s WHERE s.watch_id=w.id AND s.source='manual')"
	case "automatic":
		where += " AND EXISTS(SELECT FROM search_watch_sources s WHERE s.watch_id=w.id AND s.source IN ('app','loop'))"
	default:
		return page, ErrWatchQuery
	}
	exact := ""
	if q.Exact != "" {
		if q.Country == "" || q.Locale == "" || q.Text != "" {
			return page, ErrWatchQuery
		}
		exact = apple.KeywordKey(apple.LowerKeyword(q.Exact, q.Locale))
		if exact == "" {
			return page, ErrWatchQuery
		}
	}
	where += ` AND ($1='' OR w.country=$1) AND ($2='' OR w.locale=$2)
        AND ($3='' OR strpos(w.term,CASE WHEN w.locale='tr' THEN $4 ELSE $3 END)>0)
        AND ($5='' OR w.keyword_key=$5)`
	field, desc := strings.CutPrefix(q.Sort, "-")
	var order, join string
	withPopularity := q.Filters.Popularity.active()
	withDifficulty := q.Filters.Difficulty.active()
	selectedApp := q.Filters.TrackID != 0
	rankJoin := bestRankJoin(selectedApp)
	withRank := q.Filters.Rank.active() || selectedApp
	if q.Sort != "" {
		switch field {
		case "watch_id":
			order = "w.id"
		case "interval_seconds", "next_at":
			order = "w." + field
		case "position":
			order, withRank = "best.position", true
		case "popularity_score":
			order, withPopularity = "pop.score", true
		case "difficulty_score":
			order, withDifficulty = "kd.difficulty_score", true
		default:
			return page, ErrWatchQuery
		}
	} else {
		order = "w.id"
		desc = true
	}
	direction := " ASC NULLS LAST"
	if desc {
		direction = " DESC NULLS LAST"
	}
	// The two smaller consumers need neither a score nor unbounded history.
	fields := watchFields + `,
        best.position, best.name AS rank_app_name, best.track_id::text AS rank_app_id,
        (SELECT count(*) FROM jsonb_array_elements(kd.evidence->'rivals') WITH ORDINALITY AS top(app,position)
         WHERE position<=10 AND app->>'subtitle' IS NULL) AS difficulty_missing_subtitles,
        ARRAY(SELECT source FROM search_watch_sources s WHERE s.watch_id=w.id ORDER BY source) AS sources`
	details := rankJoin + popularityJoin + lastWatchRun + difficultyJoin + " LEFT JOIN http_responses h ON h.attempt_id=r.attempt_id "
	if q.View == "quick" {
		where += ` AND EXISTS(SELECT FROM search_watches o JOIN search_runs a ON a.watch_id=o.id WHERE coalesce(o.alias_of,o.id)=w.id)`
		fields = "w.id AS watch_id,w.term,w.country,w.locale,r.id AS last_run_id"
		details = lastWatchRun
	}
	if exact != "" && q.View == "tracking" {
		fields = "w.id AS watch_id,w.term,w.country,w.locale,w.interval_seconds,w.auto_lookup,w.active"
		details = ""
	}
	if withRank {
		join += rankJoin
	}
	if withPopularity {
		join += popularityJoin
	}
	if withDifficulty {
		join += lastWatchRun + difficultyJoin
	}
	text := strings.TrimSpace(q.Text)
	args := []any{q.Country, q.Locale, apple.LowerKeyword(text, ""), apple.LowerKeyword(text, "tr"), exact, q.Limit, q.Offset}
	// One snapshot for both the count and this page, even when the last
	// matching watch was just hidden. NULL scores always sort last.
	total := "(SELECT count(*) FROM search_watches w WHERE " + where + ")"
	if q.View == "quick" {
		total = "(SELECT count(*) FROM selected)"
	}
	prefix := "WITH "
	base := "SELECT w.id," + order + " AS seq FROM search_watches w " + join + " WHERE " + where
	if selectedApp {
		args = append(args, q.Filters.TrackID)
		// When "unknown rank" is explicit, include only searches where
		// this tracked app is absent, even if another app ranks.
		if q.Filters.Rank.Unknown {
			base += " AND EXISTS (SELECT FROM tracked_apps WHERE track_id=$8 AND active)"
		} else {
			base += " AND best.position IS NOT NULL"
		}
	}
	if q.Filters != (KeywordFilters{}) {
		base += q.Filters.conditions("best.position", &args)
		prefix += "matches AS MATERIALIZED (" + base + "), "
		base = "SELECT w.id, w.seq FROM matches w"
		if q.View != "quick" {
			total = "(SELECT count(*) FROM matches)"
		}
	}
	sql := prefix + "selected AS MATERIALIZED (" + base + " ORDER BY seq" + direction + `,w.id DESC LIMIT $6 OFFSET $7
    ) SELECT ` + total + `,coalesce(json_agg(row_data ORDER BY b.seq` + direction + `,b.id DESC),'[]'::json)
    FROM selected b JOIN LATERAL (
        SELECT ` + fields + ` FROM search_watches w ` + details + ` WHERE w.id=b.id
    ) row_data ON true`
	err = p.QueryRow(ctx, sql, args...).Scan(&page.Total, &page.Items)
	return page, err
}
