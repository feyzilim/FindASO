package search

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"findaso/internal/apple"
	"findaso/internal/archive"
)

type adsFetcher func() (apple.AdsResponse, error)

func (f adsFetcher) AdsPopularity(context.Context, int64, string, []byte) (apple.AdsResponse, error) {
	return f()
}

var adsQuery = apple.PopularityQuery{Country: "US", Month: "2025-01", Limit: 5}

const adsPage = ` {"result":{"rows":[
	{"countryOrRegion":"US","month":"2025-01","genre":"BUSINESS","searchTerm":"PDF Scanner","rankInGenre":12,"searchPopularity1to100":74,"searchPopularityInGenre":82,"searchPopularity1to5":4,"newField":true},
	{"countryOrRegion":"US","month":"2025-01","genre":"EDUCATION","searchTerm":"PDF Scanner"}
]},"pagination":{"totalCount":7}} `
const testAdsToken = "synthetic-never-store-this"

func TestAdsArchiveResumeAndReuse(t *testing.T) {
	p, ctx := database(t), t.Context()
	s, err := New(p, nil)
	check(t, err)
	var calls atomic.Int32
	client := adsFetcher(func() (apple.AdsResponse, error) {
		calls.Add(1)
		limit, remaining, reset := int64(41), int64(39), int64(30)
		return apple.AdsResponse{Response: apple.Response{Status: 200, Body: []byte(adsPage)}, Limit: &limit, Remaining: &remaining, Reset: &reset}, nil
	})
	ticket, err := s.Ads.Fetch(ctx, client, 1, testAdsToken, adsQuery)
	check(t, err)
	assertDB(t, p, `SELECT r.state='processing' AND (SELECT count(*) FROM river_job WHERE kind='ads_parse')=1
		AND NOT EXISTS (SELECT FROM ads_popularity)
		AND NOT EXISTS (SELECT FROM river_job WHERE args::text LIKE '%' || $1::text || '%')
		AND position($1 IN row_to_json(r)::text)=0 AND r.request_body->'pagination'->>'pageSize'='5'
		FROM ads_runs r`, testAdsToken)
	reused, err := s.Ads.Fetch(ctx, client, 1, testAdsToken, adsQuery)
	check(t, err)
	if ticket.Reused || !reused.Reused || ticket.RunID != reused.RunID {
		t.Fatal(ticket, reused)
	}
	// Simulate exit of the command after the archive transaction and start
	// the normal worker on the same database, without external credentials.
	s, err = New(p, nil)
	check(t, err)
	workerCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	stopped := make(chan error, 1)
	go func() { stopped <- s.Run(workerCtx) }()
	defer func() { cancel(); check(t, <-stopped) }()
	for {
		var complete bool
		check(t, p.QueryRow(ctx, `SELECT state='done' FROM ads_runs WHERE id=$1`, ticket.RunID).Scan(&complete))
		if complete {
			break
		}
		select {
		case <-workerCtx.Done():
			t.Fatal("worker failed to process report")
		case <-time.After(40 * time.Millisecond):
		}
	}
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			if err := s.Ads.Process(ctx, ticket.RunID); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	data, state, err := s.Ads.Report(ctx, ticket)
	check(t, err)
	var report struct {
		Attempt   int64 `json:"attempt_id"`
		Total     int   `json:"total_count"`
		Remaining int
		Rows      []struct {
			Term       string
			Score      *int
			GenreScore *int `json:"genre_score"`
		}
	}
	check(t, json.Unmarshal(data, &report))
	if state != "done" || report.Total != 7 || report.Remaining != 39 || len(report.Rows) != 2 || report.Rows[0].Score == nil ||
		report.Rows[0].Term != "pdf scanner" || report.Rows[1].Term != "pdf scanner" ||
		*report.Rows[0].Score != 74 || report.Rows[0].GenreScore == nil || *report.Rows[0].GenreScore != 82 || report.Rows[1].Score != nil {
		t.Fatal(string(data))
	}
	r, err := archive.Load(ctx, p, report.Attempt)
	check(t, err)
	if string(r.Body) != adsPage {
		t.Fatal("original bytes changed")
	}
	assertDB(t, p, `SELECT count(*)=2 AND bool_and(term='pdf scanner' AND keyword_key='pdf scanner') FROM ads_popularity`)
	for _, query := range []string{"DELETE FROM ads_popularity WHERE false", "UPDATE ads_runs SET request_body='{}' WHERE false"} {
		if _, err = p.Exec(ctx, query); err == nil {
			t.Fatal("excess permissions", query)
		}
	}
	if t2, err := s.Ads.Fetch(ctx, client, 1, testAdsToken, adsQuery); err != nil || !t2.Reused || calls.Load() != 1 {
		t.Fatal(err, t2)
	}
	if t2, err := s.Ads.Fetch(ctx, client, 2, testAdsToken, adsQuery); err != nil || t2.Reused || calls.Load() != 2 {
		t.Fatal("account isolation", err, t2)
	}
	assertDB(t, p, `SELECT NOT EXISTS(SELECT FROM search_runs) AND NOT EXISTS(SELECT FROM lookup_runs)`)
}

func TestAdsLowercaseMigrationAndAccountCache(t *testing.T) {
	ctx := t.Context()
	q := adsQuery
	q.Term = "PDF Scanner"
	body, err := q.Body()
	check(t, err)
	legacy := bytes.ReplaceAll(body, []byte("pdf scanner"), []byte(q.Term))
	key := sha256.Sum256(fmt.Appendf(nil, "%d\n%s", 1, legacy))
	var calls int
	client := adsFetcher(func() (apple.AdsResponse, error) {
		calls++
		return apple.AdsResponse{Response: apple.Response{Status: 200, Body: []byte(adsPage)}}, nil
	})
	p := databaseSeeded(t, func(db *pgxpool.Pool) {
		seedDiscoverySchema(t, db, "014_discovery_batches.sql")
		s, err := New(db, nil)
		check(t, err)
		ticket, err := s.Ads.Fetch(ctx, client, 1, testAdsToken, q)
		check(t, err)
		check(t, s.Ads.Process(ctx, ticket.RunID))
		// Restore the case-sensitive filter, body, key and rows written by 014.
		_, err = db.Exec(ctx, "UPDATE ads_runs SET query=$1, request_body=$2, request_key=$3", q, legacy, key[:])
		check(t, err)
		_, err = db.Exec(ctx, "UPDATE ads_popularity SET term=$1", q.Term)
		check(t, err)
	})
	s, err := New(p, nil)
	check(t, err)
	assertDB(t, p, `SELECT query->>'term'='pdf scanner' AND request_body::text=$1 AND request_key=$2
		AND (SELECT count(*)=2 AND bool_and(term='pdf scanner' AND keyword_key=term) FROM ads_popularity)
		FROM ads_runs`, string(legacy), key[:])
	q.Term = "PDF SCANNER"
	ticket, err := s.Ads.Fetch(ctx, client, 1, testAdsToken, q)
	check(t, err)
	if !ticket.Reused || calls != 1 {
		t.Fatal("missed the migrated account's report", ticket, calls)
	}
	check(t, s.Ads.Process(ctx, ticket.RunID))
	other, err := s.Ads.Fetch(ctx, client, 2, testAdsToken, q)
	check(t, err)
	if other.Reused || calls != 2 {
		t.Fatal("legacy case migration mixed accounts", other, calls)
	}
	assertDB(t, p, `SELECT query->>'term'='pdf scanner' AND request_body::text=$1 FROM ads_runs WHERE id=$2`, string(body), other.RunID)
	q.Term = "pdf scanner"
	same, err := s.Ads.Fetch(ctx, client, 2, testAdsToken, q)
	check(t, err)
	if !same.Reused || same.RunID != other.RunID || calls != 2 {
		t.Fatal("case variants did not share an Ads request", same, calls)
	}
}

func TestAdsCooldownIsolated(t *testing.T) {
	for _, status := range []int{429, 200} {
		p, ctx := database(t), t.Context()
		s, err := New(p, nil)
		check(t, err)
		calls := 0
		client := adsFetcher(func() (apple.AdsResponse, error) {
			calls++
			zero, reset := int64(0), int64(120)
			resp := apple.Response{Status: status, Body: []byte(adsPage)}
			if status == 429 {
				resp.Body = []byte("slow down")
				resp.RetryAfterHeader = "32"
				resp.RetryAfter = 32 * time.Second
			}
			return apple.AdsResponse{Response: resp, Remaining: &zero, Reset: &reset}, nil
		})
		id, err := s.Ads.Fetch(ctx, client, 1, testAdsToken, adsQuery)
		check(t, err)
		check(t, s.Ads.Finish(ctx, id.RunID))
		q := adsQuery
		q.Offset = 5
		if _, err = s.Ads.Fetch(ctx, client, 1, testAdsToken, q); err == nil || calls != 1 {
			t.Fatal("missed quota guard", err)
		}
		assertDB(t, p, `SELECT a.ads_run_id=1 AND h.status=$1 AND r.remaining=0 AND r.reset_seconds=120
			AND r.resume_at-h.received_at=interval '120 seconds'
			AND (SELECT next_at<=now() FROM apple_budget) FROM http_responses h JOIN http_attempts a ON a.id=h.attempt_id
			JOIN ads_runs r ON r.id=a.ads_run_id`, status)
		var out bytes.Buffer
		check(t, Status(ctx, p, &out))
		var counters struct {
			Hits int        `json:"http_429_24h"`
			Last *time.Time `json:"apple_last_429_at"`
		}
		check(t, json.Unmarshal(out.Bytes(), &counters))
		if counters.Hits != 0 || counters.Last != nil {
			t.Fatal(out.String())
		}
		if status == 429 {
			if err = s.Ads.Process(ctx, id.RunID); err == nil {
				t.Fatal("replayed failed response")
			}
			assertDB(t, p, `SELECT NOT EXISTS(SELECT FROM river_job) AND NOT EXISTS(SELECT FROM ads_popularity)`)
		}
	}
}

func TestAdsErrorsAndConcurrentAdmission(t *testing.T) {
	p, ctx := database(t), t.Context()
	s, err := New(p, nil)
	check(t, err)
	for i, tc := range []struct {
		status      int
		body, state string
		err         error
	}{
		{403, "denied", "failed", nil}, {200, "broken", "invalid", nil}, {0, "prefix", "failed", context.DeadlineExceeded},
		{200, `{"result":{"rows":[]}}`, "done", nil},
	} {
		q := adsQuery
		q.Offset = i
		client := adsFetcher(func() (apple.AdsResponse, error) {
			_, e := s.Ads.Fetch(ctx, adsFetcher(func() (apple.AdsResponse, error) { t.Fatal("second concurrent call"); return apple.AdsResponse{}, nil }), 1, testAdsToken, q)
			if e == nil || !strings.Contains(e.Error(), "busy") {
				t.Fatal(e)
			}
			return apple.AdsResponse{Response: apple.Response{Status: tc.status, Body: []byte(tc.body)}}, tc.err
		})
		ticket, err := s.Ads.Fetch(ctx, client, 1, testAdsToken, q)
		check(t, err)
		check(t, s.Ads.Finish(ctx, ticket.RunID))
		_, state, err := s.Ads.Report(ctx, ticket)
		check(t, err)
		if state != tc.state {
			t.Fatal(i, state)
		}
		rec, err := archive.Load(ctx, p, int64(i+1))
		check(t, err)
		if string(rec.Body) != tc.body {
			t.Fatal("lost error payload")
		}
	}
	list, err := s.Ads.List(ctx)
	check(t, err)
	if !json.Valid(list) || bytes.Contains(list, []byte(testAdsToken)) {
		t.Fatal("unsafe history")
	}
	if _, err = s.Ads.Fetch(ctx, nil, 1, "", adsQuery); err == nil {
		t.Fatal("accepted empty token")
	}
	assertDB(t, p, `SELECT (SELECT count(*) FROM http_attempts)=4 AND NOT EXISTS(SELECT FROM ads_popularity)`)
	check(t, s.Ads.Process(ctx, 4))
	_, err = p.Exec(ctx, `INSERT INTO ads_popularity(run_id,row_number,country,month,genre,term,keyword_key)
		VALUES(4,1,'US','2025-01','GAMES','Unexpected','unexpected')`)
	check(t, err)
	if err = s.Ads.Process(ctx, 4); err == nil {
		t.Fatal("accepted mismatched stored rows")
	}
}
