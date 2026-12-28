package search

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"findaso/internal/apple"
	"findaso/internal/archive"
	"findaso/internal/catalog"
)

func TestUpgradeLegacySearches(t *testing.T) {
	ctx := t.Context()
	// databaseSeeded runs the current migrator twice after this fixture.
	p := databaseSeeded(t, func(owner *pgxpool.Pool) {
		_, err := owner.Exec(ctx, `CREATE TABLE openaso_migrations (
			filename text PRIMARY KEY, checksum text NOT NULL, applied_at timestamptz DEFAULT now())`)
		check(t, err)
		for _, file := range []string{"001_archive.sql", "002_search.sql"} {
			sql, err := os.ReadFile("../../migrations/" + file)
			check(t, err)
			_, err = owner.Exec(ctx, string(sql))
			check(t, err)
			_, err = owner.Exec(ctx, "INSERT INTO openaso_migrations(filename,checksum) VALUES ($1,$2)",
				file, fmt.Sprintf("%x", sha256.Sum256(sql)))
			check(t, err)
		}

		// The smaller watch has the newest observation. Its history must still
		// satisfy a request for the larger watch after schedules are merged.
		_, err = owner.Exec(ctx, `
			INSERT INTO search_watches(term,country,language,result_limit,interval_seconds,active,next_at) VALUES
				('Budget','AT','',10,21600,true,now()+interval '5 hours'),
				('Budget','AT','',50,21600,true,now()+interval '2 hours'),
				('Budget','AQ','',50,21600,true,now()),
				('Budget','TR','en_us',50,21600,true,now());
			INSERT INTO search_runs(watch_id,scheduled_at) VALUES
				(1,now()-interval '1 hour'), (2,now()-interval '4 hours');
			INSERT INTO http_attempts(run_id,url,started_at)
				SELECT r.id,'https://itunes.apple.com/search?term=Budget&country=AT&limit='||w.result_limit,r.scheduled_at
				FROM search_runs r JOIN search_watches w ON w.id=r.watch_id ORDER BY r.id;`)
		check(t, err)
		var compressed bytes.Buffer
		z := gzip.NewWriter(&compressed)
		_, err = z.Write([]byte(page))
		check(t, err)
		check(t, z.Close())
		sum := sha256.Sum256([]byte(page))
		_, err = owner.Exec(ctx, `INSERT INTO http_responses
			SELECT id,started_at+interval '1 second',200,'application/json',$1,$2,'' FROM http_attempts`,
			compressed.Bytes(), sum[:])
		check(t, err)
		_, err = owner.Exec(ctx, `
			UPDATE search_runs r SET state='done',attempt_id=a.id,result_count=2 FROM http_attempts a WHERE a.run_id=r.id;
			INSERT INTO search_results SELECT id,1,91,'Not','','' FROM search_runs;
			INSERT INTO search_results SELECT id,2,72,'','','Dev' FROM search_runs;
			INSERT INTO search_runs(watch_id,scheduled_at) VALUES (2,now()),(3,now());`)
		check(t, err)
	})

	for name, query := range map[string]string{
		"alias": `SELECT count(*)=1 FROM search_watches
			WHERE id=1 AND alias_of=2 AND NOT active AND next_at IS NULL`,
		"schedule": `SELECT count(*)=1 FROM search_watches
			WHERE id=2 AND alias_of IS NULL AND country='AT' AND locale='de-DE'
			AND active AND interval_seconds=86400 AND scheduled_limit=50
			AND next_at=(SELECT reuse_until FROM search_runs WHERE id=1)`,
		"unavailable": `SELECT count(*)=2 FROM search_watches
			WHERE id IN (3,4) AND NOT active AND next_at IS NULL AND locale IS NULL`,
		"old measurements": `SELECT count(*)=2 FROM search_runs r
			JOIN http_responses h ON h.attempt_id=r.attempt_id
			WHERE r.id=r.watch_id AND r.state='done' AND r.language='' AND r.requested_locale IS NULL
			AND (r.id,r.result_limit) IN ((1,10),(2,50)) AND h.fresh_until IS NULL
			AND r.reuse_until=h.received_at+interval '24 hours'`,
		"lookup disabled by default": `SELECT NOT EXISTS(SELECT FROM search_watches WHERE auto_lookup)
            AND NOT EXISTS(SELECT FROM search_runs WHERE auto_lookup)`,
		"superseded jobs": `SELECT count(*)=2 FROM search_runs WHERE id IN (3,4) AND state='failed'`,
	} {
		var ok bool
		check(t, p.QueryRow(ctx, query).Scan(&ok))
		if !ok {
			t.Fatalf("migration did not preserve expected %s", name)
		}
	}
	s, err := New(p, nil)
	check(t, err)
	// Both historical IDs must resolve to the same ranking even before
	// any Search run is replayed into the newer catalog.
	_, err = catalog.TrackApps(ctx, p, []int64{91})
	check(t, err)
	if ranks := readTrackedRanks(t, s, 91); len(ranks) != 1 || ranks[0].RunID != 1 ||
		ranks[0].Limit != 10 || string(ranks[0].Position) != "1" {
		t.Fatal("legacy rankings split or replaced", ranks)
	}
	var summary bytes.Buffer
	check(t, Dashboard(ctx, p, &summary))
	var dashboard struct{ Apps []dashboardApp }
	check(t, json.Unmarshal(summary.Bytes(), &dashboard))
	if len(dashboard.Apps) != 1 || dashboard.Apps[0].TrackedKeywords != 1 ||
		dashboard.Apps[0].RankedKeywords != 1 || dashboard.Apps[0].Top10Keywords != 1 {
		t.Fatal("merged watches must count once", dashboard)
	}
	check(t, s.Schedule(ctx))
	if _, err := s.Refresh(ctx, 3); err == nil {
		t.Fatal("unlisted storefront allowed manual refresh")
	}
	for _, id := range []int64{1, 2} {
		rec, err := archive.Load(ctx, p, id)
		check(t, err)
		if string(rec.Body) != page {
			t.Fatal("historical response changed")
		}
		check(t, s.Process(ctx, id)) // Verify both original ranking sequences.
	}
	q := apple.Query{Term: "budget", Country: "AT", Locale: "de-DE"}
	if _, err := s.Start(ctx, q, Options{Every: 6 * time.Hour}); err == nil {
		t.Fatal("accepted legacy six-hour interval")
	}
	ticket, err := s.Start(ctx, q, Options{})
	check(t, err)
	var result bytes.Buffer
	check(t, TicketResults(ctx, p, &result, ticket))
	var metadata struct {
		Limit   int               `json:"result_limit"`
		Results []json.RawMessage `json:"results"`
	}
	check(t, json.Unmarshal(result.Bytes(), &metadata))
	if metadata.Limit != 10 || len(metadata.Results) == 0 {
		t.Fatalf("legacy depth rewritten: %s", result.String())
	}
	refresh, err := s.Refresh(ctx, 1)
	check(t, err)
	for _, got := range []Ticket{ticket, refresh} {
		if got.WatchID != 2 || got.RunID != 1 || got.Source != "archive" || got.ReuseUntil.IsZero() {
			t.Fatalf("expected latest archived observation via merged schedule, got %+v", got)
		}
	}
	var jobs, runs int
	check(t, p.QueryRow(ctx, "SELECT (SELECT count(*) FROM river_job), (SELECT count(*) FROM search_runs)").Scan(&jobs, &runs))
	if jobs != 0 || runs != 4 {
		t.Fatalf("unexpected work after upgrade: %d jobs, %d runs", jobs, runs)
	}
}
