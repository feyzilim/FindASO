package search

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"findaso/internal/apple"
	"findaso/internal/archive"
	"findaso/migrations"
)

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// Only create/drop a fresh data set inside the explicitly isolated test cluster.
func database(t *testing.T) *pgxpool.Pool { t.Helper(); return databaseSeeded(t, nil) }

func databaseSeeded(t *testing.T, seed func(*pgxpool.Pool)) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("FINDASO_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("use compose.test.yaml to run with PostgreSQL")
	}
	ctx := t.Context()
	cfg, err := pgxpool.ParseConfig(url)
	check(t, err)
	if cfg.ConnConfig.Database != "findaso_test" || cfg.ConnConfig.Host != "pgtest" {
		t.Fatal("expected isolated pgtest/findaso_test")
	}
	root, err := pgxpool.NewWithConfig(ctx, cfg.Copy())
	check(t, err)
	t.Cleanup(root.Close)
	db := fmt.Sprintf("case_%d", time.Now().UnixNano())
	_, err = root.Exec(ctx, "CREATE DATABASE "+db)
	check(t, err)
	t.Cleanup(func() {
		_, err := root.Exec(context.Background(), "DROP DATABASE "+db+" WITH (FORCE)")
		if err != nil {
			t.Error(err)
		}
	})
	cfg.ConnConfig.Database = db
	owner, err := pgxpool.NewWithConfig(ctx, cfg.Copy())
	check(t, err)
	t.Cleanup(owner.Close)
	if seed != nil {
		seed(owner)
	}
	check(t, migrations.Apply(ctx, owner, rand.Text()))
	var original, after string
	const limited = "SELECT rolpassword FROM pg_authid WHERE rolname='openaso' AND rolcanlogin AND NOT (rolsuper OR rolcreatedb OR rolcreaterole)"
	check(t, owner.QueryRow(ctx, limited).Scan(&original))
	check(t, migrations.Apply(ctx, owner, rand.Text()))
	check(t, owner.QueryRow(ctx, limited).Scan(&after))
	if original == "" || original != after {
		t.Fatal("migration did not preserve app credentials")
	}
	cfg.ConnConfig.User = "openaso"
	cfg.MaxConns = 10
	pool, err := pgxpool.NewWithConfig(ctx, cfg.Copy())
	check(t, err)
	t.Cleanup(pool.Close)
	return pool
}

type fetchFunc func(context.Context, apple.Query) (apple.Response, error)

func (f fetchFunc) Fetch(ctx context.Context, q apple.Query) (apple.Response, error) {
	return f(ctx, q)
}

var query = apple.Query{Term: "iş & not", Country: "tr"}

const page = ` {"resultCount":2,"results":[{"trackId":91,"trackName":"Not","newField":true},{"trackId":72,"artistName":"Dev"}]} `

func TestRiverLifecycle(t *testing.T) {
	pool := database(t)
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	var calls atomic.Int32
	svc, err := New(pool, fetchFunc(func(_ context.Context, q apple.Query) (apple.Response, error) {
		calls.Add(1)
		if q.Country != "TR" || q.Term != query.Term {
			t.Errorf("unexpected query: %+v", q)
		}
		return apple.Response{Body: []byte(page), Status: 200}, nil
	}))
	check(t, err)
	ticket, err := svc.Start(ctx, query, Options{Every: MinInterval})
	check(t, err)
	other, err := svc.Start(ctx, query, Options{})
	check(t, err)
	if ticket != other {
		t.Fatal("pending request not coalesced")
	}
	done := make(chan error, 1)
	go func() { done <- svc.Run(ctx) }()
	defer func() { cancel(); check(t, <-done) }()
	state, err := svc.Wait(ctx, ticket.RunID)
	check(t, err)
	if state != "done" {
		t.Fatal(state)
	}
	check(t, svc.Process(ctx, ticket.RunID))
	_, err = svc.fetch(ctx, ticket.RunID)
	check(t, err)
	if calls.Load() != 1 {
		t.Fatal("replay called Apple again")
	}
	var attempt int64
	check(t, pool.QueryRow(ctx, "SELECT attempt_id FROM search_runs WHERE id=$1", ticket.RunID).Scan(&attempt))
	r, err := archive.Load(ctx, pool, attempt)
	check(t, err)
	if string(r.Body) != page {
		t.Fatal("raw bytes changed")
	}
	if _, err := pool.Exec(ctx, "UPDATE http_responses SET status=201 WHERE false"); err == nil {
		t.Fatal("runtime role can edit raw history")
	}
	var b bytes.Buffer
	check(t, Results(ctx, pool, &b, ticket.RunID))
	var report struct {
		Results []struct {
			Position int
			ID       int64 `json:"track_id"`
		}
	}
	check(t, json.Unmarshal(b.Bytes(), &report))
	if len(report.Results) != 2 || report.Results[0].ID != 91 || report.Results[1].ID != 72 || report.Results[1].Position != 2 {
		t.Fatal(b.String())
	}
	for _, fn := range []func() error{
		func() error { return List(ctx, pool, &b) },
		func() error { return History(ctx, pool, &b, ticket.WatchID, 20) },
		func() error { return Ranks(ctx, pool, &b, 91, 20) },
		func() error { return Status(ctx, pool, &b) },
	} {
		b.Reset()
		check(t, fn())
		if !json.Valid(b.Bytes()) || b.Len() < 5 {
			t.Fatal(b.String())
		}
	}
	check(t, svc.SetActive(ctx, ticket.WatchID, false))
	check(t, svc.Schedule(ctx))
	check(t, svc.SetActive(ctx, ticket.WatchID, true))
	check(t, svc.Schedule(ctx))
	check(t, svc.Schedule(ctx))
	var num int
	check(t, pool.QueryRow(ctx, "SELECT count(*) FROM search_runs").Scan(&num))
	if num != 1 {
		t.Fatal(num)
	}
}

func TestArchivedBeforeProcessing(t *testing.T) {
	p := database(t)
	ctx := t.Context()
	for idx, tc := range []struct {
		body  string
		state string
	}{
		{"{bad", "invalid"}, {`{"resultCount":0,"results":[]}`, "done"}, {page, "done"},
	} {
		_, err := p.Exec(ctx, "UPDATE apple_budget SET next_at=now()")
		check(t, err)
		s, err := New(p, fetchFunc(func(context.Context, apple.Query) (apple.Response, error) {
			return apple.Response{Body: []byte(tc.body), Status: 200}, nil
		}))
		check(t, err)
		q := query
		q.Term += fmt.Sprint(idx)
		ticket, err := s.Start(ctx, q, Options{})
		check(t, err)
		_, err = s.fetch(ctx, ticket.RunID)
		check(t, err)
		var state, kind string
		var id int64
		check(t, p.QueryRow(ctx, "SELECT r.state,r.attempt_id,j.kind FROM search_runs r JOIN river_job j ON j.id=r.job_id WHERE r.id=$1", ticket.RunID).Scan(&state, &id, &kind))
		if state != "processing" || kind != "search_parse" {
			t.Fatal(state, kind)
		}
		r, err := archive.Load(ctx, p, id)
		check(t, err)
		if string(r.Body) != tc.body {
			t.Fatal("lost response")
		}
		// Simulate a worker restart after the raw data was committed.
		restarted, err := New(p, nil)
		check(t, err)
		_, err = restarted.fetch(ctx, ticket.RunID)
		check(t, err)
		var wg sync.WaitGroup
		for range 2 {
			wg.Go(func() {
				if err := restarted.Process(ctx, ticket.RunID); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		check(t, p.QueryRow(ctx, "SELECT state FROM search_runs WHERE id=$1", ticket.RunID).Scan(&state))
		if state != tc.state {
			t.Fatal(state)
		}
	}
}

func TestErrorsAndSharedBackoff(t *testing.T) {
	p := database(t)
	ctx := t.Context()
	count := 0
	s, err := New(p, fetchFunc(func(context.Context, apple.Query) (apple.Response, error) {
		count++
		if count == 1 {
			return apple.Response{Status: 429, RetryAfter: 2 * time.Minute, Body: []byte("slow down")}, nil
		}
		return apple.Response{Status: 200, Body: []byte("partial")}, context.DeadlineExceeded
	}))
	check(t, err)
	ticket, err := s.Start(ctx, query, Options{})
	check(t, err)
	delay, err := s.fetch(ctx, ticket.RunID)
	check(t, err)
	if delay < 2*time.Minute {
		t.Fatal(delay)
	}
	var attempt int64
	check(t, p.QueryRow(ctx, "SELECT id FROM http_attempts WHERE run_id=$1", ticket.RunID).Scan(&attempt))
	// Retry of the same save after a lost COMMIT acknowledgement.
	delay, err = s.save(ctx, ticket.RunID, request{id: attempt, number: 1}, archive.Response{Status: 429}, true, 0)
	check(t, err)
	if delay < time.Minute {
		t.Fatal("lost retry after repeated save", delay)
	}
	q := query
	q.Country = "US"
	another, err := s.Start(ctx, q, Options{})
	check(t, err)
	delay, err = s.fetch(ctx, another.RunID)
	check(t, err)
	if delay < time.Minute || count != 1 {
		t.Fatal("429 did not block the second watch")
	}
	for i := 2; i <= maxAttempts; i++ {
		_, err = p.Exec(ctx, "UPDATE apple_budget SET next_at=now(); UPDATE search_runs SET retry_at=NULL")
		check(t, err)
		_, err = s.fetch(ctx, ticket.RunID)
		check(t, err)
	}
	var state string
	var n int
	check(t, p.QueryRow(ctx, `SELECT r.state,count(*) FROM search_runs r JOIN http_attempts a ON a.run_id=r.id
    JOIN http_responses h ON h.attempt_id=a.id WHERE r.id=$1 GROUP BY r.id`, ticket.RunID).Scan(&state, &n))
	if state != "failed" || n != maxAttempts || count != maxAttempts {
		t.Fatal(state, n, count)
	}
	if _, err := s.fetch(ctx, ticket.RunID); err != nil || count != maxAttempts {
		t.Fatal(err, count)
	}
	if err = s.Process(ctx, ticket.RunID); err == nil {
		t.Fatal("processed a partial response")
	}
}

func TestRollbackAndCoalescing(t *testing.T) {
	p := database(t)
	ctx := t.Context()
	s, err := New(p, nil)
	check(t, err)
	var wg sync.WaitGroup
	ids := make(chan int64, 8)
	for range 8 {
		wg.Go(func() {
			ticket, err := s.Start(ctx, query, Options{Every: MinInterval})
			if err != nil {
				t.Error(err)
				return
			}
			ids <- ticket.RunID
		})
	}
	wg.Wait()
	close(ids)
	var first int64
	for id := range ids {
		if first != 0 && first != id {
			t.Fatal("concurrent duplicate")
		}
		first = id
	}
	req, _, err := s.begin(ctx, first)
	check(t, err)
	interrupted := errors.New("interrupted transaction")
	err = pgx.BeginFunc(ctx, p, func(tx pgx.Tx) error {
		if err := archive.Save(ctx, tx, req.id, archive.Response{Status: 200, Body: []byte(page)}); err != nil {
			return err
		}
		if err := s.linkJob(ctx, tx, first, parseArgs{RunID: first}, "parse"); err != nil {
			return err
		}
		return interrupted
	})
	if !errors.Is(err, interrupted) {
		t.Fatal(err)
	}
	var responses, jobs int
	check(t, p.QueryRow(ctx, "SELECT (SELECT count(*) FROM http_responses),(SELECT count(*) FROM river_job WHERE kind='search_parse')").Scan(&responses, &jobs))
	if responses != 0 || jobs != 0 {
		t.Fatal("partial commit")
	}
}
