package search

import (
	"context"
	"crypto/cipher"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"findaso/internal/ads"
	"findaso/internal/apple"
	"findaso/internal/archive"
	"findaso/internal/catalog"
	"findaso/internal/openrouter"
)

type Fetcher interface {
	Fetch(context.Context, apple.Query) (apple.Response, error)
}

type Service struct {
	discoveryWake chan struct{}
	aiCipher      cipher.AEAD
	aiClient      openrouter.Client
	pool          *pgxpool.Pool
	apple         Fetcher
	Catalog       *catalog.Service
	Ads           *ads.Service
	jobs          *river.Client[pgx.Tx]
	riverStarted  atomic.Pointer[time.Time]
	lastSchedule  atomic.Pointer[time.Time]
	// AdsClient, when set, lets Run use the Apple Ads session saved in the
	// panel. Commands leave it nil and make no background Ads request.
	AdsClient ads.KeywordFetcher
}

type fetchArgs struct {
	RunID int64 `json:"run_id"`
}

func (fetchArgs) Kind() string { return "search_fetch" }

type parseArgs struct {
	RunID int64 `json:"run_id"`
}

func (parseArgs) Kind() string { return "search_parse" }

type fetchWorker struct {
	river.WorkerDefaults[fetchArgs]
	s *Service
}
type parseWorker struct {
	river.WorkerDefaults[parseArgs]
	s *Service
}

func (w *fetchWorker) Work(ctx context.Context, j *river.Job[fetchArgs]) error {
	return archive.WorkFetch(ctx, j.Args.RunID, w.s.fetch)
}
func (w *parseWorker) Work(ctx context.Context, j *river.Job[parseArgs]) error {
	_, err := w.s.process(ctx, j.Args.RunID, liveSearch)
	return err
}

func New(pool *pgxpool.Pool, appleClient Fetcher) (*Service, error) {
	s := &Service{pool: pool, apple: appleClient, discoveryWake: make(chan struct{}, 1)}
	workers := river.NewWorkers()
	river.AddWorker(workers, &fetchWorker{s: s})
	river.AddWorker(workers, &parseWorker{s: s})
	river.AddWorker(workers, &aiWorker{s: s})
	river.AddWorker(workers, &subtitleWorker{s: s})
	river.AddWorker(workers, &finderWorker{s: s})
	s.Ads = ads.Register(workers, pool)
	if c, ok := appleClient.(catalog.Fetcher); ok {
		s.Catalog = catalog.Register(workers, pool, c)
	}
	client, err := river.NewClient(riverpgxv5.New(pool), &river.Config{
		Workers:         workers,
		Queues:          map[string]river.QueueConfig{finderQueue: {MaxWorkers: 1}, "fetch": {MaxWorkers: 1}, "parse": {MaxWorkers: 2}, ads.Queue: {MaxWorkers: 1}, ads.KeywordQueue: {MaxWorkers: 1}, aiQueue: {MaxWorkers: 1}},
		JobTimeout:      time.Minute,
		SoftStopTimeout: 65 * time.Second,
		Logger:          slog.Default(),
	})
	if err != nil {
		return nil, err
	}
	s.jobs = client
	s.Ads.Bind(client)
	if s.Catalog != nil {
		s.Catalog.Bind(client)
	}
	return s, nil
}

// WorkerStatus belongs to this running process. A separate CLI invocation
// must never infer worker readiness from a successful database query.
type WorkerStatus struct {
	Ready        bool       `json:"ready"`
	RiverStarted *time.Time `json:"river_started_at"`
	LastSchedule *time.Time `json:"last_schedule_at"`
}

func (s *Service) WorkerStatus() WorkerStatus {
	started, last := s.riverStarted.Load(), s.lastSchedule.Load()
	ready := started != nil && last != nil && time.Since(*last) <= time.Minute
	return WorkerStatus{Ready: ready, RiverStarted: started, LastSchedule: last}
}

func (s *Service) runSchedule(ctx context.Context) error {
	if err := s.Schedule(ctx); err != nil {
		return err
	}
	now := time.Now().UTC()
	s.lastSchedule.Store(&now)
	return nil
}

func (s *Service) Run(ctx context.Context) error {
	pace := time.NewTicker(20 * time.Second)
	defer pace.Stop()
	return s.run(ctx, pace.C)
}

func (s *Service) run(ctx context.Context, adsTick <-chan time.Time) error {
	if err := s.runSchedule(ctx); err != nil {
		return err
	}
	// With SoftStopTimeout the signal stops River intake immediately, even
	// while a scheduler is busy. Admitted jobs keep their own deadlines.
	ctx = archive.WithDrainSignal(ctx)
	if err := s.jobs.Start(ctx); err != nil {
		return err
	}
	started := time.Now().UTC()
	s.riverStarted.Store(&started)
	defer s.riverStarted.Store(nil)
	scored := make(chan struct{})
	go s.scoreLoop(ctx, scored)
	loop := make(chan struct{})
	go s.runLoop(ctx, loop)
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	// Network waits of the Ads session stay out of the schedule tick.
	session := make(chan struct{})
	go func() {
		defer close(session)
		if s.AdsClient == nil {
			return
		}
		for {
			select {
			case <-ctx.Done():
				return
			case <-adsTick:
				if ctx.Err() != nil {
					return
				}
				step, cancel := context.WithTimeout(context.WithoutCancel(ctx), 50*time.Second)
				if err := s.SyncAdsSession(step); err != nil && ctx.Err() == nil {
					slog.Error("ads session", "error", err)
				}
				cancel()
			}
		}
	}()
	for {
		select {
		case <-ctx.Done():
			s.riverStarted.Store(nil)
			// All four drains are already in progress. Leave the pool open
			// for the final archive transactions and River acknowledgements.
			<-s.jobs.Stopped()
			<-session
			<-scored
			<-loop
			return nil
		case <-ticker.C:
			tick, cancel := context.WithTimeout(ctx, 10*time.Second)
			if err := s.runSchedule(tick); err != nil {
				slog.Error("schedule", "error", err)
			}
			cancel()
		}
	}
}
