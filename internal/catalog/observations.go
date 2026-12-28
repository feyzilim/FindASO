package catalog

import (
	"context"
	"crypto/sha256"
	"errors"
	"maps"
	"slices"

	"github.com/jackc/pgx/v5"

	"findaso/internal/apple"
)

// Observe joins the caller's run transaction. Search snapshots belong to a
// canonical watch. For Lookup, every requested ID gets a row, even when the
// app was absent from that particular response.
func Observe(ctx context.Context, tx pgx.Tx, attemptID int64, country, locale string, watchID int64, ids []int64, apps []apple.Result) error {
	if watchID < 0 || (watchID == 0) != (len(ids) > 0) {
		return errors.New("expected a search watch or requested lookup IDs")
	}
	objects := make(map[int64][]byte, max(len(ids), len(apps)))
	for _, id := range ids {
		objects[id] = nil
	}
	for _, app := range apps {
		previous, expected := objects[app.TrackID]
		if watchID == 0 && (!expected || previous != nil) {
			return errors.New("unexpected or repeated lookup ID")
		}
		if len(app.Raw) == 0 {
			return errors.New("missing app metadata")
		}
		// If Search repeats an ID, the ranking table retains every occurrence.
		// The first occurrence describes this app for this single observation.
		if previous == nil {
			objects[app.TrackID] = app.Raw
		}
	}
	if len(objects) == 0 {
		return nil
	}
	keys := slices.Sorted(maps.Keys(objects))
	hashes := make([][]byte, len(keys))
	bodies := make([]string, len(keys))
	for i, id := range keys {
		if raw := objects[id]; raw != nil {
			sum := sha256.Sum256(raw)
			hashes[i], bodies[i] = sum[:], string(raw)
		}
	}
	// Order inserts to avoid deadlocks on overlapping batches. A separate
	// statement sees a conflicting version committed by a concurrent worker.
	if _, err := tx.Exec(ctx, `
		INSERT INTO app_versions (track_id,body_sha256,metadata)
		SELECT id,sha,body::json FROM unnest($1::bigint[],$2::bytea[],$3::text[]) x(id,sha,body)
		WHERE sha IS NOT NULL ORDER BY id
		ON CONFLICT (track_id,body_sha256) DO NOTHING`, keys, hashes, bodies); err != nil {
		return err
	}
	args := []any{keys, hashes, attemptID, country, locale, watchID}
	tag, err := tx.Exec(ctx, `
		INSERT INTO app_observations (attempt_id,track_id,received_at,country,locale,watch_id,version_id)
		SELECT h.attempt_id,x.id,h.received_at,$4,$5,nullif($6::bigint,0),v.id
		FROM unnest($1::bigint[],$2::bytea[]) x(id,sha)
		JOIN http_responses h ON h.attempt_id=$3 AND h.status=200 AND h.error_message=''
		JOIN http_attempts a ON a.id=h.attempt_id
		LEFT JOIN app_versions v ON v.track_id=x.id AND v.body_sha256=x.sha
		WHERE (x.sha IS NULL OR v.id IS NOT NULL)
		  AND CASE WHEN $6::bigint=0 THEN EXISTS (
				SELECT 1 FROM lookup_runs r WHERE r.id=a.lookup_run_id
				  AND r.country=$4 AND r.locale=$5 AND r.ids=$1::bigint[])
			ELSE EXISTS (
				SELECT 1 FROM search_runs r JOIN search_watches w ON w.id=r.watch_id
				WHERE r.id=a.run_id AND coalesce(w.alias_of,w.id)=$6::bigint
				  AND w.country=$4 AND w.locale=$5) END
		  AND NOT EXISTS (SELECT 1 FROM app_observations WHERE attempt_id=$3)
		ORDER BY x.id ON CONFLICT DO NOTHING`, args...)
	if err != nil || tag.RowsAffected() == int64(len(keys)) {
		return err
	}
	// An archived replay may confirm existing observations but must not
	// silently replace a series, add a new ID or turn a missing ID into a hit.
	// Historical rows retain the watch ID from before a schedule merge.
	var same bool
	err = tx.QueryRow(ctx, `
		SELECT count(*)=cardinality($1::bigint[]) AND coalesce(bool_and(x.id IS NOT NULL AND
			o.country=$4 AND o.locale=$5 AND coalesce(w.alias_of,o.watch_id,0)=$6::bigint AND
			v.body_sha256 IS NOT DISTINCT FROM x.sha), false)
		FROM app_observations o LEFT JOIN app_versions v ON v.id=o.version_id
		LEFT JOIN search_watches w ON w.id=o.watch_id
		LEFT JOIN unnest($1::bigint[],$2::bytea[]) x(id,sha) ON x.id=o.track_id
		WHERE o.attempt_id=$3`, args...).Scan(&same)
	if err != nil {
		return err
	}
	if !same {
		return errors.New("archived response and app observations do not match")
	}
	return nil
}
