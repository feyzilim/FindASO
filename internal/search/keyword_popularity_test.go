package search

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"findaso/internal/ads"
	"findaso/internal/apple"
	"findaso/internal/archive"
)

type keywordFetcher func(apple.KeywordQuery) (apple.AdsResponse, error)

func (f keywordFetcher) AdsKeywordPopularity(_ context.Context, _ string, q apple.KeywordQuery) (apple.AdsResponse, error) {
	return f(q)
}

const testAdsCookie = "geo=US; myacinfo=synthetic-never-store-this-session-0123456789"

// keywordAnswer answers every requested term with the given score.
func keywordAnswer(score int) keywordFetcher {
	return func(q apple.KeywordQuery) (apple.AdsResponse, error) {
		var items []string
		for i, term := range q.Terms {
			name, _ := json.Marshal(strings.ToUpper(term))
			items = append(items, fmt.Sprintf(`{"id":%d,"name":%s,"popularity":%d,"matchType":"EXACT"}`, i+1, name, score))
		}
		body := ` {"requestID":"fixture","status":"success","data":[` + strings.Join(items, ",") + `],"extra":true} `
		return apple.AdsResponse{Response: apple.Response{Status: 200, Body: []byte(body), ContentType: "application/json"}}, nil
	}
}

type popularityView struct {
	Term     string
	Country  string
	Score    *int       `json:"popularity_score"`
	Source   *string    `json:"popularity_source"`
	Month    *string    `json:"popularity_month"`
	RunID    *int64     `json:"popularity_run_id"`
	Observed *time.Time `json:"popularity_observed_at"`
	Status   string     `json:"popularity_status"`
	Coverage *string    `json:"popularity_coverage_month"`
}

func watchPopularity(t *testing.T, p *pgxpool.Pool, term, country string) popularityView {
	t.Helper()
	var out bytes.Buffer
	check(t, List(t.Context(), p, &out))
	var rows []popularityView
	check(t, json.Unmarshal(out.Bytes(), &rows))
	for _, row := range rows {
		if row.Term == term && row.Country == country {
			return row
		}
	}
	t.Fatal("missing watch", term, country, out.String())
	return popularityView{}
}

func TestKeywordPopularityArchiveReuseAndRead(t *testing.T) {
	s, ctx := lookupSearchService(t), t.Context()
	p := s.pool
	for _, q := range []apple.Query{
		{Country: "BR", Locale: "pt-BR", Term: "galeria online"},
		{Country: "BR", Locale: "en-GB", Term: "Galeria  Online"},
		{Country: "BR", Locale: "pt-BR", Term: "aquarelas"},
		{Country: "US", Locale: "en-US", Term: "galeria online"},
	} {
		trackedSearch(t, s, q, 1, page)
	}
	if v := watchPopularity(t, p, "galeria online", "BR"); v.Score != nil || v.Source != nil || v.Status != "unknown" {
		t.Fatal("popularity before any source", v)
	}
	targets, err := KeywordTargets(ctx, p, "BR", time.Hour, 10)
	check(t, err)
	if strings.Join(targets, "|") != "galeria online|aquarelas" {
		t.Fatal("expected one target per keyword", targets)
	}

	calls := 0
	client := keywordFetcher(func(q apple.KeywordQuery) (apple.AdsResponse, error) {
		calls++
		return keywordAnswer(64)(q)
	})
	q := apple.KeywordQuery{App: 42, Country: "br", Terms: []string{"Galeria Online", "aquarelas", "galeria  online"}}
	ticket, err := s.Ads.FetchKeywords(ctx, client, testAdsCookie, q)
	check(t, err)
	secret := "synthetic-never-store-this-session"
	assertDB(t, p, `SELECT r.state='processing' AND r.query->>'country'='BR' AND r.query->>'app'='42'
		AND r.query->'terms'='["galeria online","aquarelas"]'::jsonb
		AND r.request_body::text='{"storefronts":["BR"],"terms":["galeria online","aquarelas"]}'
		AND (SELECT count(*) FROM river_job WHERE kind='ads_keywords_parse' AND queue='ads_keywords_parse')=1
		AND NOT EXISTS (SELECT FROM river_job WHERE kind='ads_parse')
		AND NOT EXISTS (SELECT FROM ads_keyword_popularity)
		AND NOT EXISTS (SELECT FROM river_job WHERE position($1 IN args::text)>0)
		AND position($1 IN row_to_json(r)::text)=0
		AND (SELECT position($1 IN a.url)=0 AND a.url='https://app-ads.apple.com/cm/api/v2/keywords/popularities?adamId=42'
			FROM http_attempts a WHERE a.ads_run_id=r.id)
		FROM ads_runs r WHERE r.id=$2`, secret, ticket.RunID)
	reused, err := s.Ads.FetchKeywords(ctx, client, testAdsCookie, q)
	check(t, err)
	if ticket.Reused || !reused.Reused || reused.RunID != ticket.RunID || calls != 1 {
		t.Fatal("expected local reuse", ticket, reused, calls)
	}

	// The command may exit right after the archive transaction. A worker
	// without any credential finishes the run.
	s, err = New(p, nil)
	check(t, err)
	workerCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	stopped := make(chan error, 1)
	go func() { stopped <- s.Run(workerCtx) }()
	for done := false; !done; {
		check(t, p.QueryRow(ctx, `SELECT state='done' FROM ads_runs WHERE id=$1`, ticket.RunID).Scan(&done))
		select {
		case <-workerCtx.Done():
			t.Fatal("worker failed to process keyword answer")
		case <-time.After(40 * time.Millisecond):
		}
	}
	cancel()
	check(t, <-stopped)

	var wg sync.WaitGroup
	for range 3 {
		wg.Go(func() {
			if err := s.Ads.Process(ctx, ticket.RunID); err != nil {
				t.Error(err)
			}
			if err := s.Ads.Finish(ctx, ticket.RunID); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	assertDB(t, p, `SELECT count(*)=2 AND bool_and(k.country='BR' AND k.score=64 AND k.observed_at=h.received_at)
		AND array_agg(k.term ORDER BY k.row_number)=ARRAY['galeria online','aquarelas']
		AND array_agg(k.keyword_key ORDER BY k.row_number)=ARRAY['galeria online','aquarelas']
		FROM ads_keyword_popularity k JOIN ads_runs r ON r.id=k.run_id JOIN http_responses h ON h.attempt_id=r.attempt_id`)
	data, state, err := s.Ads.Report(ctx, ticket)
	check(t, err)
	var report struct {
		Kind    string
		Attempt int64 `json:"attempt_id"`
		Count   int   `json:"row_count"`
		Rows    []struct {
			Term, Country string
			Score         *int
		}
	}
	check(t, json.Unmarshal(data, &report))
	if state != "done" || report.Kind != "keywords" || report.Count != 2 || len(report.Rows) != 2 ||
		report.Rows[0].Term != "galeria online" || report.Rows[0].Country != "BR" || *report.Rows[0].Score != 64 ||
		bytes.Contains(data, []byte(secret)) {
		t.Fatal(string(data))
	}
	saved, err := archive.Load(ctx, p, report.Attempt)
	check(t, err)
	original, _ := keywordAnswer(64)(apple.KeywordQuery{Terms: []string{"galeria online", "aquarelas"}})
	if !bytes.Equal(saved.Body, original.Body) {
		t.Fatal("original bytes changed")
	}

	// Both locales of the Brazilian keyword read the answer. Another
	// storefront does not, and coverage still comes from reports only.
	for _, term := range []string{"galeria online", "galeria  online"} {
		v := watchPopularity(t, p, term, "BR")
		if v.Score == nil || *v.Score != 64 || v.Source == nil || *v.Source != "keyword" || v.Status != "measured" ||
			v.RunID == nil || *v.RunID != ticket.RunID || v.Observed == nil || !v.Observed.Equal(saved.ReceivedAt) ||
			v.Month == nil || *v.Month != saved.ReceivedAt.UTC().Format("2006-01") || v.Coverage != nil {
			t.Fatal("keyword answer not shown", v)
		}
	}
	if v := watchPopularity(t, p, "galeria online", "US"); v.Score != nil || v.Source != nil || v.Status != "unknown" {
		t.Fatal("answer crossed storefronts", v)
	}
	targets, err = KeywordTargets(ctx, p, "BR", time.Hour, 10)
	check(t, err)
	if len(targets) != 0 {
		t.Fatal("recent answers must not be requested again", targets)
	}
	// A requested term that Apple left out counts as asked.
	trackedSearch(t, s, apple.Query{Country: "BR", Locale: "pt-BR", Term: "sem resposta"}, 1, page)
	partial, err := s.Ads.FetchKeywords(ctx, keywordFetcher(func(q apple.KeywordQuery) (apple.AdsResponse, error) {
		q.Terms = q.Terms[:1]
		return keywordAnswer(30)(q)
	}), testAdsCookie, apple.KeywordQuery{App: 42, Country: "BR", Terms: []string{"aquarelas", "sem resposta"}})
	check(t, err)
	check(t, s.Ads.Finish(ctx, partial.RunID))
	targets, err = KeywordTargets(ctx, p, "BR", time.Hour, 10)
	check(t, err)
	if len(targets) != 0 {
		t.Fatal("an unanswered term was requested again", targets)
	}
	if v := watchPopularity(t, p, "sem resposta", "BR"); v.Score != nil || v.Status != "unknown" {
		t.Fatal("an unanswered term gained a score", v)
	}
	targets, err = KeywordTargets(ctx, p, "BR", 0, 1)
	check(t, err)
	if len(targets) != 1 {
		t.Fatal("zero max age refreshes, within the limit", targets)
	}

	list, err := s.Ads.List(ctx)
	check(t, err)
	if !json.Valid(list) || bytes.Contains(list, []byte(secret)) || !bytes.Contains(list, []byte(`"kind":"keywords"`)) {
		t.Fatal("unsafe or incomplete history", string(list))
	}
	for _, query := range []string{
		"DELETE FROM ads_keyword_popularity WHERE false", "UPDATE ads_keyword_popularity SET score=1 WHERE false",
		"UPDATE ads_runs SET query='{}' WHERE false",
	} {
		if _, err = p.Exec(ctx, query); err == nil {
			t.Fatal("excess permissions", query)
		}
	}
	// A stored row that the archive does not contain fails verification.
	_, err = p.Exec(ctx, `INSERT INTO ads_keyword_popularity(run_id,row_number,country,observed_at,term,keyword_key,score)
		SELECT run_id,3,country,observed_at,'unexpected','unexpected',9 FROM ads_keyword_popularity WHERE row_number=1`)
	check(t, err)
	if err = s.Ads.Process(ctx, ticket.RunID); err == nil {
		t.Fatal("accepted rows missing from the archive")
	}
	assertDB(t, p, `SELECT NOT EXISTS(SELECT FROM ads_popularity) AND (SELECT count(*) FROM ads_runs)=2`)
}

// The same value seen again is a new observation, and an older value that
// returns is not confused with the first time it was seen.
func TestKeywordPopularityKeepsRepeatedObservations(t *testing.T) {
	s, ctx := lookupSearchService(t), t.Context()
	trackedSearch(t, s, apple.Query{Country: "BR", Locale: "pt-BR", Term: "aquarelas"}, 1, page)
	var runs []int64
	for i, score := range []int{34, 41, 34, 34} {
		// A different app context is a different request, so none is reused.
		q := apple.KeywordQuery{App: int64(100 + i), Country: "BR", Terms: []string{"aquarelas"}}
		ticket, err := s.Ads.FetchKeywords(ctx, keywordAnswer(score), testAdsCookie, q)
		check(t, err)
		check(t, s.Ads.Finish(ctx, ticket.RunID))
		check(t, s.Ads.Finish(ctx, ticket.RunID))
		runs = append(runs, ticket.RunID)
		if v := watchPopularity(t, s.pool, "aquarelas", "BR"); v.Score == nil || *v.Score != score || *v.RunID != ticket.RunID {
			t.Fatal("latest observation not shown", i, v)
		}
	}
	assertDB(t, s.pool, `SELECT array_agg(score ORDER BY observed_at,run_id)=ARRAY[34,41,34,34]::smallint[]
		AND count(DISTINCT run_id)=4 AND count(DISTINCT observed_at)=4 FROM ads_keyword_popularity`)
	for _, id := range runs {
		check(t, s.Ads.Process(ctx, id))
	}
	assertDB(t, s.pool, `SELECT count(*)=4 FROM ads_keyword_popularity`)
}

func TestKeywordPopularityFailures(t *testing.T) {
	s, ctx := lookupSearchService(t), t.Context()
	p := s.pool
	trackedSearch(t, s, apple.Query{Country: "BR", Locale: "pt-BR", Term: "aquarelas"}, 1, page)
	retry := 90 * time.Second
	// Keyword requests never spend or delay the iTunes Search budget.
	var budget time.Time
	check(t, p.QueryRow(ctx, "SELECT next_at FROM apple_budget").Scan(&budget))
	for i, tc := range []struct {
		status      int
		body, state string
		err         error
	}{
		{403, `{"status":"error"}`, "failed", nil},
		{302, "", "failed", nil},
		{404, `{"error":"app"}`, "failed", nil},
		{0, `{"data":[`, "failed", context.DeadlineExceeded},
		{200, "<!DOCTYPE html><html>Sign in</html>", "invalid", nil},
		{200, `{"status":"success","data":[{"name":"aquarelas","popularity":500}]}`, "invalid", nil},
		{200, "", "invalid", nil},
		{200, `{"status":"success","data":[]}`, "done", nil},
		{429, "slow down", "failed", nil},
	} {
		q := apple.KeywordQuery{App: int64(i + 1), Country: "BR", Terms: []string{"aquarelas"}}
		client := keywordFetcher(func(inner apple.KeywordQuery) (apple.AdsResponse, error) {
			// A second command during the call must not reach Apple.
			_, e := s.Ads.FetchKeywords(ctx, keywordFetcher(func(apple.KeywordQuery) (apple.AdsResponse, error) {
				t.Fatal("second concurrent call")
				return apple.AdsResponse{}, nil
			}), testAdsCookie, apple.KeywordQuery{App: 999, Country: "BR", Terms: []string{"aquarelas"}})
			if e == nil || !strings.Contains(e.Error(), "busy") {
				t.Fatal(e)
			}
			resp := apple.Response{Status: tc.status, Body: []byte(tc.body)}
			if tc.status == 429 {
				resp.RetryAfterHeader, resp.RetryAfter = "90", retry
			}
			return apple.AdsResponse{Response: resp}, tc.err
		})
		ticket, err := s.Ads.FetchKeywords(ctx, client, testAdsCookie, q)
		check(t, err)
		check(t, s.Ads.Finish(ctx, ticket.RunID))
		_, state, err := s.Ads.Report(ctx, ticket)
		check(t, err)
		if state != tc.state {
			t.Fatal(i, state)
		}
		var attempt int64
		check(t, p.QueryRow(ctx, "SELECT attempt_id FROM ads_runs WHERE id=$1", ticket.RunID).Scan(&attempt))
		rec, err := archive.Load(ctx, p, attempt)
		check(t, err)
		if string(rec.Body) != tc.body {
			t.Fatal("lost failed payload", i)
		}
		if tc.state != "done" {
			// Neither a failure nor an unreadable answer may be reused as success.
			again, err := s.Ads.FetchKeywords(ctx, keywordFetcher(func(apple.KeywordQuery) (apple.AdsResponse, error) {
				return apple.AdsResponse{Response: apple.Response{Status: 500, Body: []byte("again")}}, nil
			}), testAdsCookie, q)
			if tc.status == 429 {
				if err == nil || !strings.Contains(err.Error(), "retry in") {
					t.Fatal("ignored Retry-After", err)
				}
				continue
			}
			check(t, err)
			if again.Reused || again.RunID == ticket.RunID {
				t.Fatal("reused an unsuccessful run", i)
			}
			if tc.state == "failed" {
				if err = s.Ads.Process(ctx, ticket.RunID); err == nil {
					t.Fatal("replayed a failed response", i)
				}
			}
		}
	}
	// The wait belongs to the web console. The report API stays available,
	// and a waiting report quota does not block keyword requests either.
	if _, err := s.Ads.Fetch(ctx, adsFetcher(func() (apple.AdsResponse, error) {
		zero, reset := int64(0), int64(600)
		return apple.AdsResponse{Response: apple.Response{Status: 200, Body: []byte(adsPage)}, Remaining: &zero, Reset: &reset}, nil
	}), 1, testAdsToken, adsQuery); err != nil {
		t.Fatal("keyword wait blocked the report", err)
	}
	assertDB(t, p, `SELECT (SELECT count(*) FROM ads_runs WHERE query ? 'terms' AND resume_at>now()+interval '60 seconds')=1
		AND (SELECT count(*) FROM ads_runs WHERE NOT query ? 'terms' AND resume_at>now()+interval '500 seconds')=1
		AND (SELECT next_at=$1 FROM apple_budget)`, budget)
	if _, err := s.Ads.FetchKeywords(ctx, nil, "", apple.KeywordQuery{App: 1, Country: "BR", Terms: []string{"a"}}); err == nil {
		t.Fatal("accepted empty cookie")
	}
	if _, err := s.Ads.FetchKeywords(ctx, nil, testAdsCookie, apple.KeywordQuery{App: 1, Country: "BR"}); err == nil {
		t.Fatal("accepted empty term list")
	}
	// An invalid answer stays in the archive and can be read again later.
	assertDB(t, p, `SELECT count(*)=3 AND bool_and(error_message<>'' AND attempt_id IS NOT NULL) FROM ads_runs WHERE state='invalid'`)
	if v := watchPopularity(t, p, "aquarelas", "BR"); v.Score != nil || v.Status != "unknown" {
		t.Fatal("failure became a measurement", v)
	}
	assertDB(t, p, `SELECT NOT EXISTS(SELECT FROM ads_keyword_popularity)
		AND NOT EXISTS(SELECT FROM river_job WHERE position('synthetic-never-store' IN args::text)>0)
		AND NOT EXISTS(SELECT FROM ads_runs r WHERE position('synthetic-never-store' IN row_to_json(r)::text)>0)`)
}

// A database written by the previous version gains the request kind without
// touching its reports, and both sources then decide by month.
func TestKeywordPopularityUpgradeAndPrecedence(t *testing.T) {
	ctx := t.Context()
	var legacy int64
	p := databaseSeeded(t, func(db *pgxpool.Pool) {
		seedDiscoverySchema(t, db, "017_astro.sql")
		_, err := db.Exec(ctx, `INSERT INTO apple_storefront_locales VALUES ('US','USA','United States','en-US',true,'en_us',current_date)`)
		check(t, err)
		check(t, db.QueryRow(ctx, `INSERT INTO ads_runs(request_key,query,request_body,state,resume_at)
			VALUES (sha256('legacy'),'{"country":"US","month":"2024-11","offset":0,"limit":5000}','{}','fetching',NULL)
			RETURNING id`).Scan(&legacy))
	})
	s, err := New(p, testApple{fetchFunc: func(context.Context, apple.Query) (apple.Response, error) {
		return apple.Response{Status: 200, Body: []byte(page)}, nil
	}})
	check(t, err)
	assertDB(t, p, `SELECT NOT (query ? 'terms') FROM ads_runs WHERE id=$1`, legacy)

	trackedSearch(t, s, apple.Query{Country: "US", Locale: "en-US", Term: "pdf scanner"}, 1, page)
	// Direct answers dated inside and before the report month, as stored rows.
	observe := func(at string, score int) {
		t.Helper()
		_, err := p.Exec(ctx, `INSERT INTO ads_keyword_popularity(run_id,row_number,country,observed_at,term,keyword_key,score)
			SELECT $1,coalesce(max(row_number),0)+1,'US',$2::timestamptz,'pdf scanner','pdf scanner',$3
			FROM ads_keyword_popularity WHERE run_id=$1`, legacy, at, score)
		check(t, err)
	}
	observe("2024-12-31T23:59:59Z", 11)
	if v := watchPopularity(t, p, "pdf scanner", "US"); *v.Score != 11 || *v.Source != "keyword" || *v.Month != "2024-12" || v.Status != "measured" {
		t.Fatal("older direct answer alone", v)
	}
	report, err := s.Ads.Fetch(ctx, adsFetcher(func() (apple.AdsResponse, error) {
		return apple.AdsResponse{Response: apple.Response{Status: 200, Body: []byte(adsPage)}}, nil
	}), 1, testAdsToken, adsQuery)
	check(t, err)
	check(t, s.Ads.Process(ctx, report.RunID))
	want := func(score int, source, month string) {
		t.Helper()
		v := watchPopularity(t, p, "pdf scanner", "US")
		if v.Score == nil || *v.Score != score || *v.Source != source || *v.Month != month || v.Status != "measured" {
			t.Fatal("unexpected precedence", v)
		}
		if (source == "report") != (v.Observed == nil) {
			t.Fatal("observation time belongs to direct answers only", v)
		}
	}
	want(74, "report", adsQuery.Month) // 2025-01 report is newer than 2024-12
	observe("2025-01-31T23:59:59Z", 12)
	want(74, "report", adsQuery.Month) // same month: the report wins
	observe("2025-02-01T00:00:00Z", 13)
	want(13, "keyword", "2025-02") // a later month: the direct answer wins
	live, err := s.Ads.FetchKeywords(ctx, keywordAnswer(5), testAdsCookie, apple.KeywordQuery{App: 7, Country: "US", Terms: []string{"PDF Scanner"}})
	check(t, err)
	check(t, s.Ads.Finish(ctx, live.RunID))
	want(5, "keyword", time.Now().UTC().Format("2006-01"))

	// In one month a scored value beats an unscored one from the other source.
	trackedSearch(t, s, apple.Query{Country: "US", Locale: "en-US", Term: "notes"}, 2, page)
	month := time.Now().UTC().Format("2006-01")
	_, err = p.Exec(ctx, `INSERT INTO ads_keyword_popularity(run_id,row_number,country,observed_at,term,keyword_key,score)
		VALUES ($1,90,'US',clock_timestamp(),'notes','notes',NULL)`, legacy)
	check(t, err)
	if v := watchPopularity(t, p, "notes", "US"); v.Score != nil || v.Status != "unscored" || *v.Source != "keyword" {
		t.Fatal("unscored direct answer", v)
	}
	_, err = p.Exec(ctx, `INSERT INTO ads_popularity(run_id,row_number,country,month,genre,term,keyword_key,score)
		VALUES ($1,90,'US',$2,'BUSINESS','notes','notes',61)`, report.RunID, month)
	check(t, err)
	if v := watchPopularity(t, p, "notes", "US"); v.Score == nil || *v.Score != 61 || *v.Source != "report" {
		t.Fatal("scored report must beat an unscored direct answer of the same month", v)
	}
	// Coverage ignores direct answers.
	assertDB(t, p, `SELECT NOT EXISTS (SELECT FROM (`+completeReports+`) c)`)
	var out bytes.Buffer
	check(t, Status(ctx, p, &out))
	if !json.Valid(out.Bytes()) {
		t.Fatal(out.String())
	}
}

var _ ads.KeywordFetcher = keywordFetcher(nil)

func TestKeywordBatches(t *testing.T) {
	s, ctx := lookupSearchService(t), t.Context()
	terms := make([]string, 250)
	for i := range terms {
		terms[i] = fmt.Sprintf("Term %03d", i)
	}
	q := apple.KeywordQuery{App: 42, Country: "BR", Terms: terms}
	var sizes []int
	client := keywordFetcher(func(q apple.KeywordQuery) (apple.AdsResponse, error) {
		sizes = append(sizes, len(q.Terms))
		return keywordAnswer(len(sizes))(q)
	})
	var reports []json.RawMessage
	emit := func(r json.RawMessage) error { reports = append(reports, r); return nil }
	check(t, s.Ads.FetchKeywordBatches(ctx, client, testAdsCookie, q, time.Millisecond, emit))
	if fmt.Sprint(sizes) != "[100 100 50]" || len(reports) != 3 {
		t.Fatal("expected three explicit requests", sizes, len(reports))
	}
	assertDB(t, s.pool, `SELECT count(*)=250 AND count(DISTINCT keyword_key)=250 AND count(DISTINCT run_id)=3
		AND min(term)='term 000' FROM ads_keyword_popularity`)
	// A repeated command reads the stored batches and calls nothing.
	check(t, s.Ads.FetchKeywordBatches(ctx, client, testAdsCookie, q, time.Hour, emit))
	if len(sizes) != 3 || len(reports) != 6 || !bytes.Contains(reports[5], []byte(`"reused":true`)) {
		t.Fatal("expected reuse without waiting", sizes, len(reports))
	}
	// An invalid term anywhere stops the command before the first request.
	// A fresh answer with none of the requested terms stops the command.
	silent := 0
	err := s.Ads.FetchKeywordBatches(ctx, keywordFetcher(func(apple.KeywordQuery) (apple.AdsResponse, error) {
		silent++
		return apple.AdsResponse{Response: apple.Response{Status: 200, Body: []byte(`{"status":"success","data":[]}`)}}, nil
	}), testAdsCookie, apple.KeywordQuery{App: 45, Country: "BR", Terms: terms}, time.Millisecond, emit)
	if err == nil || !strings.Contains(err.Error(), "answered none") || silent != 1 {
		t.Fatal("kept asking after an empty answer", err, silent)
	}
	// Its terms stay due, so a corrected app or session asks them again.
	trackedSearch(t, s, apple.Query{Country: "BR", Locale: "pt-BR", Term: "novo termo"}, 1, page)
	_, err = s.Ads.FetchKeywords(ctx, keywordFetcher(func(apple.KeywordQuery) (apple.AdsResponse, error) {
		return apple.AdsResponse{Response: apple.Response{Status: 200, Body: []byte(`{"data":[]}`)}}, nil
	}), testAdsCookie, apple.KeywordQuery{App: 46, Country: "BR", Terms: []string{"novo termo"}})
	check(t, err)
	assertDB(t, s.pool, `SELECT count(*)=2 FROM ads_runs WHERE state='processing' OR row_count=0`)
	check(t, s.Ads.Finish(ctx, 5))
	due, err := KeywordTargets(ctx, s.pool, "BR", time.Hour, 10)
	check(t, err)
	if fmt.Sprint(due) != "[novo termo]" {
		t.Fatal("an empty answer hid its terms", due)
	}
	bad := apple.KeywordQuery{App: 43, Country: "BR", Terms: append(append([]string{}, terms[:150]...), "bad\x00term")}
	if err := s.Ads.FetchKeywordBatches(ctx, client, testAdsCookie, bad, time.Millisecond, emit); err == nil || len(sizes) != 3 {
		t.Fatal("validated too late", err, sizes)
	}
	// An expired session costs one request and names the cause.
	calls := 0
	expired := keywordFetcher(func(apple.KeywordQuery) (apple.AdsResponse, error) {
		calls++
		return apple.AdsResponse{Response: apple.Response{Status: 403, Body: []byte("denied")}}, nil
	})
	q.App = 44
	err = s.Ads.FetchKeywordBatches(ctx, expired, testAdsCookie, q, time.Millisecond, emit)
	if err == nil || !strings.Contains(err.Error(), "rejected the web session (HTTP 403)") || calls != 1 ||
		strings.Contains(err.Error(), "synthetic") {
		t.Fatal(err, calls)
	}
	assertDB(t, s.pool, `SELECT count(*)=6 FROM ads_runs`)
	err = s.Ads.FetchKeywordBatches(ctx, keywordFetcher(func(apple.KeywordQuery) (apple.AdsResponse, error) {
		return apple.AdsResponse{Response: apple.Response{Status: 403, Body: []byte(`{"error":{"errors":[{"messageCode":"NO_USER_OWNED_APPS_FOUND_CODE"}]}}`)}}, nil
	}), testAdsCookie, apple.KeywordQuery{App: 77, Country: "BR", Terms: []string{"dono"}}, 0, emit)
	if err == nil || !strings.Contains(err.Error(), "does not own app 77") {
		t.Fatal("an ownership refusal was reported as an ended session", err)
	}
	if err = s.Ads.FetchKeywordBatches(ctx, client, testAdsCookie, apple.KeywordQuery{App: 1, Country: "BR"}, 0, emit); err == nil {
		t.Fatal("accepted no terms")
	}
}
