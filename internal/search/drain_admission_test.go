package search

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"findaso/internal/ads"
	"findaso/internal/apple"
	"findaso/internal/archive"
	"findaso/internal/catalog"
)

// Fire the shutdown signal only once PostgreSQL confirms that the worker is
// blocked. Leave its own context alive, as River does during a soft stop.
func drainAtLock(t *testing.T, p *pgxpool.Pool, lock string, run func(context.Context) error) error {
	t.Helper()
	signal, stop := context.WithCancel(t.Context())
	defer stop()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(archive.WithDrainSignal(signal)), 12*time.Second)
	defer cancel()
	tx, err := p.Begin(ctx)
	check(t, err)
	defer tx.Rollback(context.Background())
	_, err = tx.Exec(ctx, lock)
	check(t, err)
	done := make(chan error, 1)
	go func() { done <- run(ctx) }()
	for {
		var blocked bool
		check(t, p.QueryRow(ctx, `SELECT EXISTS(SELECT FROM pg_stat_activity
			WHERE datname=current_database() AND $1=ANY(pg_blocking_pids(pid)))`,
			int32(tx.Conn().PgConn().PID())).Scan(&blocked))
		if blocked {
			break
		}
		select {
		case err := <-done:
			t.Fatalf("worker exited before waiting on the lock: %v", err)
		case <-time.After(5 * time.Millisecond):
		}
	}
	stop()
	check(t, tx.Commit(ctx))
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		t.Fatal("worker did not drain")
		return ctx.Err()
	}
}

func TestDrainDuringAppleReservation(t *testing.T) {
	for _, kind := range []string{"search_fetch", "lookup_fetch", "product_subtitle"} {
		t.Run(kind, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				calls.Add(1)
				w.WriteHeader(http.StatusBadRequest)
			}))
			defer server.Close()
			p, ctx := database(t), t.Context()
			s, err := New(p, detailClient{server})
			check(t, err)
			switch kind {
			case "search_fetch":
				_, err = s.Start(ctx, query, Options{})
			case "lookup_fetch":
				_, err = s.Catalog.Start(ctx, apple.LookupQuery{IDs: []int64{91}, Country: "BR"}, false)
			case "product_subtitle":
				err = pgx.BeginFunc(ctx, p, func(tx pgx.Tx) error {
					id, _, err := catalog.RequestSubtitle(ctx, tx, apple.ProductPage{ID: 91, Country: "BR",
						Locale: "pt-BR", Title: "Example", Link: "https://apps.apple.com/br/app/example/id91"}, "1")
					if err != nil {
						return err
					}
					return s.subtitleJob(ctx, tx, id, false)
				})
			}
			check(t, err)
			_, err = p.Exec(ctx, "UPDATE apple_budget SET next_at='2000-01-01 00:00Z'")
			check(t, err)
			check(t, drainAtLock(t, p, "SELECT id FROM apple_budget WHERE id=1 FOR UPDATE", func(job context.Context) error {
				if err := s.jobs.Start(job); err != nil {
					return err
				}
				<-archive.Draining(job)
				return s.jobs.Stop(job)
			}))
			if calls.Load() != 0 {
				t.Fatal("Apple request started after shutdown")
			}
			assertDB(t, p, `SELECT next_at='2000-01-01 00:00Z' AND NOT EXISTS(SELECT FROM http_attempts)
				FROM apple_budget WHERE id=1`)
			assertDB(t, p, `SELECT state IN ('scheduled','available') AND coalesce(cardinality(errors),0)=0
				FROM river_job WHERE kind=$1`, kind)
		})
	}
}

func TestDrainDuringAIClaim(t *testing.T) {
	s, d := aiFixture(t)
	r, err := s.GenerateAI(t.Context(), d)
	check(t, err)
	var calls atomic.Int32
	s.aiClient.Transport = aiTransport(func(*http.Request) (*http.Response, error) {
		calls.Add(1)
		return nil, context.Canceled
	})
	err = drainAtLock(t, s.pool, "SELECT id FROM discovery_ai_runs FOR UPDATE", func(ctx context.Context) error {
		return s.fetchAI(ctx, r.RunID)
	})
	var snooze *river.JobSnoozeError
	if !errors.As(err, &snooze) || calls.Load() != 0 {
		t.Fatalf("expected deferred AI job without billing, got %v and %d requests", err, calls.Load())
	}
	assertDB(t, s.pool, "SELECT state='queued' AND started_at IS NULL FROM discovery_ai_runs WHERE id=$1", r.RunID)
}

func TestDrainDuringAdsAdmission(t *testing.T) {
	for _, name := range []string{"ready", "cooldown"} {
		t.Run(name, func(t *testing.T) {
			s, ctx := lookupSearchService(t), t.Context()
			s.Ads.SetSessionKey([]byte("fixture-key-0123456789abcdef0123456789"))
			check(t, s.Ads.SaveSession(ctx, 42, testAdsCookie))
			if name == "cooldown" {
				_, err := s.pool.Exec(ctx, `INSERT INTO ads_runs(request_key,query,request_body,resume_at)
					VALUES(decode(repeat('00',32),'hex'),'{"terms":["old"]}','{}',now()+interval '30 minutes')`)
				check(t, err)
			}
			client := &sessionClient{answer: keywordAnswer(33)}
			check(t, drainAtLock(t, s.pool, "SELECT pg_advisory_xact_lock(651239902)", func(job context.Context) error {
				return s.Ads.SyncSession(job, client, func(context.Context, bool) ([]ads.SessionBatch, error) {
					return []ads.SessionBatch{{Country: "BR", Terms: []string{"cores"}}}, nil
				})
			}))
			if client.calls() != 0 {
				t.Fatal("Ads request started after shutdown")
			}
			assertDB(t, s.pool, `SELECT state='active' AND checked_at IS NULL AND last_error='' AND last_run_id IS NULL
				AND NOT EXISTS(SELECT FROM http_attempts) FROM ads_session`)
			if name == "cooldown" {
				assertDB(t, s.pool, "SELECT next_at=(SELECT resume_at FROM ads_runs) FROM ads_session")
			} else {
				assertDB(t, s.pool, "SELECT next_at<=clock_timestamp() AND NOT EXISTS(SELECT FROM ads_runs) FROM ads_session")
			}
		})
	}
}
