package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"findaso/internal/jobs"
)

// TrackedApp is a local selection. The optional display name on list comes
// from an existing observation and is never written to the membership table.
type TrackedApp struct {
	TrackID   int64     `json:"track_id"`
	Active    bool      `json:"active"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	Name      string    `json:"name,omitempty" db:"-"`
}

// TrackApps validates the entire batch before taking locks in a stable order.
// Re-adding an active app does not rewrite its row or reset its timestamps.
func TrackApps(ctx context.Context, pool jobs.CommandDB, ids []int64) ([]TrackedApp, error) {
	ids = slices.Clone(ids)
	slices.Sort(ids)
	ids = slices.Compact(ids)
	if len(ids) == 0 || ids[0] <= 0 {
		return nil, errors.New("expected one or more positive Apple track IDs")
	}
	var apps []TrackedApp
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO tracked_apps (track_id)
			SELECT id FROM unnest($1::bigint[]) AS ids(id) ORDER BY id
			ON CONFLICT (track_id) DO UPDATE SET active=true, updated_at=clock_timestamp()
			WHERE NOT tracked_apps.active`, ids)
		if err != nil {
			return err
		}
		// A new snapshot includes concurrently inserted IDs that we just locked.
		rows, err := tx.Query(ctx, `SELECT track_id,active,created_at,updated_at
			FROM tracked_apps WHERE track_id=ANY($1) ORDER BY track_id`, ids)
		if err != nil {
			return err
		}
		apps, err = pgx.CollectRows(rows, pgx.RowToStructByPos[TrackedApp])
		return err
	})
	if err != nil {
		return nil, err
	}
	return apps, nil
}

func UntrackApp(ctx context.Context, pool jobs.CommandDB, id int64) (TrackedApp, error) {
	var app TrackedApp
	err := pool.QueryRow(ctx, `
		UPDATE tracked_apps SET active=false,
			updated_at=CASE WHEN active THEN clock_timestamp() ELSE updated_at END
		WHERE track_id=$1 RETURNING track_id,active,created_at,updated_at`, id).
		Scan(&app.TrackID, &app.Active, &app.CreatedAt, &app.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return app, fmt.Errorf("app %d is not in the tracking list", id)
	}
	return app, err
}

// TrackedApps includes IDs with no observations. Missing Lookup entries do
// not erase the last name returned by Apple.
func TrackedApps(ctx context.Context, pool *pgxpool.Pool) ([]TrackedApp, error) {
	// app_latest orders receipts within each (country, locale, source).
	// Read at most one candidate from each instead of sorting years of history.
	rows, err := pool.Query(ctx, `
		SELECT t.track_id,t.active,t.created_at,t.updated_at,v.metadata
		FROM tracked_apps t
		LEFT JOIN LATERAL (
			SELECT newest.version_id
			FROM apple_storefront_locales l
			CROSS JOIN (VALUES ('lookup'),('search')) AS s(source)
			CROSS JOIN LATERAL (
				SELECT o.version_id,o.received_at,o.attempt_id
				FROM app_observations o
				WHERE o.track_id=t.track_id AND o.country=l.country AND o.locale=l.locale
				  AND o.source=s.source AND o.version_id IS NOT NULL
				ORDER BY o.received_at DESC,o.attempt_id DESC LIMIT 1
			) newest
			ORDER BY newest.received_at DESC,newest.attempt_id DESC LIMIT 1
		) last_seen ON true
		LEFT JOIN app_versions v ON v.id=last_seen.version_id
		WHERE t.active ORDER BY t.track_id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (TrackedApp, error) {
		var app TrackedApp
		var metadata []byte
		err := row.Scan(&app.TrackID, &app.Active, &app.CreatedAt, &app.UpdatedAt, &metadata)
		if err == nil && metadata != nil {
			// Parse only the name in Go. Other JSON fields may include escaped NULs.
			var display struct {
				Name string `json:"trackName"`
			}
			err = json.Unmarshal(metadata, &display)
			app.Name = display.Name
		}
		return app, err
	})
}

// MembershipScope freezes the plans affected by a membership removal.
func MembershipScope(ctx context.Context, db jobs.CommandDB, id int64) (json.RawMessage, error) {
	var raw json.RawMessage
	e := db.QueryRow(ctx, `SELECT json_build_object('app_id',t.track_id,'active',t.active,'updated_at',t.updated_at,
 'plans',(SELECT json_agg(json_build_array(country,locale,mode,use_ai) ORDER BY country,locale)
 FROM app_discovery_plans WHERE track_id=t.track_id AND mode<>'off'))
 FROM tracked_apps t WHERE track_id=$1 FOR UPDATE`, id).Scan(&raw)
	return raw, e
}
