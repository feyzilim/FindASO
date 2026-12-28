package search

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"findaso/internal/apple"
	"findaso/internal/archive"
)

var (
	ErrFinderName     = errors.New("expected an app name and valid market")
	ErrFinderBusy     = errors.New("App Store rate limit")
	ErrFinderResponse = errors.New("App Store search unavailable")
	notAppName        = regexp.MustCompile(`(?i)^([0-9 ]+$|www\.|apps\.apple\.com\b)|://|[/\\?#@]|[[:cntrl:]]`)
)

// FindApps keeps incomplete names out of keyword history and Ads. Only the
// caller waiting for the current input may spend a new quota slot.
func (s *Service) FindApps(ctx context.Context, q apple.Query) (json.RawMessage, error) {
	if len(q.Term) > 200 || notAppName.MatchString(strings.TrimSpace(q.Term)) {
		return nil, ErrFinderName
	}
	q.Term = strings.Join(strings.Fields(q.Term), " ")
	q, err := q.Resolve()
	if err != nil {
		return nil, ErrFinderName
	}
	// One quota interval plus time for a competing request to finish.
	// Do not hold an interactive caller behind a stalled background job.
	admission, stop := context.WithTimeout(ctx, apple.RequestInterval+2*time.Second)
	defer stop()
	for {
		var id, attempt, cached int64
		var wait time.Duration
		err = pgx.BeginFunc(admission, s.pool, func(tx pgx.Tx) error {
			ctx := admission
			// Serialize only admission. Never keep this lock while waiting or fetching.
			if _, e := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,45))", q.URL()); e != nil {
				return e
			}
			var state string
			e := tx.QueryRow(ctx, `SELECT id,state FROM app_finder_requests
    WHERE country=$1 AND locale=$2 AND term=$3 AND
      ((state IN ('done','processing') AND reuse_until>now()) OR
       (state='fetching' AND created_at>now()-interval '45 seconds'))
    ORDER BY id DESC LIMIT 1`, q.Country, q.Locale, q.Term).Scan(&id, &state)
			if e == nil {
				if state == "fetching" {
					wait = 200 * time.Millisecond
				}
				return nil
			}
			if !errors.Is(e, pgx.ErrNoRows) {
				return e
			}
			// Prefer the original response of a current keyword search, even if
			// the listing is hidden. Do not create or change its schedule.
			e = tx.QueryRow(ctx, `SELECT r.attempt_id FROM search_watches w JOIN search_runs r ON r.watch_id=w.id
    JOIN http_responses h ON h.attempt_id=r.attempt_id
    WHERE w.country=$1 AND w.locale=$2 AND w.keyword_key=$3 AND r.state='done' AND r.reuse_until>now()
    ORDER BY h.received_at DESC,h.attempt_id DESC LIMIT 1`, q.Country, q.Locale, apple.KeywordKey(q.Term)).Scan(&cached)
			if !errors.Is(e, pgx.ErrNoRows) {
				return e
			}
			// Let a matching keyword fetch finish rather than duplicate its request.
			var pending bool
			if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM search_watches w JOIN search_runs r ON r.watch_id=w.id
                WHERE w.country=$1 AND w.locale=$2 AND w.keyword_key=$3 AND r.state IN ('queued','processing'))`,
				q.Country, q.Locale, apple.KeywordKey(q.Term)).Scan(&pending); e != nil {
				return e
			}
			if pending {
				wait = 500 * time.Millisecond
				return nil
			}
			if path := os.Getenv("FINDASO_DISK_REPORT"); path != "" {
				if _, e := archive.FreeMiB(path); e != nil {
					return e
				}
			}
			wait, e = apple.Reserve(ctx, tx)
			if e != nil || wait > 0 {
				return e
			}
			if e = tx.QueryRow(ctx, `INSERT INTO app_finder_requests(term,country,locale) VALUES($1,$2,$3) RETURNING id`, q.Term, q.Country, q.Locale).Scan(&id); e != nil {
				return e
			}
			attempt, e = archive.BeginFinder(ctx, tx, id, q.URL())
			return e
		})
		if err != nil {
			return nil, err
		}
		if wait > apple.RequestInterval+time.Millisecond {
			return nil, ErrFinderBusy
		}
		if wait > 0 {
			select {
			case <-admission.Done():
				return nil, admission.Err()
			case <-time.After(wait):
				continue
			}
		}
		if cached != 0 {
			return finderCards(ctx, s.pool, cached)
		}
		if attempt != 0 {
			if err := s.fetchFinder(ctx, q, id, attempt); err != nil {
				return nil, err
			}
		}
		return s.finderResults(ctx, id)
	}
}

func (s *Service) fetchFinder(ctx context.Context, q apple.Query, id, attempt int64) error {
	resp, fetchErr := s.apple.Fetch(ctx, q)
	_, err := archive.PersistApple(ctx, "app finder", id, attempt, resp, fetchErr,
		func(c context.Context, rec archive.Response, _ bool, delay time.Duration) (time.Duration, error) {
			return 0, pgx.BeginFunc(c, s.pool, func(tx pgx.Tx) error {
				if _, e := tx.Exec(c, "SELECT id FROM app_finder_requests WHERE id=$1 FOR UPDATE", id); e != nil {
					return e
				}
				inserted, _, e := archive.SaveApple(c, tx, attempt, 1, rec, false, delay)
				if e != nil || !inserted {
					return e
				}
				if rec.ErrorMessage != "" {
					_, e = tx.Exec(c, "UPDATE app_finder_requests SET state='failed' WHERE id=$1", id)
					return e
				}
				_, e = tx.Exec(c, `UPDATE app_finder_requests SET state='processing',reuse_until=greatest($2::timestamptz,$3::timestamptz) WHERE id=$1`, id, rec.ReceivedAt.Add(MinInterval), rec.FreshUntil)
				if e != nil {
					return e
				}
				_, e = s.jobs.InsertTx(c, tx, finderArgs{ID: id}, &river.InsertOpts{Queue: finderQueue})
				return e
			})
		})
	if err != nil {
		return err
	}
	if resp.Status == 429 {
		return ErrFinderBusy
	}
	return nil
}

// A separate queue keeps pre-045 workers from claiming this new job on rollback.
const finderQueue = "app_finder"

type finderArgs struct {
	ID int64 `json:"request_id"`
}

func (finderArgs) Kind() string { return "app_finder_parse" }

type finderWorker struct {
	river.WorkerDefaults[finderArgs]
	s *Service
}

func (w *finderWorker) Work(ctx context.Context, j *river.Job[finderArgs]) error {
	_, err := w.s.finderResults(ctx, j.Args.ID)
	if errors.Is(err, ErrFinderResponse) {
		return nil
	}
	return err
}

// The waiting HTTP client can claim parsing immediately. River finishes
// the same transaction after a disconnect or restart without another fetch.
func (s *Service) finderResults(ctx context.Context, id int64) (json.RawMessage, error) {
	var data json.RawMessage
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var state string
		var attempt int64
		err := tx.QueryRow(ctx, `SELECT f.state,f.results,a.id FROM app_finder_requests f JOIN http_attempts a ON a.finder_id=f.id WHERE f.id=$1 FOR UPDATE OF f`, id).Scan(&state, &data, &attempt)
		if err != nil || state != "processing" {
			return err
		}
		data, err = finderCards(ctx, tx, attempt)
		if errors.Is(err, ErrFinderResponse) {
			_, err = tx.Exec(ctx, "UPDATE app_finder_requests SET state='failed' WHERE id=$1", id)
			return err
		}
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, "UPDATE app_finder_requests SET state='done',results=$2 WHERE id=$1", id, data)
		return err
	})
	if err == nil && len(data) == 0 {
		return nil, ErrFinderResponse
	}
	return data, err
}

type finderCard struct {
	ID     int64  `json:"track_id,string"`
	Name   string `json:"name"`
	Artist string `json:"artist"`
	Icon   string `json:"icon,omitempty"`
}

func finderCards(ctx context.Context, db archive.Querier, attempt int64) (json.RawMessage, error) {
	rec, err := archive.Load(ctx, db, attempt)
	if err != nil {
		return nil, err
	}
	rows, err := apple.Parse(rec.Body)
	if err != nil {
		return nil, ErrFinderResponse
	}
	cards := make([]finderCard, 0, len(rows))
	seen := make(map[int64]bool)
	for _, row := range rows {
		if seen[row.TrackID] {
			continue
		}
		seen[row.TrackID] = true
		var art struct{ ArtworkURL100, ArtworkURL60, ArtworkURL512 string }
		_ = json.Unmarshal(row.Raw, &art)
		card := finderCard{ID: row.TrackID, Name: row.Name, Artist: row.Artist}
		for _, url := range []string{art.ArtworkURL100, art.ArtworkURL60, art.ArtworkURL512} {
			if strings.HasPrefix(url, "https://") {
				card.Icon = url
				break
			}
		}
		cards = append(cards, card)
	}
	return json.Marshal(cards)
}
