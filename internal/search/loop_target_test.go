package search

import (
	"context"
	"errors"
	"testing"
	"time"

	"findaso/internal/apple"
	"findaso/internal/archive"
	"github.com/jackc/pgx/v5/pgxpool"
)

func selectLoopMarket(t *testing.T, s *Service, country, locale string) {
	t.Helper()
	target := LoopTarget{Mode: "market", Country: country, Locale: locale}
	a, err := ConfigureLoop(t.Context(), s.pool, true, &target)
	check(t, err)
	b, err := ConfigureLoop(t.Context(), s.pool, true, &target)
	check(t, err)
	if a != b || a.Target != target || !a.Enabled {
		t.Fatal(a, b)
	}
}

func TestLoopTargetUpgrade(t *testing.T) {
	ctx := t.Context()
	p := databaseSeeded(t, func(owner *pgxpool.Pool) {
		seedDiscoverySchema(t, owner, "039_discovery_progress.sql")
		_, err := owner.Exec(ctx, `INSERT INTO apple_storefront_locales VALUES ('BR','BRA','Brazil','pt-BR',true,'pt_br',current_date);
   INSERT INTO loop_markets(country,locale,intake) VALUES('BR','pt-BR',7);
   UPDATE loop_settings SET enabled=true,search_share=33;`)
		check(t, err)
	})
	assertDB(t, p, "SELECT enabled AND target_country IS NULL AND target_locale IS NULL AND search_share=33 FROM loop_settings")
	assertDB(t, p, "SELECT intake=7 FROM loop_markets WHERE country='BR'")
	for _, q := range []string{"UPDATE loop_settings SET target_country='BR'", "UPDATE loop_settings SET target_country='BR',target_locale='ja'", "UPDATE loop_settings SET search_share=20"} {
		if _, err := p.Exec(ctx, q); err == nil {
			t.Fatal("unexpectedly allowed", q)
		}
	}
	assertDB(t, p, "SELECT state='running' AND country IS NULL FROM discoveries")
	_, err := new(Service).GlobalSwitch(ctx, p, false, nil)
	check(t, err)
	a, err := ConfigureLoop(ctx, p, true, &LoopTarget{Mode: "market", Country: "BR", Locale: "pt-BR"})
	check(t, err)
	switchLoop(t, p, false)
	b, err := SetLoop(ctx, p, true)
	check(t, err)
	if b.Target != a.Target {
		t.Fatal(b)
	}
}

func TestLoopTargetQueueAndGrants(t *testing.T) {
	ctx, s := t.Context(), lookupSearchService(t)
	p := s.pool
	loopSynced(t, p)
	switchLoop(t, p, true)
	for _, country := range []string{"BR", "GB", "AT", "JP"} {
		sf, err := apple.Storefront(country)
		check(t, err)
		queueMarket(t, s, country, sf.Default, 3)
		dispatch(t, s)
	}
	assertDB(t, p, "SELECT count(*)=4 FROM loop_active_waiting")
	old := queuedLoopRun(t, s, "BR")
	queueMarket(t, s, "BR", "en-GB", 2)
	selectLoopMarket(t, s, "BR", "en-GB")
	assertDB(t, p, "SELECT count(*)=4 FROM river_job WHERE state='pending'")
	assertDB(t, p, "SELECT NOT EXISTS(SELECT FROM loop_active_waiting)")
	// A worker that missed the pending transition still cannot spend a slot.
	_, wait, err := s.begin(ctx, old)
	check(t, err)
	if wait <= 0 {
		t.Fatal("parked locale got a grant")
	}
	if _, err = AdvanceLoop(ctx, p, "BR", "pt-BR", 1, 1); !errors.Is(err, ErrLoopTarget) {
		t.Fatal(err)
	}
	dispatch(t, s)
	assertDB(t, p, "SELECT count(*)=1 AND bool_and(country='BR' AND locale='en-GB') FROM loop_active_waiting")
	var active int64
	check(t, p.QueryRow(ctx, "SELECT r.id FROM search_runs r JOIN loop_active_waiting w ON w.job_id=r.job_id").Scan(&active))
	req, wait, err := s.begin(ctx, active)
	check(t, err)
	if wait != 0 || req.id == 0 {
		t.Fatal(wait, req)
	}
	selectLoopMarket(t, s, "JP", "ja")
	_, err = s.save(ctx, active, req, archive.Response{Status: 200, Body: []byte(detailBody(detailIDs(1), "1")), ReceivedAt: time.Now()}, false, 0)
	check(t, err)
	check(t, s.Process(ctx, active))
	assertDB(t, p, "SELECT count(*)=1 AND bool_and(country='BR' AND locale='en-GB') FROM loop_detail_events")
	assertDB(t, p, "SELECT count(*)=1 AND bool_and(country='JP') FROM loop_active_waiting")
	assertDB(t, p, "SELECT count(*)=1 FROM http_responses")
	progress, err := LoopProgress(ctx, p, "BR", "en-GB")
	check(t, err)
	if progress.InScope || progress.Target.Country != "JP" || progress.Wait != "outside_target" {
		t.Fatal(progress)
	}
	_, err = ConfigureLoop(ctx, p, true, &LoopTarget{Mode: "all"})
	check(t, err)
	assertDB(t, p, "SELECT count(*)=4 FROM loop_active_waiting")
	assertDB(t, p, "SELECT count(*)=5 FROM loop_rounds")
	assertDB(t, p, "SELECT count(*)=1 FROM search_runs WHERE id=$1 AND state='queued'", old)
}

func TestLoopTargetSeedAndDetails(t *testing.T) {
	ctx, s := t.Context(), detailService(t, 1)
	p := s.pool
	loopSynced(t, p)
	selectLoopMarket(t, s, "JP", "ja")
	seed := func(want bool) {
		t.Helper()
		v, err := LoopProgress(ctx, p, "JP", "ja")
		check(t, err)
		if !v.InScope || v.NeedsSeed != want {
			t.Fatal(v)
		}
	}
	seed(true)
	trackedSearch(t, s, apple.Query{Country: "BR", Term: "calma"}, 1, detailBody(detailIDs(1), "1"))
	trackedSearch(t, s, apple.Query{Country: "JP", Term: "なし"}, 1, detailBody(nil, "1"))
	seed(true)
	trackedSearch(t, s, apple.Query{Country: "JP", Term: "写真編集"}, 2, detailBody(detailIDs(1), "1"))
	seed(false)
	details(t, s)
	assertDB(t, p, "SELECT count(*)=1 AND bool_and(country='JP') FROM loop_detail_tasks")
	assertDB(t, p, "SELECT indexed_at IS NULL FROM loop_detail_events WHERE country='BR'")
	assertDB(t, p, "SELECT NOT EXISTS (SELECT FROM search_watches WHERE active)")
	for range 3 {
		_, err := s.prepareLoop(ctx)
		check(t, err)
	}
	assertDB(t, p, "SELECT count(*)>0 AND bool_and(country='JP') FROM loop_rounds")
	selectLoopMarket(t, s, "BR", "pt-BR")
	details(t, s)
	assertDB(t, p, "SELECT count(*)=1 FROM loop_detail_tasks WHERE country='BR'")
}

func TestLoopTargetPartialLookupJoin(t *testing.T) {
	s := detailService(t, 20)
	ctx, p := t.Context(), s.pool
	loopSynced(t, p)
	selectLoopMarket(t, s, "BR", "pt-BR")
	trackedSearch(t, s, apple.Query{Country: "BR", Term: "join"}, 1, incompleteBody(detailIDs(20)))
	details(t, s)
	dispatch(t, s)
	selectLoopMarket(t, s, "JP", "ja")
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
	switchLoop(t, p, true)
	assertDB(t, p, `SELECT count(*)=1 AND bool_and(cardinality(r.ids)=19 AND NOT (5=ANY(r.ids)) AND j.state='pending')
 FROM lookup_runs r JOIN river_job j ON r.job_id=j.id WHERE r.id<>$1`, tickets[0].RunID)
	selectLoopMarket(t, s, "BR", "pt-BR")
	_, err = p.Exec(ctx, "UPDATE apple_budget SET next_at=now()")
	check(t, err)
	awaitDetail(t, p, "SELECT count(*)=2 FROM lookup_runs WHERE state='done'")
	assertDB(t, p, "SELECT count(*)=3 FROM http_responses")
}
