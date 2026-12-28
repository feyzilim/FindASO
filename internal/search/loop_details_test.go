package search

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"findaso/internal/apple"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func detailBody(ids []int64, version string) string {
	items := make([]string, 0, len(ids))
	for _, id := range ids {
		items = append(items, fmt.Sprintf(`{"kind":"software","trackId":%d,"trackName":"cores %d","version":"%s","description":"papel","trackViewUrl":"https://apps.apple.com/br/app/cores/id%d"}`, id, id, version, id))
	}
	return fmt.Sprintf(`{"resultCount":%d,"results":[%s]}`, len(ids), strings.Join(items, ","))
}

func incompleteBody(ids []int64) string {
	return strings.ReplaceAll(detailBody(ids, "1"), "description", "unknown")
}

func detailIDs(n int) []int64 {
	ids := make([]int64, n)
	for i := range ids {
		ids[i] = int64(i + 1)
	}
	return ids
}

type detailClient struct{ server *httptest.Server }

func (d detailClient) get(ctx context.Context, path string) (apple.Response, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", d.server.URL+path, nil)
	if err != nil {
		return apple.Response{}, err
	}
	resp, err := d.server.Client().Do(req)
	if err != nil {
		return apple.Response{}, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	return apple.Response{Status: resp.StatusCode, Body: body}, err
}
func (d detailClient) Fetch(ctx context.Context, q apple.Query) (apple.Response, error) {
	return d.get(ctx, "/search")
}
func (d detailClient) Lookup(ctx context.Context, q apple.LookupQuery) (apple.Response, error) {
	var ids []string
	for _, id := range q.IDs {
		ids = append(ids, fmt.Sprint(id))
	}
	return d.get(ctx, "/lookup?ids="+strings.Join(ids, ","))
}
func (d detailClient) Product(ctx context.Context, p apple.ProductPage) (apple.Response, error) {
	return d.get(ctx, fmt.Sprintf("/page/%d", p.ID))
}

func detailService(t *testing.T, n int) *Service {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search":
			fmt.Fprint(w, detailBody(detailIDs(n), "1"))
		case "/lookup":
			var ids []int64
			for _, v := range strings.Split(r.URL.Query().Get("ids"), ",") {
				id, err := strconv.ParseInt(v, 10, 64)
				if err != nil {
					t.Error(err)
				}
				ids = append(ids, id)
			}
			fmt.Fprint(w, detailBody(ids, "1"))
		default:
			id := strings.TrimPrefix(r.URL.Path, "/page/")
			fmt.Fprintf(w, `<html lang="pt-BR"><link rel="canonical" href="https://apps.apple.com/br/app/cores/id%s"><h1>cores %s</h1><p class="subtitle">desenhar %s</p>`, id, id, id)
		}
	}))
	t.Cleanup(server.Close)
	s, err := New(database(t), detailClient{server})
	check(t, err)
	return s
}

func details(t *testing.T, s *Service) {
	t.Helper()
	_, err := s.prepareDetails(t.Context())
	check(t, err)
}

func awaitDetail(t *testing.T, p *pgxpool.Pool, query string) {
	t.Helper()
	deadline := time.Now().Add(9 * time.Second)
	for {
		var done bool
		check(t, p.QueryRow(t.Context(), query).Scan(&done))
		if done {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("timeout", query)
		}
		time.Sleep(30 * time.Millisecond)
	}
}

func TestLoopDetailsLocalHTTP(t *testing.T) {
	for _, n := range []int{0, 7, 10, 200} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			ctx := t.Context()
			s := detailService(t, n)
			p := s.pool
			loopSynced(t, p)
			check(t, s.jobs.Start(ctx))
			defer func() { check(t, s.jobs.Stop(context.Background())) }()
			ticket, err := s.Start(ctx, apple.Query{Country: "BR", Term: "cores"}, Options{})
			check(t, err)
			state, err := s.Wait(ctx, ticket.RunID)
			check(t, err)
			if state != "done" {
				t.Fatal(state)
			}
			check(t, s.Process(ctx, ticket.RunID))
			assertDB(t, p, "SELECT count(*)=$1 FROM search_results", n)
			details(t, s)
			assertDB(t, p, "SELECT NOT EXISTS(SELECT FROM loop_detail_tasks)")
			switchLoop(t, p, true)
			details(t, s)
			if n == 0 {
				dispatch(t, s)
				assertDB(t, p, "SELECT NOT EXISTS(SELECT FROM loop_detail_events) AND NOT EXISTS(SELECT FROM loop_requests)")
				return
			}
			top := min(n, 10)
			assertDB(t, p, "SELECT count(*)=$1 AND count(*) FILTER(WHERE priority)=$2 FROM loop_detail_tasks", n, top)
			details(t, s) // second page of local metadata, no network job required
			assertDB(t, p, "SELECT count(*)=$1 AND bool_and(subtitle_id IS NULL AND generation=1) FROM loop_ready_sources", n)
			check(t, pgx.BeginFunc(ctx, p, func(tx pgx.Tx) error {
				_, err := openLoop(ctx, tx, apple.Query{Country: "BR", Locale: "pt-BR"})
				return err
			}))
			for i := 1; i <= top; i++ {
				_, err = p.Exec(ctx, "UPDATE apple_budget SET next_at=now()")
				check(t, err)
				dispatch(t, s)
				awaitDetail(t, p, fmt.Sprintf("SELECT count(*)=%d FROM app_subtitles", i))
				details(t, s)
			}
			assertDB(t, p, "SELECT NOT EXISTS(SELECT FROM lookup_runs)")
			assertDB(t, p, "SELECT count(*)=$1 AND bool_and(subtitle_id IS NULL) FROM loop_ready_sources WHERE generation=1", n)
			assertDB(t, p, "SELECT count(*)=$1 AND bool_and(track_id<=10 AND subtitle_id IS NOT NULL) FROM loop_ready_sources WHERE generation=2", top)
			assertDB(t, p, "SELECT released_at IS NOT NULL FROM loop_detail_events WHERE run_id=$1", ticket.RunID)
			assertDB(t, p, "SELECT count(*)=$1 FROM http_responses", top+1)
			assertDB(t, p, "SELECT count(*)=1 FROM app_subtitles a JOIN subtitle_requests q ON q.id=a.request_id WHERE q.track_id=1")
			status, err := ReadLoop(ctx, p, "BR", "pt-BR", 0, 0)
			check(t, err)
			if status.PendingGroups != 0 || status.PendingBackground != int64(n-top) || status.PendingFirst10 != 0 {
				t.Fatal(status)
			}
			_, err = s.prepareLoop(ctx)
			check(t, err)
			assertDB(t, p, "SELECT count(*)=$1 AND bool_and(tokens::text NOT LIKE '%desenhar%' AND tokens::text LIKE '%papel%') FROM loop_documents", n)
			if n == 7 {
				_, err = p.Exec(ctx, "UPDATE apple_budget SET next_at=now()")
				check(t, err)
				second, err := s.Start(ctx, apple.Query{Country: "BR", Term: "outra"}, Options{})
				check(t, err)
				state, err = s.Wait(ctx, second.RunID)
				check(t, err)
				if state != "done" {
					t.Fatal(state)
				}
				details(t, s)
				assertDB(t, p, "SELECT released_at IS NOT NULL FROM loop_detail_events WHERE run_id=$1", second.RunID)
				assertDB(t, p, "SELECT count(*)=7 AND bool_and(subtitle_id IS NOT NULL) FROM loop_ready_sources WHERE generation=2")
				assertDB(t, p, "SELECT count(*)=7 FROM subtitle_requests")
				assertDB(t, p, "SELECT count(*)=0 FROM lookup_runs")
			}
		})
	}
}

func TestLoopDetailsUpgrade(t *testing.T) {
	var run int64
	p := databaseSeeded(t, func(owner *pgxpool.Pool) {
		seedDiscoverySchema(t, owner, "029_loop_scheduler.sql")
		_, err := owner.Exec(t.Context(), `INSERT INTO apple_storefront_locales VALUES ('BR','BRA','Brazil','pt-BR',true,'pt_br',current_date);
            INSERT INTO loop_markets(country,locale) VALUES('BR','pt-BR');
            INSERT INTO loop_turns(country,locale) VALUES('BR','pt-BR');
            CREATE UNIQUE INDEX search_keyword_locale ON search_watches(keyword_key,country,locale) WHERE alias_of IS NULL`)
		check(t, err)
		s, err := New(owner, testApple{})
		check(t, err)
		run = loopMeasurement(t, s, "seed", "", "cores", time.Now(), 200)
	})
	assertDB(t, p, "SELECT count(*)=1 AND bool_and(indexed_at IS NULL AND run_id=$1) FROM loop_detail_events", run)
	s, err := New(p, testApple{})
	check(t, err)
	check(t, s.Process(t.Context(), run))
	loopSynced(t, p)
	switchLoop(t, p, true)
	details(t, s)
	assertDB(t, p, "SELECT count(*)=1 AND bool_and(phase='lookup') FROM loop_detail_tasks")
	assertDB(t, p, "SELECT count(*)=1 FROM loop_detail_events")
}

func TestLoopDetailsSharedGroups(t *testing.T) {
	s := detailService(t, 0)
	ctx, p := t.Context(), s.pool
	loopSynced(t, p)
	noLink := func(ids []int64) string { return strings.ReplaceAll(detailBody(ids, "1"), "trackViewUrl", "otherURL") }
	trackedSearch(t, s, apple.Query{Country: "BR", Term: "test"}, 1, noLink(detailIDs(37)))
	switchLoop(t, p, true)
	details(t, s)
	assertDB(t, p, "SELECT NOT priority FROM loop_detail_tasks WHERE track_id=37")
	trackedSearch(t, s, apple.Query{Country: "BR", Term: "test2"}, 2, noLink([]int64{37, 2, 38, 39, 40, 41, 42, 43, 44, 45}))
	details(t, s)
	assertDB(t, p, "SELECT count(*)=45 AND count(*) FILTER(WHERE priority)=19 FROM loop_detail_tasks")
	dispatch(t, s)
	var run int64
	var ids []int64
	check(t, p.QueryRow(ctx, "SELECT id,ids FROM lookup_runs").Scan(&run, &ids))
	assertDB(t, p, "SELECT count(*)=20 AND count(*) FILTER(WHERE priority)=19 FROM loop_detail_tasks WHERE lookup_id=$1", run)
	// No product URL, and one app omitted from the archived Lookup.
	if len(ids) != 20 || ids[1] != 2 {
		t.Fatal(ids)
	}
	completeDiscoveryLookup(t, s, run, noLink(append(ids[:1], ids[2:]...)))
	for range 2 {
		details(t, s)
	}
	assertDB(t, p, "SELECT count(*)=2 AND bool_and(released_at IS NOT NULL) FROM loop_detail_events WHERE run_id IS NOT NULL")
	assertDB(t, p, "SELECT count(*)=45 AND bool_and(subtitle_id IS NULL) FROM loop_ready_sources")
	assertDB(t, p, "SELECT lookup_missing AND subtitle_missing AND published FROM loop_detail_tasks WHERE track_id=2")
	assertDB(t, p, "SELECT NOT EXISTS(SELECT FROM app_subtitles)")
}

func TestLoopDetailsPausedJoin(t *testing.T) {
	s := detailService(t, 20)
	ctx, p := t.Context(), s.pool
	loopSynced(t, p)
	trackedSearch(t, s, apple.Query{Country: "BR", Term: "join"}, 1, incompleteBody(detailIDs(20)))
	switchLoop(t, p, true)
	details(t, s)
	dispatch(t, s)
	switchLoop(t, p, false)
	tickets, err := s.Catalog.Start(ctx, apple.LookupQuery{Country: "BR", IDs: []int64{5}}, false)
	check(t, err)
	if len(tickets) != 1 {
		t.Fatal(tickets)
	}
	_, err = p.Exec(ctx, "UPDATE apple_budget SET next_at=now()")
	check(t, err)
	check(t, s.jobs.Start(ctx))
	defer func() { check(t, s.jobs.Stop(context.Background())) }()
	awaitDetail(t, p, "SELECT EXISTS(SELECT FROM lookup_runs WHERE state='done')")
	assertDB(t, p, "SELECT ids=ARRAY[5]::bigint[] AND state='done' FROM lookup_runs WHERE id=$1", tickets[0].RunID)
	assertDB(t, p, `SELECT count(*)=1 AND bool_and(cardinality(r.ids)=19 AND NOT (5=ANY(r.ids)) AND r.state='queued' AND o.shared_at IS NULL)
        FROM lookup_runs r JOIN loop_requests o ON o.lookup_id=r.id WHERE r.id<>$1`, tickets[0].RunID)
	assertDB(t, p, "SELECT count(*)=2 FROM http_responses")
}

func TestLoopDetailsAdsIndependentOfMeasurement(t *testing.T) {
	s := detailService(t, 0)
	ctx, p := t.Context(), s.pool
	loopSynced(t, p)
	queueMarket(t, s, "BR", "pt-BR", 2)
	switchLoop(t, p, true)
	dispatch(t, s)
	terms, err := KeywordTargets(ctx, p, "BR", sessionMaxAge, 100)
	check(t, err)
	if len(terms) != 1 || terms[0] != "word1" {
		t.Fatal(terms)
	}
	id := queuedLoopRun(t, s, "BR")
	switchLoop(t, p, false)
	client := &sessionClient{answer: keywordAnswer(33)}
	s.AdsClient = client
	s.Ads.SetSessionKey([]byte("fixture-key-0123456789abcdef0123456789"))
	check(t, s.Ads.SaveSession(ctx, 42, testAdsCookie))
	check(t, s.SyncAdsSession(ctx))
	if client.calls() != 1 || len(client.asked[0].Terms) != 1 || client.asked[0].Terms[0] != "word1" {
		t.Fatal(client.asked)
	}
	assertDB(t, p, "SELECT count(*)=1 AND bool_and(score=33 AND country='BR' AND keyword_key='word1') FROM ads_keyword_popularity")
	assertDB(t, p, "SELECT state='queued' FROM search_runs WHERE id=$1", id)
	switchLoop(t, p, true)
	_, err = s.fetch(ctx, id)
	check(t, err)
	check(t, s.Process(ctx, id))
	loopMeasurement(t, s, "word1", "en-GB", "", time.Now(), 200)
	terms, err = KeywordTargets(ctx, p, "BR", sessionMaxAge, 100)
	check(t, err)
	if len(terms) != 0 {
		t.Fatal("a later search or locale requested a second score", terms)
	}
}

func TestLoopDetailsNonBlockingAndFailedSubtitle(t *testing.T) {
	ctx, s := t.Context(), detailService(t, 1)
	p := s.pool
	loopSynced(t, p)
	switchLoop(t, p, true)
	queueMarket(t, s, "BR", "pt-BR", 1)
	dispatch(t, s)
	run := queuedLoopRun(t, s, "BR")
	_, err := s.fetch(ctx, run)
	check(t, err)
	check(t, s.Process(ctx, run))
	details(t, s)
	_, err = s.prepareLoop(ctx)
	check(t, err)
	assertDB(t, p, "SELECT completed_at IS NOT NULL FROM loop_rounds WHERE generation=1")
	assertDB(t, p, "SELECT generation=2 AND subtitle_id IS NULL FROM loop_ready_sources")
	dispatch(t, s)
	assertDB(t, p, "SELECT phase='subtitle_wait' AND published FROM loop_detail_tasks")
	_, err = p.Exec(ctx, "UPDATE subtitle_requests SET state='failed'")
	check(t, err)
	for range 3 {
		details(t, s)
		dispatch(t, s)
	}
	assertDB(t, p, "SELECT count(*)=1 FROM subtitle_requests")
	assertDB(t, p, "SELECT published AND subtitle_missing AND NOT lookup_missing FROM loop_detail_tasks")
	assertDB(t, p, "SELECT subtitle_id IS NULL AND generation=2 FROM loop_ready_sources")
	_, err = s.prepareLoop(ctx)
	check(t, err)
	assertDB(t, p, "SELECT completed_at IS NOT NULL FROM loop_rounds WHERE generation=1")
	_, err = s.prepareLoop(ctx)
	check(t, err)
	assertDB(t, p, `SELECT generation=2 AND tokens::text LIKE '%papel%' AND tokens::text LIKE '%cores%' FROM loop_documents`)
}

func TestLoopDetailsIdentityAndLateEvidence(t *testing.T) {
	ctx, s := t.Context(), detailService(t, 0)
	p := s.pool
	loopSynced(t, p)
	tickets, err := s.Catalog.Start(ctx, apple.LookupQuery{Country: "BR", IDs: []int64{91}}, false)
	check(t, err)
	completeDiscoveryLookup(t, s, tickets[0].RunID, detailBody([]int64{91}, "1"))
	switchLoop(t, p, true)
	details(t, s)
	assertDB(t, p, "SELECT NOT priority AND phase='subtitle' FROM loop_detail_tasks")
	dispatch(t, s)
	_, err = p.Exec(ctx, "UPDATE subtitle_requests SET state='failed'")
	check(t, err)
	details(t, s)
	assertDB(t, p, "SELECT published AND subtitle_missing FROM loop_detail_tasks")
	loopMeasurement(t, s, "same", "", "cores 91", time.Now(), 200)
	details(t, s)
	assertDB(t, p, "SELECT phase='done' AND published AND NOT lookup_missing FROM loop_detail_tasks")
	loopMeasurement(t, s, "changed", "", "nova", time.Now(), 200)
	details(t, s)
	assertDB(t, p, "SELECT phase='lookup' AND published AND lookup_attempt IS NULL AND subtitle_id IS NULL FROM loop_detail_tasks")
	loopMeasurement(t, s, "late", "", "cores 91", time.Now().Add(-time.Hour), 200)
	details(t, s)
	assertDB(t, p, "SELECT phase='lookup' AND lookup_attempt IS NULL FROM loop_detail_tasks")
	loopMeasurement(t, s, "back", "", "cores 91", time.Now(), 200)
	details(t, s)
	dispatch(t, s)
	assertDB(t, p, "SELECT phase='lookup' AND due_at>now() AND lookup_attempt IS NULL FROM loop_detail_tasks")
	assertDB(t, p, "SELECT count(*)=1 FROM lookup_runs")
	_, err = p.Exec(ctx, "UPDATE lookup_targets SET next_at=now(); UPDATE loop_detail_tasks SET due_at=now()")
	check(t, err)
	dispatch(t, s)
	var id int64
	check(t, p.QueryRow(ctx, "SELECT id FROM lookup_runs WHERE state='queued'").Scan(&id))
	completeDiscoveryLookup(t, s, id, detailBody([]int64{91}, "1"))
	details(t, s)
	dispatch(t, s)
	assertDB(t, p, "SELECT count(*)=2 AND count(*) FILTER(WHERE state='queued')=1 FROM subtitle_requests")
}

func TestLoopDetailsVersionChange(t *testing.T) {
	s := detailService(t, 0)
	p := s.pool
	loopSynced(t, p)
	switchLoop(t, p, true)
	trackedSearch(t, s, apple.Query{Country: "BR", Term: "one"}, 1, detailBody(detailIDs(1), "1"))
	details(t, s)
	trackedSearch(t, s, apple.Query{Country: "BR", Term: "two"}, 2, detailBody(detailIDs(1), "2"))
	details(t, s)
	assertDB(t, p, "SELECT identity_since='2020-01-02T00:00:00Z' AND phase='lookup' FROM loop_detail_tasks")
}

func TestLoopDetailsCoalescedIdentity(t *testing.T) {
	for _, late := range []bool{false, true} {
		t.Run(fmt.Sprint("late=", late), func(t *testing.T) {
			ctx, s := t.Context(), detailService(t, 0)
			p := s.pool
			loopSynced(t, p)
			tickets, err := s.Catalog.Start(ctx, apple.LookupQuery{Country: "BR", IDs: []int64{91}}, false)
			check(t, err)
			completeDiscoveryLookup(t, s, tickets[0].RunID, detailBody([]int64{91}, "1"))
			switchLoop(t, p, true)
			details(t, s)
			assertDB(t, p, "SELECT phase='subtitle' AND lookup_attempt IS NOT NULL FROM loop_detail_tasks")
			when := time.Now().Add(time.Second)
			if late {
				loopMeasurement(t, s, "last", "", "cores 91", when.Add(time.Second), 200)
				details(t, s)
				loopMeasurement(t, s, "middle", "", "other", when, 200)
			} else {
				// Identical timestamps, distinct attempts, one scheduler tick.
				loopMeasurement(t, s, "middle", "", "other", when, 200)
				loopMeasurement(t, s, "last", "", "cores 91", when, 200)
			}
			details(t, s)
			assertDB(t, p, "SELECT phase='lookup' AND lookup_attempt IS NULL AND description_id IS NULL AND identity_start=source_id FROM loop_detail_tasks")
		})
	}
}

func TestLoopDetailsPreserveCompatibleFields(t *testing.T) {
	ctx, s := t.Context(), detailService(t, 0)
	p := s.pool
	loopSynced(t, p)
	ids := []int64{91}
	lookup := func(body string) int64 {
		_, err := p.Exec(ctx, "UPDATE lookup_targets SET next_at=now()")
		check(t, err)
		tickets, err := s.Catalog.Start(ctx, apple.LookupQuery{Country: "BR", IDs: ids}, false)
		check(t, err)
		completeDiscoveryLookup(t, s, tickets[0].RunID, body)
		return tickets[0].RunID
	}
	first := lookup(detailBody(ids, "1"))
	lookup(`{"resultCount":1,"results":[{"kind":"software","trackId":91,"trackName":"cores 91","version":"1"}]}`)
	loopMeasurement(t, s, "same", "", "cores 91", time.Now(), 200)
	lookup(detailBody(nil, "1"))
	switchLoop(t, p, true)
	details(t, s)
	assertDB(t, p, `SELECT lookup_missing AND phase='subtitle' AND description_id=(SELECT attempt_id FROM lookup_runs WHERE id=$1)
      AND lookup_attempt IS NOT NULL AND lookup_attempt<>description_id FROM loop_detail_tasks`, first)
	dispatch(t, s)
	assertDB(t, p, "SELECT count(*)=1 AND bool_and(url LIKE '%/id91') FROM subtitle_requests")
	_, err := p.Exec(ctx, "UPDATE subtitle_requests SET state='failed'")
	check(t, err)
	details(t, s)
	_, err = s.prepareLoop(ctx)
	check(t, err)
	assertDB(t, p, `SELECT tokens::text LIKE '%papel%' FROM loop_documents WHERE track_id=91`)
}

func TestLoopDetailsPriorityUntilRelease(t *testing.T) {
	ctx, s := t.Context(), detailService(t, 0)
	p := s.pool
	loopSynced(t, p)
	trackedSearch(t, s, apple.Query{Country: "BR", Term: "old"}, 1, incompleteBody([]int64{1, 2}))
	switchLoop(t, p, true)
	details(t, s)
	dispatch(t, s)
	var run int64
	check(t, p.QueryRow(ctx, "SELECT id FROM lookup_runs").Scan(&run))
	completeDiscoveryLookup(t, s, run, detailBody([]int64{1, 2}, "1"))
	details(t, s)
	dispatch(t, s)
	_, err := p.Exec(ctx, "UPDATE subtitle_requests SET state='failed' WHERE track_id=1")
	check(t, err)
	details(t, s)
	assertDB(t, p, "SELECT phase='done' AND NOT eligible FROM loop_detail_tasks WHERE track_id=1")
	trackedSearch(t, s, apple.Query{Country: "BR", Term: "new"}, 3100, detailBody([]int64{3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 1}, "2"))
	details(t, s)
	assertDB(t, p, "SELECT priority AND phase='lookup' FROM loop_detail_tasks WHERE track_id=1")
}
