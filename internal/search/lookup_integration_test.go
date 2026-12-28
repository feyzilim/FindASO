package search

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"findaso/internal/apple"
	"findaso/internal/archive"
	"findaso/internal/catalog"
)

type testApple struct {
	fetchFunc
	lookup func(context.Context, apple.LookupQuery) (apple.Response, error)
}

func (a testApple) Lookup(ctx context.Context, q apple.LookupQuery) (apple.Response, error) {
	return a.lookup(ctx, q)
}

func assertDB(t *testing.T, p *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	var ok bool
	check(t, p.QueryRow(t.Context(), sql, args...).Scan(&ok))
	if !ok {
		t.Fatalf("DB assertion failed: %s (%v)", sql, args)
	}
}

func TestCatalogDiscoveryBatches(t *testing.T) {
	p, ctx := database(t), t.Context()
	var found []string
	for i := 200; i > 0; i-- {
		found = append(found, fmt.Sprintf(`{"trackId":%d,"extra":true}`, i))
	}
	body := `{"resultCount":200,"results":[` + strings.Join(found, ",") + "]}"
	s, err := New(p, testApple{fetchFunc: func(context.Context, apple.Query) (apple.Response, error) {
		return apple.Response{Status: 200, Body: []byte(body)}, nil
	}})
	check(t, err)
	search, err := s.Start(ctx, apple.Query{Country: "AT", Term: "demo"}, Options{Lookup: true})
	check(t, err)
	_, err = s.fetch(ctx, search.RunID)
	check(t, err)
	tickets, err := s.process(ctx, search.RunID, liveSearch)
	check(t, err)
	if len(tickets) != 200 {
		t.Fatal(len(tickets))
	}
	assertDB(t, p, `SELECT count(*)=10 AND bool_and(cardinality(ids)=20 AND language='de_de' AND country='AT')
        FROM lookup_runs`)
	assertDB(t, p, `SELECT count(*)=200 AND count(DISTINCT track_id)=200 FROM app_observations WHERE source='search'`)
	assertDB(t, p, `SELECT count(*)=200 FROM search_results`)
	check(t, s.Process(ctx, search.RunID))
	q := apple.LookupQuery{IDs: []int64{1, 2, 3, 99, 100}, Country: "AT"}
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			reused, err := s.Catalog.Start(ctx, q, false)
			if err != nil {
				t.Error(err)
				return
			}
			for _, v := range reused {
				if v != tickets[v.TrackID-1] {
					t.Error(v)
				}
			}
		})
	}
	wg.Wait()
	again, err := s.LookupSearch(ctx, search.RunID)
	check(t, err)
	if !slices.Equal(again, tickets) {
		t.Fatal("repeated discovery created new tickets")
	}
	assertDB(t, p, `SELECT count(*)=10 FROM river_job WHERE kind='lookup_fetch'`)
	q.Locale = "en-GB"
	_, err = s.Catalog.Start(ctx, q, false)
	check(t, err)
	q.Country = "GB"
	_, err = s.Catalog.Start(ctx, q, false)
	check(t, err)
	assertDB(t, p, `SELECT count(*)=12 FROM lookup_runs`)
	if _, err = p.Exec(ctx, "DELETE FROM app_observations"); err == nil {
		t.Fatal("mutable observations")
	}
	if _, err = p.Exec(ctx, "UPDATE app_versions SET metadata='{}'"); err == nil {
		t.Fatal("mutable versions")
	}
	if _, err = p.Exec(ctx, "INSERT INTO http_attempts(url,lookup_run_id,run_id) VALUES('bad',1,1)"); err == nil {
		t.Fatal("ambiguous archive owner")
	}
}

func TestCatalogRiverPipeline(t *testing.T) {
	p := database(t)
	ctx, cancel := context.WithTimeout(t.Context(), 18*time.Second)
	defer cancel()
	until := time.Now().Add(48 * time.Hour)
	var calls atomic.Int32
	const raw = ` {"resultCount":1,"results":[{"trackId":91,"kind":"software","price":1.99,"newKey":{"x":true}}]} `
	s, err := New(p, testApple{
		fetchFunc: func(context.Context, apple.Query) (apple.Response, error) {
			return apple.Response{Status: 200, Body: []byte(page)}, nil
		},
		lookup: func(_ context.Context, q apple.LookupQuery) (apple.Response, error) {
			calls.Add(1)
			if !slices.Equal(q.IDs, []int64{72, 91}) || q.Country != "TR" || q.Locale != "tr" || q.Language != "tr_tr" {
				t.Errorf("unexpected lookup: %+v", q)
			}
			return apple.Response{Status: 200, ContentLanguage: "tr", Body: []byte(raw), FreshUntil: &until}, nil
		},
	})
	check(t, err)
	ticket, err := s.Start(ctx, apple.Query{Country: "TR", Locale: "tr", Term: "demo"}, Options{Lookup: true})
	check(t, err)
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx) }()
	defer func() { cancel(); check(t, <-done) }()
	state, err := s.Wait(ctx, ticket.RunID)
	check(t, err)
	if state != "done" {
		t.Fatal(state)
	}
	var runID int64
	check(t, p.QueryRow(ctx, "SELECT id FROM lookup_runs").Scan(&runID))
	state, err = s.Catalog.Wait(ctx, runID)
	check(t, err)
	if state != "done" {
		t.Fatal(state)
	}
	assertDB(t, p, `SELECT count(*)=2 AND max(started_at)-min(started_at)>interval '2.9 seconds' FROM http_attempts`)
	check(t, s.Catalog.Process(ctx, runID))
	check(t, s.Process(ctx, ticket.RunID))
	d, err := catalog.Detail(ctx, p, 91, "TR", "tr")
	check(t, err)
	if d.Source != "lookup" || !strings.Contains(string(d.Metadata), "newKey") || *d.ContentLanguage != "tr" {
		t.Fatal(d)
	}
	rec, err := archive.Load(ctx, p, d.AttemptID)
	check(t, err)
	if string(rec.Body) != raw {
		t.Fatal("archive bytes changed")
	}
	d, err = catalog.Detail(ctx, p, 72, "TR", "tr")
	check(t, err)
	if d.Source != "search" || d.LatestLookup == nil || d.LatestLookup.Returned || d.WatchID != ticket.WatchID {
		t.Fatal(d)
	}
	summary, err := catalog.Run(ctx, p, runID)
	check(t, err)
	var got struct {
		Apps     []struct{ Returned bool }
		Attempts []struct{ Status int }
	}
	check(t, json.Unmarshal(summary, &got))
	if len(got.Apps) != 2 || got.Apps[0].Returned || !got.Apps[1].Returned || len(got.Attempts) != 1 || got.Attempts[0].Status != 200 {
		t.Fatal(string(summary))
	}
	q := apple.LookupQuery{IDs: []int64{91, 72}, Country: "TR", Locale: "tr"}
	re, err := s.Catalog.Start(ctx, q, true)
	check(t, err)
	for _, v := range re {
		if v.Source != "cache" || v.RunID != runID || !v.Active || v.NextAt == nil || v.NextAt.Sub(until).Abs() > time.Millisecond {
			t.Fatal(v)
		}
	}
	check(t, s.Schedule(ctx))
	if calls.Load() != 1 {
		t.Fatal(calls.Load())
	}
	assertDB(t, p, `SELECT count(*)=4 FROM app_observations`)
	assertDB(t, p, `SELECT count(*)=1 FROM lookup_targets WHERE single_request AND track_id=72`)
}

func TestLookupReplayAndCalendar(t *testing.T) {
	p, ctx := database(t), t.Context()
	s, err := New(p, testApple{})
	check(t, err)
	q := apple.LookupQuery{IDs: []int64{1, 2, 3, 4}, Country: "AT"}
	tickets, err := s.Catalog.Start(ctx, q, true)
	check(t, err)
	id := tickets[0].RunID
	// Archive committed, process job lost. Restart must only parse locally.
	var attempt int64
	check(t, pgx.BeginFunc(ctx, p, func(tx pgx.Tx) error {
		var err error
		attempt, err = archive.BeginLookup(ctx, tx, id, q.URL())
		if err != nil {
			return err
		}
		raw := `{"resultCount":3,"results":[{"trackId":4,"kind":"software"},{"trackId":3,"kind":"software"},{"trackId":1,"kind":"software"}]}`
		if err = archive.Save(ctx, tx, attempt, archive.Response{Status: 200, Body: []byte(raw), ReceivedAt: time.Now().Add(-25 * time.Hour)}); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE lookup_runs SET state='processing',attempt_id=$2,job_id=NULL,reuse_until=now()-interval '1h' WHERE id=$1`, id, attempt)
		return err
	}))
	restarted, err := New(p, testApple{})
	check(t, err)
	check(t, restarted.Schedule(ctx))
	assertDB(t, p, `SELECT j.kind='lookup_parse' FROM lookup_runs r JOIN river_job j ON j.id=r.job_id WHERE r.id=$1`, id)
	check(t, restarted.Catalog.Process(ctx, id))
	q.IDs = []int64{1}
	check(t, restarted.Catalog.Pause(ctx, q))
	check(t, restarted.Schedule(ctx))
	check(t, restarted.Schedule(ctx))
	assertDB(t, p, `SELECT count(*)=2 AND bool_or(ids=ARRAY[2]::bigint[]) AND bool_or(ids=ARRAY[3,4]::bigint[])
        FROM lookup_runs WHERE state='queued'`)
	check(t, restarted.Catalog.Process(ctx, id))
	assertDB(t, p, `SELECT count(*)=1 FROM http_attempts`)
	assertDB(t, p, `SELECT count(*)=3 FROM lookup_targets WHERE next_at IS NULL`)
}

func TestLookupFailureAndThrottle(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		err    error
		state  string
	}{
		{"rate", 429, "slow down", nil, "queued"},
		{"timeout", 0, "partial", context.DeadlineExceeded, "queued"},
		{"malformed", 200, "{", nil, "invalid"},
		{"foreign", 200, `{"resultCount":1,"results":[{"kind":"software","trackId":22}]}`, nil, "invalid"},
		{"permanent", 400, "bad", nil, "failed"},
		{"empty", 200, `{"resultCount":0,"results":[]}`, nil, "done"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := database(t)
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			s, err := New(p, testApple{lookup: func(context.Context, apple.LookupQuery) (apple.Response, error) {
				return apple.Response{Status: tc.status, Body: []byte(tc.body)}, tc.err
			}})
			check(t, err)
			q := apple.LookupQuery{IDs: []int64{91}, Country: "US"}
			tickets, err := s.Catalog.Start(ctx, q, false)
			check(t, err)
			done := make(chan error, 1)
			go func() { done <- s.Run(ctx) }()
			defer func() { cancel(); check(t, <-done) }()
			var attempt int64
			for {
				err = p.QueryRow(ctx, `SELECT h.attempt_id FROM http_responses h JOIN http_attempts a ON a.id=h.attempt_id
                    JOIN lookup_runs r ON r.id=a.lookup_run_id WHERE r.state=$1`, tc.state).Scan(&attempt)
				if !errors.Is(err, pgx.ErrNoRows) {
					break
				}
				time.Sleep(40 * time.Millisecond)
			}
			check(t, err)
			r, err := archive.Load(ctx, p, attempt)
			check(t, err)
			if string(r.Body) != tc.body || r.Status != tc.status {
				t.Fatal(r)
			}
			if tc.state == "queued" {
				assertDB(t, p, `SELECT retry_at>now() AND error_message<>'' FROM lookup_runs`)
				if tc.status == 429 {
					assertDB(t, p, `SELECT next_at>now()+interval '50 seconds' FROM apple_budget`)
					// Lock check via the Search fetcher using the same DB.
					sibling, err := New(p, nil)
					check(t, err)
					first, err := sibling.Start(ctx, query, Options{})
					check(t, err)
					req, delay, err := sibling.begin(ctx, first.RunID)
					check(t, err)
					if req.id != 0 || delay < 45*time.Second {
						t.Fatal("Search bypassed Lookup throttle")
					}
				}
			} else {
				again, err := s.Catalog.Start(ctx, q, false)
				check(t, err)
				if again[0].RunID != tickets[0].RunID || again[0].NextAt == nil {
					t.Fatal(again)
				}
				if tc.state == "done" {
					if again[0].Source != "archive" || time.Until(*again[0].NextAt) < 23*time.Hour {
						t.Fatal(again)
					}
				} else if again[0].Source != "backoff" {
					t.Fatal(again)
				}
			}
			if tc.state != "done" {
				assertDB(t, p, `SELECT count(*)=0 FROM app_observations`)
			}
		})
	}
}

func TestLocalReplayBeforeLiveDiscovery(t *testing.T) {
	p, ctx := database(t), t.Context()
	s, err := New(p, testApple{fetchFunc: func(context.Context, apple.Query) (apple.Response, error) {
		return apple.Response{Status: 200, Body: []byte(page)}, nil
	}})
	check(t, err)
	tk, err := s.Start(ctx, query, Options{Lookup: true})
	check(t, err)
	_, err = s.fetch(ctx, tk.RunID)
	check(t, err)
	// A local replay acquires the lock before the original parse job.
	check(t, s.Process(ctx, tk.RunID))
	assertDB(t, p, "SELECT count(*)=0 FROM lookup_runs")
	tickets, err := s.process(ctx, tk.RunID, liveSearch)
	check(t, err)
	if len(tickets) != 2 {
		t.Fatalf("discovery lost after replay: %v", tickets)
	}
	// The worker itself may be delivered twice, including after cache expiry.
	_, err = p.Exec(ctx, "UPDATE lookup_targets SET next_at=now()-interval '1 minute'")
	check(t, err)
	_, err = s.process(ctx, tk.RunID, liveSearch)
	check(t, err)
	check(t, s.Process(ctx, tk.RunID))
	assertDB(t, p, "SELECT count(*)=1 FROM lookup_runs")
	assertDB(t, p, "SELECT count(*)=2 FROM app_observations WHERE source='search'")
}

func TestTrackedLocalePreservesDefaultChoice(t *testing.T) {
	p, ctx := database(t), t.Context()
	s, err := New(p, testApple{})
	check(t, err)
	_, err = s.Catalog.Start(ctx, apple.LookupQuery{IDs: []int64{91, 92}, Country: "AT"}, true)
	check(t, err)
	_, err = s.Catalog.Start(ctx, apple.LookupQuery{IDs: []int64{92}, Country: "AT", Locale: "de-DE"}, true)
	check(t, err)
	_, err = p.Exec(ctx, "UPDATE lookup_runs SET state='failed'; UPDATE lookup_targets SET next_at=now()-interval '1 minute'")
	check(t, err)
	check(t, s.Schedule(ctx))
	assertDB(t, p, `SELECT count(*)=2 AND bool_or(ids=ARRAY[91]::bigint[] AND requested_locale='')
        AND bool_or(ids=ARRAY[92]::bigint[] AND requested_locale='de-DE') AND bool_and(locale='de-DE')
        FROM lookup_runs WHERE state='queued'`)
}

func TestFirstLookupWithFutureTargetTimestamp(t *testing.T) {
	ctx, s := t.Context(), lookupSearchService(t)
	// Simulate a new target whose default now() is ahead of the enqueue
	// statement. There is no previous request to reuse or wait for.
	_, err := s.pool.Exec(ctx, `INSERT INTO lookup_targets(track_id,country,locale,next_at)
		VALUES(91,'BR','pt-BR',now()+interval '1 minute')`)
	check(t, err)
	q := apple.LookupQuery{IDs: []int64{91}, Country: "BR", Locale: "pt-BR"}
	first, err := s.Catalog.Start(ctx, q, false)
	check(t, err)
	if len(first) != 1 || first[0].RunID <= 0 || first[0].Source != "queued" {
		t.Fatalf("missing first lookup: %+v", first)
	}
	again, err := s.Catalog.Start(ctx, q, false)
	check(t, err)
	if !slices.Equal(first, again) {
		t.Fatalf("first lookup not shared: %+v %+v", first, again)
	}
	assertDB(t, s.pool, "SELECT count(*)=1 FROM river_job WHERE kind='lookup_fetch'")
}

func TestLookupLocaleIsolationAndIdenticalContent(t *testing.T) {
	p := database(t)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	s, err := New(p, testApple{lookup: func(_ context.Context, q apple.LookupQuery) (apple.Response, error) {
		wire := map[string]string{"de-DE": "de_de", "en-GB": "en_gb"}[q.Locale]
		if wire == "" || q.Country != "AT" || q.Language != wire || !strings.HasSuffix(q.URL(), "&lang="+wire) {
			return apple.Response{}, fmt.Errorf("unexpected locale: %+v", q)
		}
		// One app localizes its listing. The other publishes the same text in both languages.
		body := fmt.Sprintf(`{"resultCount":2,"results":[{"kind":"software","trackId":91,"description":%q},{"kind":"software","trackId":92,"description":"same"}]}`, q.Locale)
		return apple.Response{Status: 200, Body: []byte(body)}, nil
	}})
	check(t, err)
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx) }()
	defer func() { cancel(); check(t, <-done) }()
	runs := map[string]int64{}
	for _, locale := range []string{"de-DE", "en-GB", "de-DE"} {
		q := apple.LookupQuery{Country: "AT", Locale: locale, IDs: []int64{91, 92}}
		tickets, err := s.Catalog.Start(ctx, q, false)
		check(t, err)
		id := tickets[0].RunID
		if old := runs[locale]; old != 0 && old != id {
			t.Fatalf("same locale missed cache: %v", tickets)
		}
		runs[locale] = id
		state, err := s.Catalog.Wait(ctx, id)
		check(t, err)
		if state != "done" {
			t.Fatal(state)
		}
		for track, text := range map[int64]string{91: locale, 92: "same"} {
			d, err := catalog.Detail(ctx, p, track, "AT", locale)
			check(t, err)
			var listing struct{ Description string }
			check(t, json.Unmarshal(d.Metadata, &listing))
			if d.Locale != locale || listing.Description != text || d.Source != "lookup" {
				t.Fatalf("wrong detail: %s %v", locale, d)
			}
		}
	}
	assertDB(t, p, `SELECT count(*)=2 FROM http_attempts`)
	assertDB(t, p, `SELECT count(*)=4 AND count(DISTINCT version_id)=3 FROM app_observations`)
}
