package search

import (
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"findaso/internal/apple"
	"findaso/internal/archive"
	"findaso/internal/catalog"
)

func TestMergedWatchObservationReplay(t *testing.T) {
	ctx := t.Context()
	var runs, attempts [3]int64
	response := func(track int64, version string) []byte {
		return []byte(fmt.Sprintf(`{"resultCount":1,"results":[{"trackId":%d,"version":%q}]}`, track, version))
	}
	p := databaseSeeded(t, func(db *pgxpool.Pool) {
		seedDiscoverySchema(t, db, "014_discovery_batches.sql")
		_, err := db.Exec(ctx, `INSERT INTO apple_storefront_locales VALUES ('TR','TUR','Türkiye','tr',true,'tr_tr',current_date);
			INSERT INTO search_watches(term,country,language,result_limit,interval_seconds,active,next_at,
			    keyword_key,locale,requested_locale,scheduled_limit)
			VALUES ('iş','TR','tr_tr',200,0,false,NULL,'iş','tr','tr',200),
			       ('İŞ','TR','tr_tr',200,86400,true,now()+interval '1 day','i̇ş','tr','tr',200),
			       ('kitap','TR','tr_tr',200,0,false,NULL,'kitap','tr','tr',200)`)
		check(t, err)
		// In 014 each spelling had its own series. Only the full history
		// reveals the intervening version after 015 merges these watches.
		for i, sample := range []struct {
			watch   int64
			version string
		}{{1, "A"}, {2, "B"}, {1, "A"}} {
			at := time.Date(2020, 1, i+1, 0, 0, 0, 0, time.UTC)
			body := response(91, sample.version)
			check(t, pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
				if err := tx.QueryRow(ctx, `INSERT INTO search_runs(watch_id,scheduled_at)
					VALUES($1,$2) RETURNING id`, sample.watch, at).Scan(&runs[i]); err != nil {
					return err
				}
				attempt, err := archive.Begin(ctx, tx, runs[i], "https://example.invalid/search")
				if err != nil {
					return err
				}
				attempts[i] = attempt
				if err = archive.Save(ctx, tx, attempt, archive.Response{Status: 200, Body: body, ReceivedAt: at}); err != nil {
					return err
				}
				apps, err := apple.Parse(body)
				if err != nil {
					return err
				}
				if _, err = tx.Exec(ctx, `UPDATE search_runs SET state='processing',attempt_id=$1,
					reuse_until=scheduled_at+interval '24 hours' WHERE id=$2`, attempt, runs[i]); err != nil {
					return err
				}
				if err = storeRanks(ctx, tx, runs[i], "processing", apps); err != nil {
					return err
				}
				return catalog.Observe(ctx, tx, attempt, "TR", "tr", sample.watch, nil, apps)
			}))
		}
	})
	assertDB(t, p, "SELECT alias_of=2 FROM search_watches WHERE id=1")
	s, err := New(p, testApple{})
	check(t, err)
	for range 2 {
		for _, run := range runs {
			check(t, s.Process(ctx, run))
		}
	}
	_, err = catalog.TrackApps(ctx, p, []int64{91})
	check(t, err)
	merged, _ := firstPage(t, s, "", 10, 0, 1)
	if len(merged) != 1 || merged[0].Run != runs[0] || merged[0].Term != "iş" {
		t.Fatal(merged)
	}
	for _, watch := range []int64{1, 2} {
		h, err := catalog.Changes(ctx, p, 91, "TR", "tr", watch, "version")
		check(t, err)
		if h.Observations != 3 || len(h.Changes) != 2 || h.Changes[0].PreviousAttemptID != attempts[0] ||
			h.Changes[0].AttemptID != attempts[1] || h.Changes[1].AttemptID != attempts[2] ||
			h.Changes[0].After.Value != "B" || h.Changes[1].After.Value != "A" {
			t.Fatal(h)
		}
	}
	for _, tc := range []struct {
		watch, track             int64
		version, country, locale string
	}{
		{2, 91, "B", "TR", "tr"},
		{2, 92, "A", "TR", "tr"},
		{3, 91, "A", "TR", "tr"},
		{2, 91, "A", "TR", "en-GB"},
		{2, 91, "A", "GB", "tr"},
	} {
		apps, err := apple.Parse(response(tc.track, tc.version))
		check(t, err)
		err = pgx.BeginFunc(ctx, p, func(tx pgx.Tx) error {
			return catalog.Observe(ctx, tx, attempts[0], tc.country, tc.locale, tc.watch, nil, apps)
		})
		if err == nil || err.Error() != "archived response and app observations do not match" {
			t.Fatalf("expected replay mismatch for %+v, got %v", tc, err)
		}
	}
	assertDB(t, p, `SELECT array_agg(watch_id ORDER BY attempt_id)=ARRAY[1,2,1]::bigint[]
		AND (SELECT count(*)=3 FROM search_results) AND (SELECT count(*)=2 FROM app_versions)
		AND (SELECT count(*)=3 FROM http_responses) AND NOT EXISTS(SELECT FROM river_job)
		FROM app_observations`)
	tickets, err := s.LookupSearch(ctx, runs[0])
	check(t, err)
	if len(tickets) != 1 || tickets[0].TrackID != 91 {
		t.Fatal(tickets)
	}
}
