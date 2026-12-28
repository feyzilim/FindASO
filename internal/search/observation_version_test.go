package search

import (
	"crypto/rand"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"findaso/migrations"
)

func requireObservationVersionMismatch(t *testing.T, err error) {
	t.Helper()
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23503" || pgErr.ConstraintName != "app_observations_track_version_fkey" {
		t.Fatalf("expected observation/version foreign key violation, got %v", err)
	}
}

func TestObservationVersion(t *testing.T) {
	p := database(t)
	at := time.Date(2026, 5, 1, 9, 0, 0, 0, time.UTC)
	hit := sampleLookup(t, p, at, "US", "en-US", `"trackName":"Notes"`)
	miss := sampleLookup(t, p, at.Add(time.Hour), "US", "en-US", "")

	// Use the previous writer's columns and a distinct primary key. Only
	// the new constraint rejects an existing version from another app.
	_, err := p.Exec(t.Context(), `INSERT INTO app_observations
		(attempt_id,track_id,received_at,country,locale,watch_id,version_id)
		SELECT attempt_id,92,received_at,country,locale,watch_id,version_id
		FROM app_observations WHERE attempt_id=$1 AND track_id=91`, hit)
	requireObservationVersionMismatch(t, err)
	assertDB(t, p, `SELECT count(*)=2 AND bool_and(track_id=91) AND
		count(*) FILTER (WHERE attempt_id=$1 AND version_id IS NOT NULL)=1 AND
		count(*) FILTER (WHERE attempt_id=$2 AND version_id IS NULL)=1 FROM app_observations`, hit, miss)
}

func TestObservationVersionUpgrade(t *testing.T) {
	ctx := t.Context()
	var hit, miss, version int64
	var body []byte
	p := databaseSeeded(t, func(db *pgxpool.Pool) {
		seedDiscoverySchema(t, db, "036_discovery_lookup.sql")
		_, err := db.Exec(ctx, `INSERT INTO apple_storefront_locales
			VALUES ('US','USA','United States','en-US',true,'en_us',current_date);
			INSERT INTO loop_markets(country,locale) VALUES ('US','en-US')`)
		check(t, err)
		at := time.Date(2026, 5, 1, 9, 0, 0, 0, time.UTC)
		hit = sampleLookup(t, db, at, "US", "en-US", `"trackName":"Notes"`)
		miss = sampleLookup(t, db, at.Add(time.Hour), "US", "en-US", "")
		check(t, db.QueryRow(ctx, `SELECT version_id,body_gzip FROM app_observations
			JOIN http_responses USING(attempt_id) WHERE attempt_id=$1`, hit).Scan(&version, &body))

		// 036 accepts this mismatch. A failed upgrade must leave both the
		// evidence and the old schema intact, without guessing a correction.
		_, err = db.Exec(ctx, "UPDATE app_versions SET track_id=92 WHERE id=$1", version)
		check(t, err)
		requireObservationVersionMismatch(t, migrations.Apply(ctx, db, rand.Text()))
		assertDB(t, db, `SELECT to_regclass('app_versions_track_id_id_key') IS NULL
			AND NOT EXISTS (SELECT FROM openaso_migrations WHERE filename>='037')
			AND EXISTS (SELECT FROM app_observations o JOIN app_versions v ON v.id=o.version_id
				JOIN http_responses USING(attempt_id) WHERE attempt_id=$1 AND o.track_id=91
				AND v.id=$2 AND v.track_id=92 AND body_gzip=$3)
			AND EXISTS (SELECT FROM app_observations WHERE attempt_id=$4 AND version_id IS NULL)`,
			hit, version, body, miss)

		// Undo only the fixture corruption before databaseSeeded retries.
		_, err = db.Exec(ctx, "UPDATE app_versions SET track_id=91 WHERE id=$1", version)
		check(t, err)
	})
	assertDB(t, p, `SELECT count(*)=2 AND bool_and(track_id=91) AND
		count(*) FILTER (WHERE attempt_id=$1 AND version_id=$2 AND body_gzip=$3)=1 AND
		count(*) FILTER (WHERE attempt_id=$4 AND version_id IS NULL)=1
		FROM app_observations JOIN http_responses USING(attempt_id)`, hit, version, body, miss)
	// A new observation of the old value must reuse the same version.
	next := sampleLookup(t, p, time.Date(2026, 5, 2, 9, 0, 0, 0, time.UTC), "US", "en-US", `"trackName":"Notes"`)
	assertDB(t, p, "SELECT version_id=$2 FROM app_observations WHERE attempt_id=$1", next, version)
}
