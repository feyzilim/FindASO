package search

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type dashboardApp struct {
	TrackID         int64     `json:"track_id"`
	Name            string    `json:"name"`
	Icon            string    `json:"icon"`
	Version         string    `json:"version"`
	Artist          string    `json:"artist"`
	Genre           string    `json:"genre"`
	UpdatedAt       time.Time `json:"updated_at"`
	Keywords        int64     `json:"keywords"`
	TrackedKeywords int64     `json:"tracked_keywords"`
	RankedKeywords  int64     `json:"ranked_keywords"`
	Top10Keywords   int64     `json:"top_10_keywords"`
	MarketCountry   *string   `json:"market_country"`
	MarketLocale    *string   `json:"market_locale"`
}

// Dashboard reads one local snapshot, releasing the database before writing to the client.
func Dashboard(ctx context.Context, pool *pgxpool.Pool, out io.Writer) error {
	var data struct {
		Counts        json.RawMessage `json:"counts"`
		Countries     json.RawMessage `json:"countries"`
		Recent        json.RawMessage `json:"recent"`
		Apps          []dashboardApp  `json:"apps"`
		LookupTargets json.RawMessage `json:"lookup_targets"`
	}
	opts := pgx.TxOptions{AccessMode: pgx.ReadOnly, IsoLevel: pgx.RepeatableRead}
	err := pgx.BeginTxFunc(ctx, pool, opts, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `
			WITH totals AS (
				SELECT w.country, count(*) AS searches, sum(r.result_count) AS ranks
				FROM search_runs r JOIN search_watches w ON w.id=r.watch_id
				WHERE r.state='done' GROUP BY w.country
			), recent AS (
				SELECT r.id AS run_id, r.watch_id, w.term, w.country, w.locale, r.result_count, r.scheduled_at
				FROM search_runs r JOIN search_watches w ON w.id=r.watch_id
				WHERE r.state='done' ORDER BY r.scheduled_at DESC, r.id DESC LIMIT 100
			), targets AS (
				SELECT track_id, country, locale, active, next_at FROM lookup_targets WHERE active
			)
			SELECT json_build_object(
				'apps', (SELECT count(*) FROM tracked_apps WHERE active),
				'searches', coalesce(sum(searches),0),
				'keywords', (SELECT count(DISTINCT keyword_key) FROM search_watches WHERE alias_of IS NULL),
				'ranks', coalesce(sum(ranks),0),
				'ads', (SELECT count(*) FROM ads_popularity),
				'countries', count(*)),
				coalesce(json_agg(json_build_object('country',country,'searches',searches)
					ORDER BY searches DESC,country),'[]'),
				(SELECT coalesce(json_agg(recent ORDER BY scheduled_at DESC,run_id DESC),'[]') FROM recent),
				(SELECT coalesce(json_agg(targets ORDER BY track_id,country,locale),'[]') FROM targets)
			FROM totals`).Scan(&data.Counts, &data.Countries, &data.Recent, &data.LookupTargets); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, dashboardAppsSQL)
		if err != nil {
			return err
		}
		data.Apps, err = pgx.CollectRows(rows, readDashboardApp)
		return err
	})
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(data)
}

// Count a keyword once per app across markets, after evaluating each market's
// latest successful result. The legacy keywords field counts historical watches.
const dashboardAppsSQL = `
	WITH stats AS (
		SELECT t.track_id, max(seen.received_at) AS last_seen, count(*) AS keywords,
		       count(DISTINCT w.keyword_key) FILTER (WHERE w.active AND w.interval_seconds>0) AS tracked_keywords,
		       count(DISTINCT w.keyword_key) FILTER (WHERE seen.run_id=r.id) AS ranked_keywords,
		       count(DISTINCT w.keyword_key) FILTER (WHERE seen.run_id=r.id AND seen.position<=10) AS top_10_keywords
		` + trackedRankingsFrom + `
		WHERE t.active
		GROUP BY t.track_id
	)
	SELECT t.track_id, coalesce(latest.received_at,t.created_at), v.metadata,
	       coalesce(hit.keywords,0), coalesce(hit.tracked_keywords,0), coalesce(hit.ranked_keywords,0),
	       coalesce(hit.top_10_keywords,0), latest.country, latest.locale
	FROM tracked_apps t
	LEFT JOIN stats hit ON hit.track_id=t.track_id
	LEFT JOIN LATERAL (
		SELECT newest.version_id, newest.received_at, l.country, l.locale
		FROM apple_storefront_locales l
		CROSS JOIN (VALUES ('lookup'),('search')) AS s(source)
		CROSS JOIN LATERAL (
			SELECT o.version_id, o.received_at, o.attempt_id FROM app_observations o
			WHERE o.track_id=t.track_id AND o.country=l.country AND o.locale=l.locale
			  AND o.source=s.source AND o.version_id IS NOT NULL
			ORDER BY o.received_at DESC, o.attempt_id DESC LIMIT 1
		) newest
		ORDER BY newest.received_at DESC, newest.attempt_id DESC LIMIT 1
	) latest ON true
	LEFT JOIN app_versions v ON v.id=latest.version_id
	WHERE t.active
	ORDER BY hit.last_seen DESC NULLS LAST, latest.received_at DESC NULLS LAST, t.track_id`

func readDashboardApp(row pgx.CollectableRow) (dashboardApp, error) {
	var app dashboardApp
	var metadata []byte
	err := row.Scan(&app.TrackID, &app.UpdatedAt, &metadata, &app.Keywords,
		&app.TrackedKeywords, &app.RankedKeywords, &app.Top10Keywords, &app.MarketCountry, &app.MarketLocale)
	if err != nil || metadata == nil {
		return app, err
	}
	// As in catalog.TrackedApps, parse in Go so escaped NULs in provider
	// JSON work. Ignore optional fields that arrived with a non-string type.
	var display struct{ TrackName, ArtworkURL100, Version, ArtistName, PrimaryGenreName string }
	var badType *json.UnmarshalTypeError
	if err := json.Unmarshal(metadata, &display); err != nil && !errors.As(err, &badType) {
		return app, err
	}
	app.Name, app.Icon, app.Version = display.TrackName, display.ArtworkURL100, display.Version
	app.Artist, app.Genre = display.ArtistName, display.PrimaryGenreName
	return app, nil
}
