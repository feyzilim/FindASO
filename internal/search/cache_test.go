package search

import (
	"bytes"
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"findaso/internal/apple"
	"findaso/internal/archive"
)

func TestReuseIsPerKeywordStorefrontAndLocale(t *testing.T) {
	p := database(t)
	ctx := t.Context()
	calls := 0
	until := time.Now().UTC().Add(26 * time.Hour)
	svc, err := New(p, fetchFunc(func(_ context.Context, q apple.Query) (apple.Response, error) {
		calls++
		if q.Country != "AT" || q.Locale != "de-DE" || q.Language != "de_de" {
			t.Errorf("unexpected selector %+v", q)
		}
		return apple.Response{Body: []byte(page), Status: 200, FreshUntil: &until, CacheControl: "max-age=93600", ContentLanguage: "de"}, nil
	}))
	check(t, err)
	q := apple.Query{Term: "Café Plan", Country: "AT"}
	if _, err = svc.Start(ctx, q, Options{Every: 6 * time.Hour}); err == nil {
		t.Fatal("short interval allowed")
	}
	var count int
	check(t, p.QueryRow(ctx, "SELECT count(*) FROM search_watches").Scan(&count))
	if count != 0 {
		t.Fatal("wrote an invalid watch")
	}
	ticket, err := svc.Start(ctx, q, Options{})
	check(t, err)
	_, err = svc.fetch(ctx, ticket.RunID)
	check(t, err)
	check(t, svc.Process(ctx, ticket.RunID))
	if _, err = svc.Start(ctx, q, Options{Every: 24 * time.Hour}); err == nil {
		t.Fatal("ignored longer freshness")
	}
	q.Term = "  CAFE\u0301   plan  "
	q.Country = "AUT"
	q.Locale = "de-DE"
	hit, err := svc.Start(ctx, q, Options{Every: 48 * time.Hour})
	check(t, err)
	if hit.RunID != ticket.RunID || hit.WatchID != ticket.WatchID || hit.Source != "cache" || hit.ReuseUntil.Sub(until).Abs() > time.Microsecond {
		t.Fatal(hit)
	}
	var out bytes.Buffer
	check(t, TicketResults(ctx, p, &out, hit))
	var data struct {
		Results                  []any
		Source, Locale, Language string
		Count                    int    `json:"result_count"`
		Sent                     string `json:"content_language"`
	}
	check(t, json.Unmarshal(out.Bytes(), &data))
	if data.Source != "cache" || data.Count != 2 || len(data.Results) != 2 || data.Locale != "de-DE" || data.Language != "de_de" || data.Sent != "de" {
		t.Fatal(out.String())
	}
	again, err := svc.Start(ctx, q, Options{})
	check(t, err)
	out.Reset()
	check(t, TicketResults(ctx, p, &out, again))
	check(t, json.Unmarshal(out.Bytes(), &data))
	if again.RunID != hit.RunID || len(data.Results) != 2 {
		t.Fatal(out.String())
	}
	refreshed, err := svc.Refresh(ctx, hit.WatchID)
	check(t, err)
	if refreshed.RunID != ticket.RunID || refreshed.Source != "cache" {
		t.Fatal(refreshed)
	}
	check(t, svc.SetActive(ctx, ticket.WatchID, false))
	check(t, svc.SetActive(ctx, ticket.WatchID, true))
	check(t, svc.Schedule(ctx))
	check(t, p.QueryRow(ctx, "SELECT count(*) FROM search_runs").Scan(&count))
	if count != 1 || calls != 1 {
		t.Fatal(count, calls)
	}
	for _, other := range []apple.Query{
		{Term: q.Term, Country: "AT", Locale: "en-GB"},
		{Term: q.Term, Country: "DE", Locale: "de-DE"},
	} {
		next, err := svc.Start(ctx, other, Options{})
		check(t, err)
		if next.WatchID == ticket.WatchID || next.Source != "queued" {
			t.Fatal(next)
		}
	}
	if _, err = svc.Start(ctx, apple.Query{Country: "AT", Locale: "en-US", Term: "abc"}, Options{}); err == nil {
		t.Fatal("invalid locale")
	}
}

func TestExpiredCacheCoalescesAfterRestart(t *testing.T) {
	p := database(t)
	ctx := t.Context()
	svc, err := New(p, fetchFunc(func(context.Context, apple.Query) (apple.Response, error) {
		stale := time.Now().UTC().Add(-time.Minute)
		return apple.Response{Body: []byte(`{"resultCount":0,"results":[]}`), Status: 200, FreshUntil: &stale, CacheControl: "max-age=0"}, nil
	}))
	check(t, err)
	tick, err := svc.Start(ctx, query, Options{Every: MinInterval})
	check(t, err)
	_, err = svc.fetch(ctx, tick.RunID)
	check(t, err)
	check(t, svc.Process(ctx, tick.RunID))
	restart, err := New(p, nil)
	check(t, err)
	found, err := restart.Refresh(ctx, tick.WatchID)
	check(t, err)
	if found.Source != "archive" || found.RunID != tick.RunID || found.ReuseUntil.Before(time.Now().Add(23*time.Hour)) {
		t.Fatal(found)
	}
	_, err = p.Exec(ctx, "UPDATE search_runs SET reuse_until=now()-interval '1 second';UPDATE search_watches SET next_at=now()-interval '1 second'")
	check(t, err)
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			if i == 0 {
				if err := restart.Schedule(ctx); err != nil {
					t.Error(err)
				}
				return
			}
			newTicket, err := restart.Start(ctx, query, Options{})
			if err != nil || newTicket.RunID == tick.RunID {
				t.Error(newTicket, err)
			}
		})
	}
	wg.Wait()
	// A concurrent manual request may have locked the watch during SKIP LOCKED.
	check(t, restart.Schedule(ctx))
	var runs, attempts, scheduled int
	check(t, p.QueryRow(ctx, `SELECT (SELECT count(*) FROM search_runs),(SELECT count(*) FROM http_attempts),(SELECT count(*) FROM search_watches WHERE next_at>now())`).Scan(&runs, &attempts, &scheduled))
	if runs != 2 || attempts != 1 || scheduled != 1 {
		t.Fatal(runs, attempts, scheduled)
	}
}

func TestWorkerRechecksAfterEnqueueAndRecordsRetryLanguage(t *testing.T) {
	ctx := t.Context()
	p := database(t)
	s, err := New(p, nil)
	check(t, err)
	q := apple.Query{Term: "maps", Country: "AT"}
	first, err := s.Start(ctx, q, Options{})
	check(t, err)
	// A legacy retry has a previous physical request without a language hint.
	_, err = p.Exec(ctx, "UPDATE search_runs SET language='',result_limit=10 WHERE id=$1", first.RunID)
	check(t, err)
	_, err = p.Exec(ctx, "INSERT INTO http_attempts(run_id,url) VALUES($1,'https://itunes.apple.com/search?country=AT')", first.RunID)
	check(t, err)
	req, _, err := s.begin(ctx, first.RunID)
	check(t, err)
	var correct bool
	check(t, p.QueryRow(ctx, `SELECT language='de_de' AND result_limit=200 AND
        (SELECT count(*) FROM http_attempts WHERE url LIKE '%lang=de_de%' AND url LIKE '%limit=200%')=1
        AND (SELECT count(*) FROM http_attempts WHERE url NOT LIKE '%lang=%')=1
        FROM search_runs WHERE id=$1`, first.RunID).Scan(&correct))
	if !correct || req.query.Language != "de_de" {
		t.Fatal("wrong or rewritten language")
	}
	_, err = s.save(ctx, first.RunID, req, archive.Response{ReceivedAt: time.Now(), Status: 200, Body: []byte(page)}, false, 0)
	check(t, err)
	// Let the worker fail after archival. A replay validates this response
	// between the next manual request and the next worker's first attempt.
	_, err = p.Exec(ctx, "UPDATE search_runs SET state='failed' WHERE id=$1", first.RunID)
	check(t, err)
	second, err := s.Refresh(ctx, first.WatchID)
	check(t, err)
	if second.RunID == first.RunID {
		t.Fatal("failed measurement was reused")
	}
	check(t, s.Process(ctx, first.RunID))
	req, delay, err := s.begin(ctx, second.RunID)
	check(t, err)
	var state string
	check(t, p.QueryRow(ctx, "SELECT state FROM search_runs WHERE id=$1", second.RunID).Scan(&state))
	if req.id != 0 || delay != 0 || state != "failed" {
		t.Fatal("superseded work consumed quota", state)
	}
}
