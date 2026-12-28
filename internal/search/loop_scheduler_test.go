package search

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"findaso/internal/apple"
	"findaso/internal/archive"
	"findaso/internal/catalog"
	"findaso/internal/jobs"
)

func switchLoop(t *testing.T, p *pgxpool.Pool, enabled bool) {
	t.Helper()
	a, err := SetLoop(t.Context(), p, enabled)
	check(t, err)
	b, err := SetLoop(t.Context(), p, enabled)
	check(t, err)
	if a.Enabled != enabled || a != b {
		t.Fatal(a, b)
	}
}

func queueMarket(t *testing.T, s *Service, country, locale string, n int) {
	t.Helper()
	ctx := t.Context()
	_, err := s.pool.Exec(ctx, `WITH r AS (
        INSERT INTO loop_rounds(country,locale,generation,phase,exhausted,wait_reason,detailed)
        SELECT $1,$2,1,'generate',true,'results',enabled FROM loop_settings RETURNING id
    ) INSERT INTO loop_candidates(round_id,keyword_key,term,depth,origin,state,owner)
    SELECT r.id,'word'||i,'word'||i,1,'{"source":"title"}','ready','loop'
    FROM r,generate_series(1,$3::int) i`, country, locale, n)
	check(t, err)
	_, err = s.pool.Exec(ctx, "UPDATE loop_markets SET intake=2 WHERE country=$1 AND locale=$2", country, locale)
	check(t, err)
}

func dispatch(t *testing.T, s *Service) {
	t.Helper()
	_, err := s.dispatchLoop(t.Context())
	check(t, err)
}

func queuedLoopRun(t *testing.T, s *Service, country string) int64 {
	t.Helper()
	var id int64
	check(t, s.pool.QueryRow(t.Context(), `SELECT r.id FROM search_runs r JOIN search_watches w ON w.id=r.watch_id
        WHERE w.country=$1 AND r.state='queued' ORDER BY r.id DESC LIMIT 1`, country).Scan(&id))
	return id
}

func TestLoopSchedulerFairness(t *testing.T) {
	ctx, s := t.Context(), lookupSearchService(t)
	p := s.pool
	loopSynced(t, p)
	for _, market := range [][2]string{{"BR", "en-GB"}, {"BR", "pt-BR"}, {"GB", "en-GB"}} {
		queueMarket(t, s, market[0], market[1], 12)
	}
	switchLoop(t, p, true)
	for range 5 {
		dispatch(t, s)
	}
	assertDB(t, p, "SELECT count(*)=2 FROM loop_waiting")
	assertDB(t, p, "SELECT max(last_slot)=0 FROM loop_turns")
	_, _, err := s.begin(ctx, queuedLoopRun(t, s, "GB"))
	if !errors.Is(err, apple.ErrYield) {
		t.Fatal(err)
	}
	assertDB(t, p, "SELECT NOT EXISTS(SELECT FROM http_attempts)")
	for i := range 12 {
		if i == 5 {
			s, err = New(p, s.apple)
			check(t, err)
		}
		country := "BR"
		if i%2 != 0 {
			country = "GB"
		}
		id := queuedLoopRun(t, s, country)
		// Move only the isolated test clock. The opt-in River case below
		// exercises the same sequence at the configured physical rate.
		_, err = p.Exec(ctx, "UPDATE apple_budget SET next_at=now()")
		check(t, err)
		wait, err := s.fetch(ctx, id)
		check(t, err)
		if wait != 0 {
			t.Fatal(wait)
		}
		check(t, s.Process(ctx, id))
		dispatch(t, s)
	}
	assertMarketSplit(t, p)
	assertDB(t, p, "SELECT count(*)=12 FROM http_responses")
}

func assertMarketSplit(t *testing.T, p *pgxpool.Pool) {
	t.Helper()
	assertDB(t, p, `SELECT count(*)=12 AND count(*) FILTER (WHERE country='BR' AND locale='pt-BR')=3
       AND count(*) FILTER (WHERE country='BR' AND locale='en-GB')=3
       AND count(*) FILTER (WHERE country='GB' AND locale='en-GB')=6
       FROM http_attempts a JOIN search_runs r ON r.id=a.run_id JOIN search_watches w ON w.id=r.watch_id`)
	assertDB(t, p, "SELECT max(last_slot)=12 FROM loop_turns")
}

func TestLoopSchedulerRealPace(t *testing.T) {
	if os.Getenv("FINDASO_TEST_REAL_WAIT") != "1" {
		t.Skip("opt in to 12 paced requests")
	}
	p := database(t)
	ctx, cancel := context.WithTimeout(t.Context(), 65*time.Second)
	defer cancel()
	var calls atomic.Int32
	reached := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 12 {
			if _, err := SetLoop(ctx, p, false); err != nil {
				t.Error(err)
			}
			close(reached)
		}
		fmt.Fprint(w, page)
	}))
	defer server.Close()
	s, err := New(p, fetchFunc(func(ctx context.Context, q apple.Query) (apple.Response, error) {
		req, err := http.NewRequestWithContext(ctx, "GET", server.URL, nil)
		if err != nil {
			return apple.Response{}, err
		}
		res, err := server.Client().Do(req)
		if err != nil {
			return apple.Response{}, err
		}
		defer res.Body.Close()
		body, err := io.ReadAll(res.Body)
		return apple.Response{Body: body, Status: res.StatusCode}, err
	}))
	check(t, err)
	loopSynced(t, p)
	queueMarket(t, s, "BR", "pt-BR", 12)
	queueMarket(t, s, "BR", "en-GB", 12)
	queueMarket(t, s, "GB", "en-GB", 12)
	switchLoop(t, p, true)
	dispatch(t, s)
	dispatch(t, s)
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx) }()
	select {
	case <-reached:
	case <-ctx.Done():
		check(t, <-done)
		t.Fatal("timeout", calls.Load())
	case err := <-done:
		t.Fatal(err)
	}
	cancel()
	check(t, <-done)
	assertMarketSplit(t, p)
	assertDB(t, p, "SELECT count(*)=12 FROM http_responses")
	assertDB(t, p, `SELECT max(started_at)-min(started_at)>=interval '32.9 seconds' FROM http_attempts`)
}

func TestLoopSchedulerToggleAndJoins(t *testing.T) {
	ctx, s := t.Context(), lookupSearchService(t)
	p := s.pool
	loopMeasurement(t, s, "seed", "", "calma mente", time.Now(), 200)
	busy, err := s.loopTick(ctx)
	check(t, err)
	if busy {
		t.Fatal("default enabled")
	}
	assertDB(t, p, "SELECT NOT EXISTS(SELECT FROM loop_rounds)")
	// Stage a local page first. This test isolates Search ownership from
	// the automatic detail gate, which needs a product-page client.
	loopSynced(t, p)
	_, err = AdvanceLoop(ctx, p, "BR", "", 10, 100)
	check(t, err)
	switchLoop(t, p, true)
	for range 7 {
		_, err = s.loopTick(ctx)
		check(t, err)
	}
	id := queuedLoopRun(t, s, "BR")
	switchLoop(t, p, false)
	assertDB(t, p, "SELECT bool_and(state='pending') FROM river_job WHERE queue='fetch'")
	s, err = New(p, s.apple)
	check(t, err)
	wait, err := s.fetch(ctx, id)
	check(t, err)
	if wait <= 0 {
		t.Fatal("not paused")
	}
	assertDB(t, p, "SELECT count(*)=1 FROM loop_waiting")
	assertDB(t, p, "SELECT max(last_slot)=0 FROM loop_turns")
	dispatch(t, s)
	assertDB(t, p, "SELECT count(*)=1 FROM river_job")
	var term string
	check(t, p.QueryRow(ctx, "SELECT term FROM loop_candidates WHERE run_id=$1", id).Scan(&term))
	var wg sync.WaitGroup
	for i := range 6 {
		wg.Go(func() {
			var opts Options
			if i%2 == 0 {
				opts.Every = MinInterval
			}
			ticket, e := s.Start(ctx, apple.Query{Term: term, Country: "BR"}, opts)
			if e != nil || ticket.RunID != id {
				t.Error(ticket, e)
			}
		})
	}
	wg.Wait()
	assertDB(t, p, "SELECT count(*)=1 AND bool_and(priority=1 AND state='available') FROM river_job WHERE queue='fetch'")
	assertDB(t, p, "SELECT shared_at IS NOT NULL FROM loop_requests WHERE search_id=$1", id)
	wait, err = s.fetch(ctx, id)
	check(t, err)
	if wait != 0 {
		t.Fatal(wait)
	}
	check(t, s.Process(ctx, id))
	check(t, s.Process(ctx, id))
	assertDB(t, p, "SELECT count(*)=1 FROM http_attempts WHERE run_id=$1", id)
	assertDB(t, p, "SELECT max(last_slot)=0 FROM loop_turns")
	switchLoop(t, p, true)
	dispatch(t, s)
	if next := queuedLoopRun(t, s, "BR"); next == id {
		t.Fatal("did not resume")
	}
	assertDB(t, p, "SELECT count(*)=1 FROM search_watches WHERE active")
	assertDB(t, p, "SELECT count(*)=0 FROM lookup_runs")
}

func TestLoopSchedulerRetryJoins(t *testing.T) {
	ctx, s := t.Context(), lookupSearchService(t)
	p := s.pool
	prior := loopMeasurement(t, s, "word1", "", "", time.Now(), 503)
	queueMarket(t, s, "BR", "pt-BR", 2)
	switchLoop(t, p, true)
	dispatch(t, s)
	id := queuedLoopRun(t, s, "BR")
	switchLoop(t, p, false)
	out, err := s.Retry(ctx, prior)
	check(t, err)
	if out.RunID != id || out.Action != "existing" {
		t.Fatal(out)
	}
	assertDB(t, p, "SELECT shared_at IS NOT NULL FROM loop_requests WHERE search_id=$1", id)
	_, err = s.fetch(ctx, id)
	check(t, err)
	assertDB(t, p, "SELECT count(*)=1 FROM http_attempts WHERE run_id=$1", id)
}

func TestLoopSchedulerBackoffAndReplay(t *testing.T) {
	ctx, p := t.Context(), database(t)
	var calls int
	s, err := New(p, fetchFunc(func(context.Context, apple.Query) (apple.Response, error) {
		calls++
		if calls == 1 {
			return apple.Response{Status: 429, Body: []byte("quota"), RetryAfter: time.Minute}, nil
		}
		return apple.Response{Status: 200, Body: []byte(page)}, nil
	}))
	check(t, err)
	queueMarket(t, s, "BR", "pt-BR", 4)
	queueMarket(t, s, "GB", "en-GB", 4)
	switchLoop(t, p, true)
	dispatch(t, s)
	dispatch(t, s)
	br, gb := queuedLoopRun(t, s, "BR"), queuedLoopRun(t, s, "GB")
	delay, err := s.fetch(ctx, br)
	check(t, err)
	if delay < time.Minute {
		t.Fatal(delay)
	}
	normal, err := s.Start(ctx, query, Options{})
	check(t, err)
	for _, id := range []int64{gb, normal.RunID} {
		req, wait, e := s.begin(ctx, id)
		check(t, e)
		if req.id != 0 || wait < 50*time.Second {
			t.Fatal(req, wait)
		}
	}
	assertDB(t, p, "SELECT max(last_slot)=1 FROM loop_turns")
	assertDB(t, p, "SELECT count(*)=1 AND bool_and(status=429) FROM http_responses")
	// Only the test clock advances. A delayed country cannot block the
	// other country, and a manual job must be allowed through first.
	_, err = p.Exec(ctx, "UPDATE apple_budget SET next_at=now()")
	check(t, err)
	_, _, err = s.begin(ctx, gb)
	if !errors.Is(err, apple.ErrYield) {
		t.Fatal(err)
	}
	_, err = s.Cancel(ctx, normal.RunID)
	check(t, err)
	_, err = s.fetch(ctx, gb)
	check(t, err)
	switchLoop(t, p, false)
	check(t, s.Process(ctx, gb))
	check(t, s.Process(ctx, gb))
	assertDB(t, p, "SELECT count(*)=2 FROM search_results WHERE run_id=$1", gb)
	_, err = p.Exec(ctx, "UPDATE apple_budget SET next_at=now(); UPDATE search_runs SET retry_at=now() WHERE state='queued'")
	check(t, err)
	delay, err = s.fetch(ctx, br)
	check(t, err)
	if delay <= 0 || calls != 2 {
		t.Fatal(delay, calls)
	}
	switchLoop(t, p, true)
	_, err = s.fetch(ctx, br)
	check(t, err)
	assertDB(t, p, "SELECT count(*)=2 FROM http_attempts WHERE run_id=$1", br)
	assertDB(t, p, "SELECT max(last_slot)=3 FROM loop_turns")
	assertDB(t, p, "SELECT count(*)=3 FROM http_responses")
}

func TestLoopSchedulerBoundedAndColdArchive(t *testing.T) {
	ctx, s := t.Context(), lookupSearchService(t)
	p := s.pool
	loopSynced(t, p)
	// A previously interrupted parse is replayed only after admission.
	ticket, err := s.Start(ctx, apple.Query{Country: "BR", Term: "word1"}, Options{})
	check(t, err)
	prior := ticket.RunID
	req, _, err := s.begin(ctx, prior)
	check(t, err)
	_, err = s.save(ctx, prior, req, archive.Response{ReceivedAt: time.Now().Add(-365 * 24 * time.Hour), Status: 200, Body: []byte(page)}, false, 0)
	check(t, err)
	_, err = p.Exec(ctx, "UPDATE search_runs SET state='failed' WHERE id=$1", prior)
	check(t, err)
	for _, market := range [][2]string{{"GB", "en-GB"}, {"US", "en-US"}, {"FR", "fr-FR"}, {"DE", "de-DE"}, {"BR", "pt-BR"}, {"TR", "tr"}} {
		queueMarket(t, s, market[0], market[1], 10)
	}
	switchLoop(t, p, true)
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			if _, err := s.dispatchLoop(ctx); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	for range 6 {
		dispatch(t, s)
	}
	assertDB(t, p, "SELECT count(*)=4 AND count(DISTINCT country)=4 FROM loop_waiting")
	id := queuedLoopRun(t, s, "BR")
	check(t, s.Process(ctx, prior))
	_, err = s.fetch(ctx, id)
	check(t, err)
	assertDB(t, p, "SELECT NOT EXISTS(SELECT FROM http_attempts WHERE run_id=$1)", id)
	assertDB(t, p, "SELECT max(last_slot)=0 FROM loop_turns")
	_, err = AdvanceLoop(ctx, p, "BR", "pt-BR", 1, 10)
	check(t, err)
	assertDB(t, p, "SELECT state='reused' FROM loop_candidates WHERE run_id=$1", prior)
}

func TestLoopSchedulerUpgrade(t *testing.T) {
	var pending Ticket
	ctx := t.Context()
	p := databaseSeeded(t, func(owner *pgxpool.Pool) {
		seedDiscoverySchema(t, owner, "028_loop.sql")
		_, err := owner.Exec(ctx, `INSERT INTO apple_storefront_locales VALUES ('BR','BRA','Brazil','pt-BR',true,'pt_br',current_date);
            INSERT INTO loop_markets(country,locale) VALUES('BR','pt-BR');
            CREATE UNIQUE INDEX search_keyword_locale ON search_watches(keyword_key,country,locale) WHERE alias_of IS NULL`)
		check(t, err)
		s, err := New(owner, testApple{})
		check(t, err)
		pending, err = legacyQueuedSearch(t, s, apple.Query{Country: "BR", Term: "old"})
		check(t, err)
	})
	assertDB(t, p, "SELECT NOT enabled FROM loop_settings")
	assertDB(t, p, "SELECT count(*)=1 AND max(last_slot)=0 FROM loop_turns")
	s, err := New(p, fetchFunc(func(context.Context, apple.Query) (apple.Response, error) {
		return apple.Response{Status: 200, Body: []byte(page)}, nil
	}))
	check(t, err)
	check(t, s.Schedule(ctx))
	_, err = s.fetch(ctx, pending.RunID)
	check(t, err)
	check(t, s.Process(ctx, pending.RunID))
	assertDB(t, p, "SELECT count(*)=1 FROM http_responses")
	assertDB(t, p, "SELECT NOT EXISTS(SELECT FROM loop_requests)")
}

func TestLoopSchedulerProductsAndLookup(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	p := database(t)
	var calls atomic.Int32
	s, err := New(p, testApple{lookup: func(_ context.Context, q apple.LookupQuery) (apple.Response, error) {
		if len(q.IDs) != 20 {
			t.Errorf("batch %v", q.IDs)
		}
		calls.Add(1)
		return apple.Response{Status: 200, Body: []byte(`{"resultCount":0,"results":[]}`)}, nil
	}})
	check(t, err)
	switchLoop(t, p, true)
	var lookup, sub int64
	product := apple.ProductPage{ID: 91, Title: "Example", Country: "BR", Locale: "pt-BR", Link: "https://apps.apple.com/br/app/name/id91"}
	// Stand in for the next phase's detail planner. Preserve the genuine
	// catalog run, River job links, ownership markers, quota and workers.
	check(t, pgx.BeginFunc(ctx, p, func(tx pgx.Tx) error {
		apps := make([]apple.Result, 20)
		for i := range apps {
			apps[i].TrackID = int64(i + 1)
		}
		tickets, e := s.Catalog.Discover(ctx, tx, "GB", "en-GB", "en-GB", apps)
		if e != nil {
			return e
		}
		lookup = tickets[0].RunID
		if e = jobs.LookupOwner.MarkLoop(ctx, tx, lookup); e != nil {
			return e
		}
		if _, e = tx.Exec(ctx, "UPDATE river_job SET priority=4 WHERE kind='lookup_fetch'"); e != nil {
			return e
		}
		sub, _, e = catalog.RequestSubtitle(ctx, tx, product, "1")
		if e != nil {
			return e
		}
		if e = jobs.SubtitleOwner.MarkLoop(ctx, tx, sub); e != nil {
			return e
		}
		return s.subtitleJob(ctx, tx, sub, false)
	}))
	switchLoop(t, p, false)
	assertDB(t, p, "SELECT count(*)=2 AND bool_and(state='pending') FROM river_job")
	tryPage := func(paused bool) {
		t.Helper()
		check(t, pgx.BeginFunc(ctx, p, func(tx pgx.Tx) error {
			var a catalog.PageAttempt
			d, e := a.Begin(ctx, tx, sub)
			if e != nil {
				return e
			}
			if paused != (d > 0) || paused != (a.Attempt == 0) {
				t.Fatal(paused, d, a.Attempt)
			}
			return nil
		}))
	}
	tryPage(true)
	switchLoop(t, p, true)
	tryPage(false)
	assertDB(t, p, "SELECT last_slot=1 FROM loop_turns WHERE country='BR' AND locale='pt-BR'")
	_, err = p.Exec(ctx, "UPDATE apple_budget SET next_at=now(); UPDATE river_job SET state='scheduled',scheduled_at=now()+interval '1 minute' WHERE kind='product_subtitle'")
	check(t, err)
	check(t, s.jobs.Start(ctx))
	defer func() { check(t, s.jobs.Stop(context.Background())) }()
	state, err := s.Catalog.Wait(ctx, lookup)
	check(t, err)
	if state != "done" || calls.Load() != 1 {
		t.Fatal(state, calls.Load())
	}
	assertDB(t, p, "SELECT last_slot=2 FROM loop_turns WHERE country='GB' AND locale='en-GB'")
	switchLoop(t, p, false)
	check(t, pgx.BeginFunc(ctx, p, func(tx pgx.Tx) error {
		id, created, e := catalog.RequestSubtitle(ctx, tx, product, "1")
		if e != nil {
			return e
		}
		if created || id != sub {
			t.Fatal(id, created)
		}
		return nil
	}))
	assertDB(t, p, "SELECT shared_at IS NOT NULL FROM loop_requests WHERE subtitle_id=$1", sub)
}

func TestLoopSchedulerLateShorterZero(t *testing.T) {
	for _, when := range []string{"ready", "queued", "shared", "superseded", "afterAdmission", "afterCancellation"} {
		t.Run(when, func(t *testing.T) {
			s := lookupSearchService(t)
			ctx, p := t.Context(), s.pool
			loopSynced(t, p)
			loopMeasurement(t, s, "calma", "", "calma mente", time.Now().Add(-96*time.Hour), 200)
			loopMeasurement(t, s, "mente", "", "calma mente", time.Now().Add(-95*time.Hour), 200)
			_, err := AdvanceLoop(ctx, p, "BR", "pt-BR", 15, 100)
			check(t, err)
			switchLoop(t, p, true)
			var id int64
			ready := when == "ready" || when == "afterAdmission"
			if !ready {
				dispatch(t, s)
				id = queuedLoopRun(t, s, "BR")
				assertDB(t, p, "SELECT term='calma mente' FROM loop_candidates WHERE run_id=$1", id)
			}
			if when == "shared" {
				ticket, err := s.Start(ctx, apple.Query{Term: "calma mente", Country: "BR"}, Options{})
				check(t, err)
				if ticket.RunID != id {
					t.Fatal(ticket)
				}
				switchLoop(t, p, false)
			}
			loopMeasurement(t, s, "calma", "", "", time.Now().Add(-time.Hour), 200)
			if when == "superseded" {
				loopMeasurement(t, s, "calma", "", "calma mente", time.Now(), 200)
			}
			if ready {
				dispatch(t, s)
				dispatch(t, s)
				assertDB(t, p, "SELECT NOT EXISTS(SELECT FROM river_job)")
				assertDB(t, p, "SELECT wait_reason='recheck' FROM loop_rounds WHERE completed_at IS NULL")
				if when == "afterAdmission" {
					loopMeasurement(t, s, "calma", "", "calma mente", time.Now(), 200)
				}
				busy, e := s.prepareLoop(ctx)
				check(t, e)
				if !busy {
					t.Fatal("window did not wake")
				}
				if when == "afterAdmission" {
					dispatch(t, s)
					assertDB(t, p, "SELECT term='calma mente' FROM loop_candidates WHERE run_id=$1", queuedLoopRun(t, s, "BR"))
					return
				}
				assertDB(t, p, `SELECT NOT EXISTS(SELECT FROM loop_candidates WHERE state='ready' AND term LIKE '%calma%')`)
				return
			}
			_, err = s.fetch(ctx, id)
			check(t, err)
			if when == "queued" || when == "afterCancellation" {
				assertDB(t, p, "SELECT state='cancelled' FROM search_runs WHERE id=$1", id)
				assertDB(t, p, "SELECT NOT EXISTS(SELECT FROM http_attempts WHERE run_id=$1)", id)
				assertDB(t, p, "SELECT max(last_slot)=0 FROM loop_turns")
				if when == "afterCancellation" {
					loopMeasurement(t, s, "calma", "", "calma mente", time.Now(), 200)
					busy, e := s.prepareLoop(ctx)
					check(t, e)
					if !busy {
						t.Fatal("cancelled window did not wake")
					}
					dispatch(t, s)
					next := queuedLoopRun(t, s, "BR")
					if next == id {
						t.Fatal("cancelled request re-used")
					}
					assertDB(t, p, "SELECT term='calma mente' FROM loop_candidates WHERE run_id=$1", next)
				}
			} else {
				assertDB(t, p, "SELECT count(*)=1 FROM http_attempts WHERE run_id=$1", id)
			}
		})
	}
}

func TestLoopSchedulerLookupJoinKeepsRetry(t *testing.T) {
	ctx, s := t.Context(), lookupSearchService(t)
	p := s.pool
	switchLoop(t, p, true)
	var id int64
	check(t, pgx.BeginFunc(ctx, p, func(tx pgx.Tx) error {
		tickets, err := s.Catalog.DiscoveryLookup(ctx, tx, "BR", "pt-BR", "pt-BR", 92)
		if err != nil {
			return err
		}
		id = tickets[0].RunID
		if err = jobs.LookupOwner.MarkLoop(ctx, tx, id); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE river_job SET state='scheduled', scheduled_at=now()+interval '1 hour' WHERE kind='lookup_fetch'`)
		return err
	}))
	switchLoop(t, p, false)
	assertDB(t, p, "SELECT state='pending' FROM river_job WHERE kind='lookup_fetch'")
	tickets, err := s.Catalog.Start(ctx, apple.LookupQuery{Country: "BR", IDs: []int64{92}}, false)
	check(t, err)
	if tickets[0].RunID != id {
		t.Fatal(tickets)
	}
	assertDB(t, p, "SELECT shared_at IS NOT NULL FROM loop_requests WHERE lookup_id=$1", id)
	assertDB(t, p, `SELECT count(*)=1 AND bool_and(state='scheduled' AND scheduled_at>now()+interval '59 minutes' AND priority=2)
        FROM river_job WHERE kind='lookup_fetch'`)
}

func TestMinimumLegacyLoopPage(t *testing.T) {
	s, ctx := lookupSearchService(t), t.Context()
	p := s.pool
	loopSynced(t, p)
	queueMarket(t, s, "BR", "pt-BR", 0)
	_, err := p.Exec(ctx, `INSERT INTO loop_candidates(round_id,keyword_key,term,depth,origin,state,owner)
		SELECT id,term,term,1,'{"source":"title"}','ready','loop' FROM loop_rounds
		CROSS JOIN (VALUES ('1'), ('word2')) AS src(term) ORDER BY term`)
	check(t, err)
	switchLoop(t, p, true)
	dispatch(t, s)
	dispatch(t, s)
	assertDB(t, p, "SELECT state='deferred' FROM loop_candidates WHERE term='1'")
	assertDB(t, p, "SELECT count(*)=1 AND bool_and(term='word2') FROM search_watches")
}
