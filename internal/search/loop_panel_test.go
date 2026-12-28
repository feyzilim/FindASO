package search

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"findaso/internal/apple"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type listedKeyword struct {
	ID       int64 `json:"watch_id"`
	Term     string
	Sources  []string
	Interval int `json:"interval_seconds"`
}

func watchPage(t *testing.T, p *pgxpool.Pool, q WatchQuery, total int64) []listedKeyword {
	t.Helper()
	if q.Limit == 0 {
		q.Limit = 20
	}
	got, err := ListWatches(t.Context(), p, q)
	check(t, err)
	var rows []listedKeyword
	check(t, json.Unmarshal(got.Items, &rows))
	if got.Total != total || rows == nil {
		t.Fatalf("%+v: %d, %s", q, got.Total, got.Items)
	}
	return rows
}

func TestLoopPanelSources(t *testing.T) {
	ctx, s := t.Context(), detailService(t, 0)
	p := s.pool
	loopSynced(t, p)
	queueMarket(t, s, "BR", "pt-BR", 2)
	switchLoop(t, p, true)
	watchPage(t, p, WatchQuery{Source: "automatic"}, 0)
	dispatch(t, s)
	id := queuedLoopRun(t, s, "BR")
	auto := watchPage(t, p, WatchQuery{Source: "automatic"}, 1)
	if auto[0].Interval != 0 || fmt.Sprint(auto[0].Sources) != "[loop]" {
		t.Fatal(auto)
	}
	watchPage(t, p, WatchQuery{Source: "manual"}, 0)
	_, err := s.fetch(ctx, id)
	check(t, err)
	check(t, s.Process(ctx, id))
	st, err := LoopProgress(ctx, p, "BR", "pt-BR")
	check(t, err)
	if st.Zero != 1 || st.Searched != 1 || st.Reused != 0 || st.Failed != 0 || st.UpdatedAt.IsZero() {
		t.Fatal(st)
	}
	ticket, err := s.Start(ctx, apple.Query{Country: "BR", Term: "word1"}, Options{})
	check(t, err)
	if ticket.RunID != id {
		t.Fatal(ticket)
	}
	for _, source := range []string{"all", "manual", "automatic"} {
		got := watchPage(t, p, WatchQuery{Source: source, Country: "BRA", Locale: "pt-BR", Text: "WORD", Sort: "-popularity_score"}, 1)
		if fmt.Sprint(got[0].Sources) != "[loop manual]" {
			t.Fatal(got)
		}
	}
	_, err = s.Start(ctx, apple.Query{Country: "BR", Locale: "en-GB", Term: "word1"}, Options{Every: MinInterval})
	check(t, err)
	watchPage(t, p, WatchQuery{View: "tracking", Exact: "WORD1", Country: "BR", Locale: "en-GB", Limit: 1}, 1)
	watchPage(t, p, WatchQuery{View: "quick", Text: "word", Limit: 5}, 2)
	check(t, HideSearch(ctx, p, ticket.WatchID))
	check(t, s.Process(ctx, id))
	watchPage(t, p, WatchQuery{Source: "automatic"}, 0)
	watchPage(t, p, WatchQuery{View: "quick", Text: "word", Limit: 5}, 1)
	watchPage(t, p, WatchQuery{View: "tracking"}, 1)
}

func TestLoopPanelPages(t *testing.T) {
	ctx, s := t.Context(), detailService(t, 0)
	p := s.pool
	for i := 1; i <= 24; i++ {
		_, err := s.Start(ctx, apple.Query{Country: "TR", Locale: "tr", Term: fmt.Sprintf("IŞIK %02d", i)}, Options{Every: time.Duration(23+i) * time.Hour})
		check(t, err)
	}
	for _, order := range []string{"-interval_seconds", "-next_at", "-watch_id", "difficulty_score", "-popularity_score"} {
		q := WatchQuery{Source: "manual", Country: "TR", Locale: "tr", Text: "IŞIK", Sort: order}
		first := watchPage(t, p, q, 24)
		q.Offset = 20
		last := watchPage(t, p, q, 24)
		if len(first) != 20 || len(last) != 4 || first[0].ID != 24 || last[3].ID != 1 {
			t.Fatal(order, first, last)
		}
		q.Offset = 24
		if len(watchPage(t, p, q, 24)) != 0 {
			t.Fatal("past end")
		}
	}
	watchPage(t, p, WatchQuery{Text: "%"}, 0)
	watchPage(t, p, WatchQuery{Text: "_"}, 0)
	rows := watchPage(t, p, WatchQuery{Text: "IŞIK 0", Sort: "interval_seconds", Limit: 1}, 9)
	if rows[0].ID != 1 {
		t.Fatal(rows)
	}
}

func TestLoopPanelIntake(t *testing.T) {
	ctx, s := t.Context(), detailService(t, 0)
	p := s.pool
	loopSynced(t, p)
	switchLoop(t, p, true)
	trackedSearch(t, s, apple.Query{Country: "BR", Term: "mente"}, 1, detailBody(detailIDs(2), "1"))
	details(t, s)
	assertDB(t, p, "SELECT count(*)=2 AND bool_and(subtitle_id IS NULL) FROM loop_ready_sources")
	for range 2 {
		dispatch(t, s)
		_, err := p.Exec(ctx, "UPDATE subtitle_requests SET state='failed' WHERE state='queued'")
		check(t, err)
		details(t, s)
	}
	checkWords := func(n int64) {
		st, err := LoopProgress(ctx, p, "BR", "pt-BR")
		check(t, err)
		if st.NextRoundWords == nil || *st.NextRoundWords != n || (st.OldestWord == nil) != (n == 0) {
			t.Fatal(st)
		}
	}
	// Shared title token once, two different numbers, known term excluded.
	checkWords(3)
	// An older binary can change a ready source without writing the
	// optional keys. They must not describe the replacement source.
	_, err := p.Exec(ctx, `UPDATE loop_ready_sources SET description_id=CASE
        WHEN description_id IS NULL THEN source_id END`)
	check(t, err)
	st, err := LoopProgress(ctx, p, "BR", "pt-BR")
	check(t, err)
	if st.NextRoundWords != nil || st.OldestWord != nil {
		t.Fatal(st)
	}
	_, err = s.prepareLoop(ctx)
	check(t, err)
	checkWords(0)
}

func TestLoopPanelUpgrade(t *testing.T) {
	p := databaseSeeded(t, func(db *pgxpool.Pool) {
		seedDiscoverySchema(t, db, "030_loop_details.sql")
		_, err := db.Exec(t.Context(), `INSERT INTO apple_storefront_locales VALUES ('BR','BRA','Brazil','pt-BR',true,'pt_br',current_date);
            INSERT INTO loop_markets(country,locale) VALUES('BR','pt-BR');
            INSERT INTO search_watches(term,country,language,result_limit,interval_seconds,active,keyword_key,locale)
            VALUES('unknown','BR','pt_br',200,0,false,'unknown','pt-BR'),('tracked','BR','pt_br',200,86400,false,'tracked','pt-BR')`)
		check(t, err)
	})
	watchPage(t, p, WatchQuery{Source: "manual"}, 1)
	watchPage(t, p, WatchQuery{Source: "automatic"}, 0)
	watchPage(t, p, WatchQuery{}, 2)
}

func TestLoopPanelManualBeforeLoop(t *testing.T) {
	ctx, s := t.Context(), detailService(t, 0)
	p := s.pool
	loopSynced(t, p)
	for _, term := range []string{"mente", "hidden", "history"} {
		trackedSearch(t, s, apple.Query{Country: "BR", Term: term}, 1, detailBody(detailIDs(1), "1"))
	}
	check(t, HideSearch(ctx, p, 2))
	for _, term := range []string{"empty", "pending"} {
		_, err := p.Exec(ctx, "UPDATE apple_budget SET next_at=now()")
		check(t, err)
		ticket, err := s.Start(ctx, apple.Query{Country: "BR", Term: term}, Options{})
		check(t, err)
		_, err = s.fetch(ctx, ticket.RunID)
		check(t, err)
		if term == "empty" {
			check(t, s.Process(ctx, ticket.RunID))
		}
	}
	switchLoop(t, p, true)
	queueMarket(t, s, "BR", "pt-BR", 0)
	r := loopRound{id: 1, country: "BR", locale: "pt-BR"}
	check(t, pgx.BeginFunc(ctx, p, func(tx pgx.Tx) error {
		if err := r.store(ctx, tx, []loopEntry{{Key: "history", Term: "history"}}, true); err != nil {
			return err
		}
		var terms []loopEntry
		for _, term := range []string{"mente", "hidden", "empty", "pending"} {
			terms = append(terms, loopEntry{Key: term, Term: term, Depth: 1})
		}
		return r.store(ctx, tx, terms, false)
	}))
	for _, source := range []string{"manual", "automatic", "all"} {
		total := int64(4)
		if source == "automatic" {
			total = 3
		}
		rows := watchPage(t, p, WatchQuery{Source: source}, total)
		for _, row := range rows {
			if row.Term == "hidden" || (row.Term != "history" && fmt.Sprint(row.Sources) != "[loop manual]") {
				t.Fatal(rows)
			}
		}
	}
	assertDB(t, p, "SELECT count(*)=1 FROM loop_dispatches")
	assertDB(t, p, "SELECT count(*)=1 FROM loop_candidates WHERE state='shared'")
	st, err := LoopProgress(ctx, p, "BR", "pt-BR")
	check(t, err)
	if st.Searched != 0 || st.Reused != 2 || st.Zero != 1 {
		t.Fatal(st)
	}
}
