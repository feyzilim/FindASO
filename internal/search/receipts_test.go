package search

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"findaso/internal/apple"
)

func TestSearchReceiptUpgradeAndRetry(t *testing.T) {
	ctx := t.Context()
	p := databaseSeeded(t, func(owner *pgxpool.Pool) {
		seedDiscoverySchema(t, owner, "032_loop_efficiency.sql")
		_, err := owner.Exec(ctx, `INSERT INTO apple_storefront_locales VALUES ('TR','TUR','Türkiye','tr',true,'tr_tr',current_date);
			INSERT INTO search_watches(term,country,language,result_limit,interval_seconds,active,keyword_key,locale,requested_locale)
			VALUES ('eski','TR','tr_tr',200,0,false,'eski','tr','tr');
			INSERT INTO search_runs(watch_id,scheduled_at) VALUES (1,now())`)
		check(t, err)
	})
	s, err := New(p, testApple{})
	check(t, err)
	old, err := s.Start(ctx, apple.Query{Country: "TR", Locale: "tr", Term: "eski"}, Options{})
	check(t, err)
	if old.RunID != 1 {
		t.Fatal(old)
	}
	assertDB(t, p, "SELECT count(*)=0 FROM search_receipts")
	opts := Options{Lookup: true, RequestID: "95f052cd-fbe7-4960-bcf1-fa3100670701"}
	q := apple.Query{Country: "TR", Locale: "tr", Term: "IŞIK  İLAÇ"}
	var tickets [6]Ticket
	var wg sync.WaitGroup
	for i := range tickets {
		wg.Go(func() {
			res, err := s.Start(ctx, q, opts)
			if err != nil {
				t.Error(err)
			}
			tickets[i] = res
		})
	}
	wg.Wait()
	first := tickets[0]
	if first.RunID <= 1 || !first.RequestedLookup {
		t.Fatal(first)
	}
	for _, res := range tickets[1:] {
		if res != first {
			t.Fatal(tickets)
		}
	}
	assertDB(t, p, `SELECT (SELECT count(*)=1 FROM search_receipts) AND (SELECT count(*)=2 FROM search_runs)
		AND (SELECT count(*)=1 FROM river_job WHERE kind='search_fetch')`)
	r, err := s.SearchReceipt(ctx, opts.RequestID)
	check(t, err)
	if !r.Found || r.RunID != first.RunID || !r.Lookup || r.Country != "TR" || r.Locale != "tr" || r.Term != "ışık  ilaç" {
		t.Fatal(r)
	}
	// A lost reply retried after cancellation must not start a replacement run.
	_, err = s.Cancel(ctx, first.RunID)
	check(t, err)
	again, err := s.Start(ctx, q, opts)
	check(t, err)
	if first != again {
		t.Fatal(again)
	}
	for _, tc := range []struct {
		q      apple.Query
		lookup bool
	}{
		{q, false}, {apple.Query{Country: "TR", Term: "kitap"}, true}, {apple.Query{Country: "US", Term: q.Term}, true},
	} {
		if _, err := s.Start(ctx, tc.q, Options{RequestID: opts.RequestID, Lookup: tc.lookup}); !errors.Is(err, ErrReceiptConflict) {
			t.Fatal("expected conflict", err)
		}
	}
	assertDB(t, p, "SELECT count(*)=2 FROM search_runs")
	if _, err := p.Exec(ctx, "DELETE FROM search_receipts"); err == nil {
		t.Fatal("receipts must be immutable")
	}
}

func TestSearchReceiptOnCacheHit(t *testing.T) {
	s, ctx := lookupSearchService(t), t.Context()
	q := apple.Query{Country: "BR", Term: "calma hoje"}
	id := trackedSearch(t, s, q, 1, page)
	_, err := s.pool.Exec(ctx, "UPDATE search_runs SET reuse_until=now()+interval '1 hour' WHERE id=$1", id)
	check(t, err)
	q.Term = "Calma  Hoje"
	opts := Options{RequestID: "b1fc939d-5080-4c64-9c43-4611ed79bb41"}
	first, err := s.Start(ctx, q, opts)
	check(t, err)
	if first.ReuseUntil.IsZero() {
		t.Fatal(first)
	}
	// Expiration changes a fresh request but must not change this receipt.
	_, err = s.pool.Exec(ctx, "UPDATE search_runs SET reuse_until=now()-interval '1 minute'")
	check(t, err)
	again, err := s.Start(ctx, q, opts)
	check(t, err)
	if first != again {
		t.Fatal(first, again)
	}
	r, err := s.SearchReceipt(ctx, opts.RequestID)
	check(t, err)
	if !r.Found || r.Term != "calma  hoje" {
		t.Fatal(r)
	}
	assertDB(t, s.pool, "SELECT count(*)=1 FROM search_runs")
	opts.Every = time.Hour * 24
	if _, err := s.Start(ctx, q, opts); !errors.Is(err, ErrReceiptID) {
		t.Fatal(err)
	}
}
