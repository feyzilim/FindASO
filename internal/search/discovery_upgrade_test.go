package search

import (
	"crypto/sha256"
	"findaso/internal/jobs"
	"fmt"
	"github.com/jackc/pgx/v5"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"

	"findaso/internal/apple"
	"findaso/internal/archive"
)

func seedDiscoverySchema(t *testing.T, db *pgxpool.Pool, last string) {
	t.Helper()
	ctx := t.Context()
	m, err := rivermigrate.New(riverpgxv5.New(db), nil)
	check(t, err)
	_, err = m.Migrate(ctx, rivermigrate.DirectionUp, nil)
	check(t, err)
	_, err = db.Exec(ctx, `CREATE TABLE openaso_migrations (
			filename text PRIMARY KEY, checksum text NOT NULL, applied_at timestamptz DEFAULT now())`)
	check(t, err)
	files, err := filepath.Glob("../../migrations/*.sql")
	check(t, err)
	for _, path := range files {
		name := filepath.Base(path)
		if name > last {
			break
		}
		sql, err := os.ReadFile(path)
		check(t, err)
		_, err = db.Exec(ctx, string(sql))
		check(t, err)
		_, err = db.Exec(ctx, "INSERT INTO openaso_migrations(filename,checksum) VALUES ($1,$2)",
			name, fmt.Sprintf("%x", sha256.Sum256(sql)))
		check(t, err)
	}
}

func TestUpgradeDiscoveryBatches(t *testing.T) {
	ctx := t.Context()
	p := databaseSeeded(t, func(db *pgxpool.Pool) {
		seedDiscoverySchema(t, db, "013_app_discovery.sql")
		_, err := db.Exec(ctx, `
      INSERT INTO apple_storefront_locales VALUES ('US','USA','United States','en-US',true,'en_us',current_date);
      INSERT INTO tracked_apps(track_id) VALUES (91);
      INSERT INTO app_discovery_plans(track_id,country,locale,requested_locale,mode,batch_size,next_at,last_search_count)
        VALUES (91,'US','en-US','','daily',42,now(),12)`)
		check(t, err)
	})
	s, err := New(p, testApple{})
	check(t, err)
	check(t, s.Schedule(ctx))
	assertDB(t, p, `SELECT keyword_limit IS NULL AND batch_size=42 AND last_search_count=12 AND mode='off' AND EXISTS(SELECT FROM discoveries WHERE state='paused' AND legacy->>'mode'='daily')
          AND lookup_run_id IS NULL AND candidate_batches IS NULL FROM app_discovery_plans`)
	d := Discovery{TrackID: 91, Country: "US", Limit: 0}
	check(t, s.ConfigureDiscovery(ctx, "enable", d))
	check(t, s.ConfigureDiscovery(ctx, "disable", d))
	assertDB(t, p, `SELECT keyword_limit=0 AND batch_size=10 FROM app_discovery_plans`)
	// An 013 writer knows only batch_size. Re-upgrading must respect it.
	_, err = p.Exec(ctx, `UPDATE app_discovery_plans SET batch_size=10,mode='daily',next_at=now()`)
	check(t, err)
	assertDB(t, p, `SELECT keyword_limit IS NULL AND batch_size=10 FROM app_discovery_plans`)
	d.Limit = 3
	check(t, s.ConfigureDiscovery(ctx, "enable", d))
	assertDB(t, p, `SELECT keyword_limit=3 AND batch_size=3 FROM app_discovery_plans`)
}

func TestUpgradeDiscoveryLookup(t *testing.T) {
	ctx := t.Context()
	p := databaseSeeded(t, func(db *pgxpool.Pool) {
		seedDiscoverySchema(t, db, "033_search_receipts.sql")
		_, err := db.Exec(ctx, `INSERT INTO apple_storefront_locales VALUES ('US','USA','United States','en-US',true,'en_us',current_date);
			INSERT INTO loop_markets(country,locale) VALUES ('US','en-US');
			INSERT INTO tracked_apps(track_id) VALUES (91)`)
		check(t, err)
		s, err := New(db, testApple{})
		check(t, err)
		tickets, err := s.Catalog.Start(ctx, apple.LookupQuery{IDs: []int64{72, 91}, Country: "US"}, false)
		check(t, err)
		_, err = db.Exec(ctx, `INSERT INTO app_discovery_plans(track_id,country,locale,requested_locale,mode,keyword_limit,next_at,lookup_run_id)
			VALUES (91,'US','en-US','','once',1,now(),$1)`, tickets[0].RunID)
		check(t, err)
	})
	assertDB(t, p, "SELECT state='history' AND legacy->>'lookup_run_id'='1' AND legacy->>'mode'='once' FROM discoveries")
	// Exercise a pre-044 writer restoring its own plan after the migration.
	_, e := p.Exec(ctx, "UPDATE app_discovery_plans SET mode='once',next_at=now(),lookup_run_id=1")
	check(t, e)
	s, err := New(p, testApple{})
	check(t, err)
	// The shared response contains another app, but no observation of 91's title.
	completeDiscoveryLookup(t, s, 1, `{"resultCount":1,"results":[{"trackId":72,"kind":"software","trackName":"Calendar"}]}`)
	check(t, s.scheduleDiscovery(ctx))
	assertDiscoveryLookupStatus(t, s, "empty")
	assertDB(t, p, `SELECT mode='off' AND NOT missing_title AND (SELECT count(*)=1 FROM lookup_runs)
		AND NOT EXISTS(SELECT FROM search_runs) FROM app_discovery_plans`)
}

func TestUpgradeDiscoveryLookupBackoff(t *testing.T) {
	ctx := t.Context()
	p := databaseSeeded(t, func(db *pgxpool.Pool) {
		seedDiscoverySchema(t, db, "033_search_receipts.sql")
		_, err := db.Exec(ctx, `INSERT INTO apple_storefront_locales VALUES ('US','USA','United States','en-US',true,'en_us',current_date);
			INSERT INTO loop_markets(country,locale) VALUES ('US','en-US');
			INSERT INTO tracked_apps(track_id) VALUES (72),(73),(91)`)
		check(t, err)
		s, err := New(db, testApple{})
		check(t, err)
		// Apps 72 and 73 joined the pending batch. For 73 a poll left a
		// timestamp 2s after the failure. Only 91 clearly joined in backoff.
		failedAt := time.Now().Add(-time.Minute)
		run, _ := failedLookup(t, s, apple.LookupQuery{IDs: []int64{72, 73, 91}, Country: "US"},
			archive.Response{Status: 400, ReceivedAt: failedAt, ErrorMessage: "HTTP 400"})
		_, err = db.Exec(ctx, `UPDATE lookup_targets SET next_at=$1 WHERE run_id=$2`, failedAt.Add(time.Hour), run)
		check(t, err)
		_, err = db.Exec(ctx, `INSERT INTO app_discovery_plans(track_id,country,locale,requested_locale,mode,keyword_limit,next_at,lookup_run_id)
			SELECT app.id,'US','en-US','','once',1,CASE app.id WHEN 72 THEN $2::timestamptz-interval '1 second'
				WHEN 73 THEN $2::timestamptz+interval '2 seconds' ELSE clock_timestamp() END,r.id
			FROM lookup_runs r CROSS JOIN unnest(r.ids) AS app(id) WHERE r.id=$1`, run, failedAt)
		check(t, err)
	})
	assertDB(t, p, "SELECT count(*)=3 AND bool_and(state='history') FROM discoveries")
	// Replay the old writer to retain the backoff regression coverage.
	_, e := p.Exec(ctx, "UPDATE app_discovery_plans p SET mode='once',next_at=(d.legacy->>'next_at')::timestamptz,lookup_run_id=(d.legacy->>'lookup_run_id')::bigint,lookup_status=d.legacy->>'lookup_status' FROM discoveries d WHERE p.track_id=d.track_id")
	check(t, e)
	s, err := New(p, testApple{})
	check(t, err)
	for range 2 {
		check(t, s.scheduleDiscovery(ctx))
	}
	assertDB(t, p, `SELECT count(*)=2 AND bool_and(mode='off' AND lookup_status='failed' AND NOT missing_title)
		FROM app_discovery_plans WHERE track_id IN (72,73)`)
	assertDB(t, p, `SELECT p.mode='once' AND p.lookup_status='deferred' AND p.lookup_run_id IS NULL
		AND p.next_at=t.next_at AND p.last_planned_at IS NULL AND NOT p.missing_title
		FROM app_discovery_plans p JOIN lookup_targets t USING(track_id,country,locale) WHERE p.track_id=91`)
	_, err = p.Exec(ctx, `UPDATE lookup_targets SET next_at=now() WHERE track_id=91;
		UPDATE app_discovery_plans SET next_at=now() WHERE track_id=91`)
	check(t, err)
	check(t, s.scheduleDiscovery(ctx))
	assertDB(t, p, `SELECT count(*)=2 AND count(*) FILTER(WHERE id=1 AND state='failed' AND attempt_id IS NOT NULL)=1
		AND count(*) FILTER(WHERE state='queued' AND ids=ARRAY[91]::bigint[])=1 FROM lookup_runs`)
}

func TestUpgradeAppDiscovery(t *testing.T) {
	ctx := t.Context()
	var owner *pgxpool.Pool
	var runID, jobID, adsID int64
	// Build the previous schema in the isolated test database. databaseSeeded
	// then runs the current migration twice and returns the restricted role.
	p := databaseSeeded(t, func(db *pgxpool.Pool) {
		owner = db
		seedDiscoverySchema(t, db, "012_discovery.sql")
		_, err := db.Exec(ctx, `
            INSERT INTO apple_storefront_locales VALUES ('US','USA','United States','en-US',true,'en_us',current_date);
			INSERT INTO tracked_apps(track_id) VALUES (72),(91),(99);
			INSERT INTO discovery_plans(country,locale,mode,batch_size,next_at)
			VALUES ('US','en-US','daily',10,now()-interval '1 minute')`)
		check(t, err)

		// Preserve a genuine pending River job without starting workers.
		s, err := New(db, nil)
		check(t, err)
		ticket, err := legacyQueuedSearch(t, s, apple.Query{Term: "PDF Scanner", Country: "US"})
		check(t, err)
		runID = ticket.RunID
		check(t, db.QueryRow(ctx, "SELECT job_id FROM search_runs WHERE id=$1", runID).Scan(&jobID))
		report, err := s.Ads.Fetch(ctx, adsFetcher(func() (apple.AdsResponse, error) {
			return apple.AdsResponse{Response: apple.Response{Status: 200, Body: []byte(adsPage)}}, nil
		}), 1, testAdsToken, adsQuery)
		check(t, err)
		adsID = report.RunID
		check(t, s.Ads.Process(ctx, adsID))
		_, err = db.Exec(ctx, `INSERT INTO discovery_searches(run_id,reason,suggested_for,ads_run_id,score)
			VALUES ($1,'title_ads',ARRAY[72,91]::bigint[],$2,74)`, runID, adsID)
		check(t, err)
	})

	s, err := New(p, testApple{})
	check(t, err)
	check(t, s.Schedule(ctx))
	assertDB(t, owner, `SELECT count(*)=1 AND bool_and(mode='off' AND next_at IS NULL) FROM discovery_plans`)
	assertDB(t, owner, `SELECT count(*)=1 AND bool_and(run_id=$1 AND suggested_for=ARRAY[72,91]::bigint[]
		AND ads_run_id=$2 AND score=74 AND reason='title_ads') FROM discovery_searches`, runID, adsID)
	assertDB(t, p, `SELECT array_agg(d.track_id ORDER BY d.track_id)=ARRAY[72,91]::bigint[]
		AND count(*) FILTER (WHERE d.run_id=$1 AND d.ads_run_id=$2 AND d.score=74
			AND d.reason='title_ads' AND d.discovered_at=r.scheduled_at)=2
		FROM app_discovery_searches d JOIN search_runs r ON r.id=d.run_id`, runID, adsID)
	assertDB(t, p, `SELECT NOT EXISTS(SELECT FROM app_discovery_plans)
		AND NOT EXISTS(SELECT FROM lookup_runs) AND (SELECT count(*)=1 FROM search_runs)
		AND EXISTS(SELECT FROM search_runs r JOIN river_job j ON j.id=r.job_id
			WHERE r.id=$1 AND r.state='queued' AND j.id=$2 AND j.kind='search_fetch'
			AND j.state='available' AND (j.args->>'run_id')::bigint=$1)`, runID, jobID)
}

// Pre-031 schemas have no request provenance. Use the same real fetch job
// and watch insertion as those versions, without writing a newer table.
func legacyQueuedSearch(t *testing.T, s *Service, query apple.Query) (Ticket, error) {
	t.Helper()
	ctx := t.Context()
	q, err := query.Resolve()
	if err != nil {
		return Ticket{}, err
	}
	var ticket Ticket
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		id, err := insertWatch(ctx, tx, q, query.Locale)
		if err != nil {
			return err
		}
		ticket, err = s.enqueueSearch(ctx, tx, id, time.Now(), query.Locale, q.Language, false, jobs.SearchPriority, false)
		return err
	})
	return ticket, err
}
