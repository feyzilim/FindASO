package search

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"

	"findaso/internal/catalog"
)

func planManyTerms(t *testing.T, s *Service, d Discovery, mode string) {
	t.Helper()
	ctx := t.Context()
	_, err := catalog.TrackApps(ctx, s.pool, []int64{d.TrackID})
	check(t, err)
	check(t, s.ConfigureDiscovery(ctx, mode, d))
	check(t, s.Schedule(ctx))
	var terms []string
	for i := range 67 {
		terms = append(terms, fmt.Sprintf("Keyword%03d", i))
	}
	completeDiscoveryLookup(t, s, 1, fmt.Sprintf(`{"resultCount":1,"results":[{"trackId":%d,"kind":"software","trackName":%q}]}`, d.TrackID, strings.Join(terms, ":")))
	p, err := s.PreviewDiscovery(ctx, d)
	check(t, err)
	if len(p.Candidates) != 67 && (d.Limit == 0 || len(p.Candidates) != d.Limit) {
		t.Fatalf("unexpected preview size %d", len(p.Candidates))
	}
	check(t, s.Schedule(ctx))
}

func TestDiscoveryBatchRecovery(t *testing.T) {
	ctx := t.Context()
	for _, tc := range []struct {
		name, mode   string
		limit, total int
	}{{"finite", "once", 53, 53}, {"unlimited", "enable", 0, 67}} {
		t.Run(tc.name, func(t *testing.T) {
			s := lookupSearchService(t)
			d := Discovery{91, "BR", "pt-BR", tc.limit}
			planManyTerms(t, s, d, tc.mode)
			assertDB(t, s.pool, `SELECT candidate_count=$1 AND processed_count=10 AND current_search_count=10
       AND batch_cursor=1 AND lookup_run_id=1 AND last_planned_at IS NULL
       AND (SELECT count(*)=10 FROM app_discovery_searches) FROM app_discovery_plans`, tc.total)
			check(t, s.ConfigureDiscovery(ctx, tc.mode, d))
			changed := d
			changed.Limit = 5
			if s.ConfigureDiscovery(ctx, tc.mode, changed) == nil {
				t.Fatal("replaced staged pass")
			}
			// A full backlog throttles admission across restarts and ticks.
			s, err := New(s.pool, testApple{fetchFunc: s.apple.Fetch})
			check(t, err)
			for range 2 {
				check(t, s.Schedule(ctx))
			}
			assertDB(t, s.pool, `SELECT count(*)=10 FROM search_runs`)
			// Drain small batches deterministically without contacting Apple.
			for done := 10; done < tc.total; done += 10 {
				for i := done - 9; i <= done; i++ {
					_, err = s.Cancel(ctx, int64(i))
					check(t, err)
				}
				var wg sync.WaitGroup
				for range 3 {
					wg.Go(func() {
						if e := s.scheduleDiscovery(ctx); e != nil {
							t.Error(e)
						}
					})
				}
				wg.Wait()
				assertDB(t, s.pool, `SELECT count(*)=$1 AND count(distinct watch_id)=$1 FROM search_runs`, min(done+10, tc.total))
			}
			assertDB(t, s.pool, `SELECT last_search_count=$1 AND candidate_batches IS NULL AND lookup_run_id IS NULL
       AND candidate_count=0 AND processed_count=0 AND current_search_count=0
       AND (SELECT count(*)=$1 FROM app_discovery_searches)
       AND (SELECT count(*)=1 FROM lookup_runs) FROM app_discovery_plans`, tc.total)
			if tc.limit == 0 {
				assertDB(t, s.pool, `SELECT mode='daily' AND next_at>now()+interval '23 hours' FROM app_discovery_plans`)
			} else {
				assertDB(t, s.pool, `SELECT mode='off' AND next_at IS NULL FROM app_discovery_plans`)
			}
			p, err := s.PreviewDiscovery(ctx, d)
			check(t, err)
			if len(p.Candidates) != 67-tc.total {
				t.Fatal("wrong remaining candidate count", len(p.Candidates))
			}
			var out bytes.Buffer
			d.Limit = 50
			check(t, s.DiscoveryHistoryPage(ctx, d, 50, 0, &out))
			var rows []struct {
				ID int64 `json:"run_id"`
			}
			check(t, json.Unmarshal(out.Bytes(), &rows))
			var older bytes.Buffer
			check(t, s.DiscoveryHistoryPage(ctx, d, 0, int64(tc.total-49), &older))
			if !bytes.Equal(older.Bytes(), out.Bytes()) {
				t.Fatal("before returned wrong page")
			}
			if len(rows) != tc.total-50 || rows[len(rows)-1].ID != 1 {
				t.Fatal(rows)
			}
			// Pin the first visible run and jump past intervening pages.
			d.Limit = 10
			var numbered struct {
				Total int
				Items []struct {
					ID int64 `json:"run_id"`
				}
			}
			out.Reset()
			check(t, s.NumberedDiscoveryHistory(ctx, d, 30, 50, "", KeywordFilters{}, &out))
			check(t, json.Unmarshal(out.Bytes(), &numbered))
			if numbered.Total != 50 || len(numbered.Items) != 10 || numbered.Items[0].ID != 20 || numbered.Items[9].ID != 11 {
				t.Fatal(numbered)
			}
			// Make an entry outside the default first page the highest score.
			_, err = s.pool.Exec(ctx, `UPDATE keyword_candidates SET discovery_score=100-run_id WHERE run_id IS NOT NULL`)
			check(t, err)
			// New rankings sort the same integer the panel displays, including
			// a real zero before missing measurements in either direction.
			_, err = s.pool.Exec(ctx, `INSERT INTO search_difficulty(run_id,formula,difficulty,difficulty_max,evidence)
                SELECT id,2,0,41,jsonb_build_object('rivals',jsonb_agg(jsonb_build_object(
                    'track_id',i,'competition',CASE id WHEN 1 THEN 7 ELSE 0 END) ORDER BY i))
                FROM search_runs CROSS JOIN generate_series(1,10) i WHERE id IN (1,2) GROUP BY id`)
			check(t, err)
			d.Limit = 1
			zero, n := 0, 98
			out.Reset()
			check(t, s.FilteredDiscoveryHistoryPage(ctx, d, 0, 0, "position", KeywordFilters{Difficulty: MetricRange{Max: &zero}, Discovery: MetricRange{Min: &n}, Rank: MetricRange{Unknown: true}}, &out))
			check(t, json.Unmarshal(out.Bytes(), &rows))
			if len(rows) != 1 || rows[0].ID != 2 {
				t.Fatal(rows)
			}
			for _, offset := range []int{0, 5} {
				out.Reset()
				check(t, s.NumberedDiscoveryHistory(ctx, d, offset, 0, "position", KeywordFilters{Difficulty: MetricRange{Max: &zero}, Discovery: MetricRange{Min: &n}, Rank: MetricRange{Unknown: true}}, &out))
				check(t, json.Unmarshal(out.Bytes(), &numbered))
				if numbered.Total != 1 || offset == 0 && (len(numbered.Items) != 1 || numbered.Items[0].ID != 2) || offset > 0 && len(numbered.Items) != 0 {
					t.Fatal(numbered)
				}
			}
			for _, test := range []struct {
				sort         string
				offset, want int
			}{{"-difficulty_score", 0, 1}, {"difficulty_score", 0, 2}, {"-difficulty_score", 2, tc.total}, {"-discovery_score", 0, 1}, {"-discovery_score", 50, 51}, {"discovery_score", 0, tc.total}, {"-position", 0, tc.total}} {
				out.Reset()
				check(t, s.SortedDiscoveryHistoryPage(ctx, d, test.offset, 0, test.sort, &out))
				check(t, json.Unmarshal(out.Bytes(), &rows))
				if len(rows) != 1 || rows[0].ID != int64(test.want) {
					t.Fatalf("sort %+v returned %v", test, rows)
				}
			}
		})
	}
}

func TestDiscoveryBatchStop(t *testing.T) {
	for _, remove := range []bool{false, true} {
		t.Run(fmt.Sprintf("remove_app_%t", remove), func(t *testing.T) {
			s, ctx := lookupSearchService(t), t.Context()
			d := Discovery{91, "BR", "pt-BR", 0}
			planManyTerms(t, s, d, "enable")
			assertDiscoveryProgress(t, s, "planning", "")
			if remove {
				_, err := catalog.UntrackApp(ctx, s.pool, d.TrackID)
				check(t, err)
				_, err = catalog.TrackApps(ctx, s.pool, []int64{91})
				check(t, err)
			} else {
				check(t, s.ConfigureDiscovery(ctx, "disable", d))
			}
			assertDiscoveryProgress(t, s, "stopped", "")
			assertDB(t, s.pool, `SELECT mode='off' AND lookup_run_id IS NULL AND candidate_batches IS NULL
           AND current_search_count=0 AND (SELECT count(*)=10 FROM search_runs WHERE state='queued')
           AND (SELECT count(*)=10 FROM app_discovery_searches) FROM app_discovery_plans`)
			for i := 1; i <= 10; i++ {
				_, err := s.Cancel(ctx, int64(i))
				check(t, err)
			}
			check(t, s.Schedule(ctx))
			assertDB(t, s.pool, `SELECT count(*)=10 FROM search_runs`)
		})
	}
}
