package search

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"findaso/internal/apple"
	"findaso/internal/archive"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestAppFinderIsolationAndReuse(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	pool := databaseSeeded(t, func(p *pgxpool.Pool) {
		seedDiscoverySchema(t, p, "044_discoveries.sql")
		_, err := p.Exec(ctx, `INSERT INTO apple_storefront_locales VALUES ('AT','AUT','Austria','en-GB',false,'en_gb',current_date),('AT','AUT','Austria','de-DE',true,'de_de',current_date)`)
		check(t, err)
	})
	q := apple.Query{Term: "  Test   App ", Country: "AT", Locale: "en-GB"}
	var calls atomic.Int32
	start, release := make(chan struct{}), make(chan struct{})
	const raw = ` {"resultCount":2,"results":[{"trackId":9007199254740993,"trackName":"Test App","artistName":"Acme","artworkUrl100":"https://is1.mzstatic.com/art.png"},{"trackId":9007199254740993}]} `
	svc, err := New(pool, fetchFunc(func(ctx context.Context, in apple.Query) (apple.Response, error) {
		if in.Term != "test app" || in.Country != "AT" || in.Language != "en_gb" || !strings.Contains(in.URL(), "limit=200") {
			t.Error(in)
		}
		if calls.Add(1) == 1 {
			close(start)
		}
		select {
		case <-release:
		case <-ctx.Done():
			return apple.Response{}, ctx.Err()
		}
		return apple.Response{Status: 200, Body: []byte(raw)}, nil
	}))
	check(t, err)
	stopped := make(chan error, 1)
	go func() { stopped <- svc.Run(ctx) }()
	defer func() { cancel(); check(t, <-stopped) }()
	done := make(chan error, 2)
	find := func() {
		data, err := svc.FindApps(ctx, q)
		if err == nil && string(data) != `[{"track_id":"9007199254740993","name":"Test App","artist":"Acme","icon":"https://is1.mzstatic.com/art.png"}]` {
			err = errors.New("incorrect response: " + string(data))
		}
		done <- err
	}
	go find()
	select {
	case <-start:
	case e := <-done:
		t.Fatal(e)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	go find()
	close(release)
	check(t, <-done)
	check(t, <-done)
	q.Term = "Test App"
	find()
	check(t, <-done)
	if calls.Load() != 1 {
		t.Fatal("duplicate call")
	}
	assertDB(t, pool, `SELECT count(*)=1 AND bool_and(state='done') AND NOT EXISTS(SELECT FROM search_watches)
 AND NOT EXISTS(SELECT FROM search_runs) AND NOT EXISTS(SELECT FROM tracked_apps) AND NOT EXISTS(SELECT FROM lookup_runs)
 AND EXISTS(SELECT FROM river_job WHERE kind='app_finder_parse') FROM app_finder_requests`)
	var id int64
	check(t, pool.QueryRow(ctx, "SELECT id FROM http_attempts WHERE finder_id IS NOT NULL").Scan(&id))
	rec, err := archive.Load(ctx, pool, id)
	check(t, err)
	if string(rec.Body) != raw {
		t.Fatal("raw response changed")
	}
	q.Locale = "de-DE"
	cancelled, stop := context.WithTimeout(ctx, 50*time.Millisecond)
	defer stop()
	if _, err := svc.FindApps(cancelled, q); !errors.Is(err, context.DeadlineExceeded) || calls.Load() != 1 {
		t.Fatal("cross-market reuse or extra call", err)
	}
}

func TestAppFinderErrors(t *testing.T) {
	ctx := t.Context()
	p := database(t)
	q := apple.Query{Term: "example", Country: "US"}
	for _, tc := range []struct {
		status         int
		body           string
		fetchErr, want error
	}{
		{200, "", nil, ErrFinderResponse}, {200, "{", nil, ErrFinderResponse}, {0, "partial", context.DeadlineExceeded, ErrFinderResponse},
		{200, `{"resultCount":0,"results":[]}`, nil, nil}, {429, "later", nil, ErrFinderBusy},
	} {
		_, err := p.Exec(ctx, "UPDATE apple_budget SET next_at=now()")
		check(t, err)
		s, err := New(p, fetchFunc(func(context.Context, apple.Query) (apple.Response, error) {
			return apple.Response{Status: tc.status, Body: []byte(tc.body)}, tc.fetchErr
		}))
		check(t, err)
		if tc.status == 429 {
			q.Term = "second"
		}
		data, err := s.FindApps(ctx, q)
		if !errors.Is(err, tc.want) || (tc.want == nil && string(data) != "[]") {
			t.Fatal(tc.status, err, string(data))
		}
	}
	assertDB(t, p, "SELECT count(*)=5 FROM http_responses")
	assertDB(t, p, "SELECT next_at>now()+interval '50 seconds' FROM apple_budget")
	q.Term = "Third"
	s, err := New(p, nil)
	check(t, err)
	_, err = s.FindApps(ctx, q)
	if !errors.Is(err, ErrFinderBusy) {
		t.Fatal(err)
	}
}

func TestAppFinderExistingKeyword(t *testing.T) {
	s, ctx := lookupSearchService(t), t.Context()
	q := apple.Query{Term: "Notes", Country: "US"}
	ticket, err := s.Start(ctx, q, Options{})
	check(t, err)
	_, err = s.fetch(ctx, ticket.RunID)
	check(t, err)
	_, err = s.process(ctx, ticket.RunID, liveSearch)
	check(t, err)
	check(t, HideSearch(ctx, s.pool, ticket.WatchID))
	data, err := s.FindApps(ctx, q)
	check(t, err)
	if len(data) < 3 {
		t.Fatal("expected keyword ranks")
	}
	assertDB(t, s.pool, "SELECT hidden_from_searches AND NOT EXISTS(SELECT FROM app_finder_requests) FROM search_watches WHERE id=$1", ticket.WatchID)
}

// The outgoing HTTP response still belongs in the archive when the user
// changes the input before the browser can read the result.
func TestAppFinderAfterDisconnect(t *testing.T) {
	p := database(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s, err := New(p, fetchFunc(func(context.Context, apple.Query) (apple.Response, error) {
		cancel()
		return apple.Response{Status: 200, Body: []byte(page)}, nil
	}))
	check(t, err)
	_, err = s.FindApps(ctx, query)
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	assertDB(t, p, "SELECT state='processing' AND EXISTS(SELECT FROM river_job WHERE kind='app_finder_parse') FROM app_finder_requests")
	var id int64
	check(t, p.QueryRow(t.Context(), "SELECT id FROM app_finder_requests").Scan(&id))
	restarted, err := New(p, nil)
	check(t, err)
	a, err := restarted.finderResults(t.Context(), id)
	check(t, err)
	b, err := restarted.FindApps(t.Context(), query)
	check(t, err)
	if len(a) == 0 || string(a) != string(b) {
		t.Fatal("replay mismatch")
	}
	assertDB(t, p, "SELECT count(*)=1 FROM http_attempts")
}

func TestAppFinderStalledKeyword(t *testing.T) {
	p := database(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	s, err := New(p, nil)
	check(t, err)
	_, err = s.Start(ctx, query, Options{})
	check(t, err)
	_, err = s.FindApps(ctx, query)
	if !errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
		t.Fatalf("admission timeout: %v, parent: %v", err, ctx.Err())
	}
	assertDB(t, p, "SELECT NOT EXISTS(SELECT FROM http_attempts) AND NOT EXISTS(SELECT FROM app_finder_requests)")
}
