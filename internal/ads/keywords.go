package ads

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"findaso/internal/apple"
	"findaso/internal/archive"
)

// KeywordQueue is separate from Queue so a previous version, which knows
// only reports, leaves these jobs waiting instead of misreading them.
const KeywordQueue = "ads_keywords_parse"

type KeywordFetcher interface {
	AdsKeywordPopularity(context.Context, string, apple.KeywordQuery) (apple.AdsResponse, error)
}

type keywordArgs struct {
	RunID int64 `json:"ads_run_id"`
}

func (keywordArgs) Kind() string { return KeywordQueue }

type keywordWorker struct {
	river.WorkerDefaults[keywordArgs]
	s *Service
}

func (w *keywordWorker) Work(ctx context.Context, j *river.Job[keywordArgs]) error {
	return w.s.process(ctx, j.Args.RunID, false)
}

// FetchKeywords makes at most one physical call for up to
// apple.MaxKeywordTerms terms. The cookie is used for that call only. This
// function writes it to no table, job or log. Only session.go stores one.
func (s *Service) FetchKeywords(ctx context.Context, client KeywordFetcher, cookie string, q apple.KeywordQuery) (Ticket, error) {
	return s.fetchKeywords(ctx, client, cookie, q, nil)
}

func (s *Service) fetchKeywords(ctx context.Context, client KeywordFetcher, cookie string, q apple.KeywordQuery, claim *sessionClaim) (Ticket, error) {
	if err := apple.ValidateAdsCookie(cookie); err != nil {
		return Ticket{}, err
	}
	q, err := q.Resolve()
	if err != nil {
		return Ticket{}, err
	}
	body, err := q.Body()
	if err != nil {
		return Ticket{}, err
	}
	key := sha256.Sum256(fmt.Appendf(nil, "keywords\n%d\n%s", q.App, body))
	t, attempt, err := s.admit(ctx, true, key, q, body, q.URL(), nil, claim)
	if err != nil || t.Reused {
		return t, err
	}
	response, fetchErr := client.AdsKeywordPopularity(ctx, cookie, q)
	return t, s.persist(ctx, t.RunID, attempt, response, fetchErr, keywordArgs{RunID: t.RunID})
}

// FetchKeywordBatches asks for any number of terms, apple.MaxKeywordTerms per
// request, and hands each stored run to emit. Every term is checked before
// the first request. It stops at the first run that does not finish, so a
// rejected session costs one call. Batches fetched in the last day are reused.
func (s *Service) FetchKeywordBatches(ctx context.Context, client KeywordFetcher, cookie string, q apple.KeywordQuery,
	pause time.Duration, emit func(json.RawMessage) error) error {
	if err := apple.ValidateAdsCookie(cookie); err != nil {
		return err
	}
	var batches []apple.KeywordQuery
	for start := 0; start < len(q.Terms); start += apple.MaxKeywordTerms {
		batch := q
		batch.Terms = q.Terms[start:min(start+apple.MaxKeywordTerms, len(q.Terms))]
		batch, err := batch.Resolve()
		if err != nil {
			return err
		}
		batches = append(batches, batch)
	}
	if len(batches) == 0 {
		return errors.New("expected at least one search term")
	}
	called := false
	answer := &capture{client: client}
	for _, batch := range batches {
		if called {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(pause):
			}
		}
		t, err := s.FetchKeywords(ctx, answer, cookie, batch)
		if err != nil {
			return err
		}
		called = called || !t.Reused
		if err = s.Finish(ctx, t.RunID); err != nil {
			return fmt.Errorf("ads run %d saved, check ads results %d: %w", t.RunID, t.RunID, err)
		}
		report, state, err := s.Report(ctx, t)
		if err != nil {
			return err
		}
		if err = emit(report); err != nil {
			return err
		}
		var seen struct {
			Status int `json:"http_status"`
			Rows   int `json:"row_count"`
		}
		_ = json.Unmarshal(report, &seen)
		if state == "done" {
			// Nothing answered usually means a wrong app or a stale session.
			if seen.Rows == 0 && !t.Reused {
				return fmt.Errorf("ads run %d: Apple Ads answered none of the %d requested terms, check --app and the session before asking again", t.RunID, len(batch.Terms))
			}
			continue
		}
		if seen.Status == 403 && answer.refusal == "no_owned_app" {
			return fmt.Errorf("ads run %d: Apple Ads accepted the session but its account does not own app %d, check --app and the account selected at app-ads.apple.com", t.RunID, batch.App)
		}
		if seen.Status == 401 || seen.Status == 403 || (seen.Status >= 300 && seen.Status < 400) {
			return fmt.Errorf("ads run %d: Apple Ads rejected the web session (HTTP %d), sign in at app-ads.apple.com and pipe a fresh Cookie header", t.RunID, seen.Status)
		}
		return fmt.Errorf("ads run %d is %s", t.RunID, state)
	}
	return nil
}

type keywordObservation struct {
	Term  string
	Score *int
}

// processKeywords runs under the run's row lock. A done run is only verified
// against its archive. Nothing is rewritten.
func processKeywords(ctx context.Context, tx pgx.Tx, id int64, state string, count *int, query []byte, r archive.Response) error {
	var q apple.KeywordQuery
	if err := json.Unmarshal(query, &q); err != nil {
		return err
	}
	rows, err := apple.ParseKeywordPopularity(r.Body, q)
	if state == "done" {
		if err != nil || count == nil || len(rows) != *count {
			return errors.New("archived Ads keyword answer no longer matches saved count")
		}
		stored, err := tx.Query(ctx, `SELECT term,score FROM ads_keyword_popularity
			WHERE run_id=$1 AND country=$2 AND observed_at=$3 ORDER BY row_number`, id, q.Country, r.ReceivedAt)
		if err != nil {
			return err
		}
		saved, err := pgx.CollectRows(stored, pgx.RowToStructByPos[keywordObservation])
		if err != nil {
			return err
		}
		if len(saved) != len(rows) {
			return errors.New("archived Ads keyword answer no longer matches saved rows")
		}
		for i, row := range rows {
			if saved[i].Term != row.Term || (saved[i].Score == nil) != (row.Score == nil) ||
				(row.Score != nil && *saved[i].Score != *row.Score) {
				return errors.New("archived Ads keyword answer no longer matches saved rows")
			}
		}
		return nil
	}
	if err != nil {
		_, err = tx.Exec(ctx, `UPDATE ads_runs SET state='invalid',error_message=$2 WHERE id=$1`, id, err.Error())
		return err
	}
	if len(rows) > 0 {
		_, err = tx.CopyFrom(ctx, pgx.Identifier{"ads_keyword_popularity"},
			[]string{"run_id", "row_number", "country", "observed_at", "term", "keyword_key", "score"},
			pgx.CopyFromSlice(len(rows), func(i int) ([]any, error) {
				v := rows[i]
				return []any{id, i + 1, q.Country, r.ReceivedAt, v.Term, apple.KeywordKey(v.Term), v.Score}, nil
			}))
		if err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `UPDATE ads_runs SET state='done',row_count=$2,error_message='' WHERE id=$1`, id, len(rows))
	return err
}
