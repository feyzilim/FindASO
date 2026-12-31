package search

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"findaso/internal/ads"
	"findaso/internal/apple"
)

// sessionClient records the cookie of every call.
type sessionClient struct {
	mu      sync.Mutex
	cookies []string
	asked   []apple.KeywordQuery
	answer  func(apple.KeywordQuery) (apple.AdsResponse, error)
}

func (c *sessionClient) AdsKeywordPopularity(_ context.Context, cookie string, q apple.KeywordQuery) (apple.AdsResponse, error) {
	c.mu.Lock()
	c.cookies, c.asked = append(c.cookies, cookie), append(c.asked, q)
	answer := c.answer
	c.mu.Unlock()
	return answer(q)
}

func (c *sessionClient) calls() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.cookies)
}

func status(code int, body string) func(apple.KeywordQuery) (apple.AdsResponse, error) {
	return func(apple.KeywordQuery) (apple.AdsResponse, error) {
		return apple.AdsResponse{Response: apple.Response{Status: code, Body: []byte(body)}}, nil
	}
}

func sessionState(t *testing.T, s *Service) ads.Session {
	t.Helper()
	v, err := s.Ads.SessionStatus(t.Context())
	check(t, err)
	return v
}

func dueNow(t *testing.T, s *Service) {
	t.Helper()
	_, err := s.pool.Exec(t.Context(), "UPDATE ads_session SET next_at=clock_timestamp()")
	check(t, err)
}

func assertSessionRetry(t *testing.T, s *Service, code string) {
	t.Helper()
	assertDB(t, s.pool, `SELECT state='active' AND expired_at IS NULL AND last_error=$1
		AND next_at BETWEEN clock_timestamp()+interval '295 seconds' AND clock_timestamp()+interval '300 seconds'
		FROM ads_session`, code)
}

func TestAdsSessionSyncAndExpiry(t *testing.T) {
	s, ctx := lookupSearchService(t), t.Context()
	p := s.pool
	client := &sessionClient{answer: keywordAnswer(33)}
	s.AdsClient = client
	for _, q := range []apple.Query{
		{Country: "BR", Locale: "pt-BR", Term: "aquarelas"},
		{Country: "BR", Locale: "pt-BR", Term: "galeria online"},
		{Country: "US", Locale: "en-US", Term: "notes"},
	} {
		trackedSearch(t, s, q, 1, page)
	}

	// Without a key nothing is stored and nothing is asked.
	if v := sessionState(t, s); v.State != "none" || v.Storage {
		t.Fatal(v)
	}
	if err := s.Ads.SaveSession(ctx, 42, testAdsCookie); !errors.Is(err, ads.ErrNoSessionKey) {
		t.Fatal(err)
	}
	check(t, s.SyncAdsSession(ctx))
	s.Ads.SetSessionKey([]byte("fixture-key-0123456789abcdef0123456789"))
	check(t, s.SyncAdsSession(ctx))
	if client.calls() != 0 {
		t.Fatal("asked without a session")
	}
	for _, bad := range []string{"", "no-pair", "a=b\nc=d"} {
		if err := s.Ads.SaveSession(ctx, 42, bad); !errors.Is(err, ads.ErrBadSession) {
			t.Fatal(bad, err)
		}
	}
	if err := s.Ads.SaveSession(ctx, 0, testAdsCookie); !errors.Is(err, ads.ErrBadSession) {
		t.Fatal(err)
	}

	// The stored value is ciphertext, and no read returns it.
	check(t, s.Ads.SaveSession(ctx, 42, "Cookie: "+testAdsCookie))
	assertDB(t, p, `SELECT position('synthetic' IN encode(cookie,'escape'))=0 AND length(cookie)>40 FROM ads_session`)
	v := sessionState(t, s)
	if v.State != "active" || !v.Storage || *v.AppID != 42 || v.CheckedAt != nil || v.NextAt == nil {
		t.Fatal(v)
	}
	if text := fmt.Sprintf("%+v", v); strings.Contains(text, "synthetic") {
		t.Fatal("status leaks the cookie")
	}

	// One request per step. Apple's renewed cookie replaces the old value.
	client.answer = func(q apple.KeywordQuery) (apple.AdsResponse, error) {
		r, err := keywordAnswer(33)(q)
		r.Cookies = []*http.Cookie{{Name: "myacinfo", Value: "renewed-synthetic-session-value-9876543210"}, {Name: "geo", MaxAge: -1}}
		return r, err
	}
	check(t, s.SyncAdsSession(ctx))
	if client.calls() != 1 || client.cookies[0] != testAdsCookie || client.asked[0].App != 42 || client.asked[0].Country != "BR" || len(client.asked[0].Terms) != 2 {
		t.Fatal(client.cookies, client.asked)
	}
	if v = sessionState(t, s); v.State != "active" || v.CheckedAt == nil || v.LastRunID == nil || v.LastError != "" || !v.NextAt.After(time.Now().Add(30*time.Second)) || v.NextAt.After(time.Now().Add(2*time.Minute)) {
		t.Fatal(v)
	}
	if got := watchPopularity(t, p, "aquarelas", "BR"); got.Score == nil || *got.Score != 33 || *got.Source != "keyword" {
		t.Fatal(got)
	}
	// Not due yet.
	check(t, s.SyncAdsSession(ctx))
	if client.calls() != 1 {
		t.Fatal("asked before the next step was due")
	}
	client.answer = keywordAnswer(34)
	dueNow(t, s)
	check(t, s.SyncAdsSession(ctx))
	if client.calls() != 2 || client.cookies[1] != "myacinfo=renewed-synthetic-session-value-9876543210" || client.asked[1].Country != "US" {
		t.Fatal(client.cookies, client.asked)
	}
	assertDB(t, p, `SELECT position('renewed' IN encode(cookie,'escape'))=0 FROM ads_session`)

	// A useful batch restarts the idle timer. Local polling continues.
	dueNow(t, s)
	check(t, s.SyncAdsSession(ctx))
	if client.calls() != 2 {
		t.Fatal("probe immediately followed a real batch")
	}
	idleDue(t, s)
	check(t, s.SyncAdsSession(ctx))
	if client.calls() != 3 || len(client.asked[2].Terms) != 1 {
		t.Fatal("no check request", client.asked)
	}
	// A probe delays only other probes. Local polling continues.
	if v = sessionState(t, s); v.State != "active" || v.NextAt.After(time.Now().Add(2*time.Minute)) {
		t.Fatal("probe suspended useful work", v)
	}
	assertDB(t, p, "SELECT probe_at=checked_at+interval '10 minutes' FROM ads_session")
	dueNow(t, s)
	check(t, s.SyncAdsSession(ctx))
	if client.calls() != 3 {
		t.Fatal("repeated an idle probe")
	}
	// A secret too short to protect a dump does not enable storage.
	short := lookupSearchService(t)
	short.Ads.SetSessionKey([]byte("short"))
	if v := sessionState(t, short); v.Storage {
		t.Fatal("short key accepted")
	}
	// Two steps at once make one request.
	trackedSearch(t, s, apple.Query{Country: "US", Term: "new notes"}, 1, page)
	dueNow(t, s)
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() { defer wg.Done(); _ = s.SyncAdsSession(ctx) }()
	}
	wg.Wait()
	if client.calls() != 4 {
		t.Fatal("concurrent steps", client.calls())
	}

	// stored answers cannot be aged by the service role, so each case below
	// watches a term that was never asked.
	n := 0
	due := func() {
		n++
		trackedSearch(t, s, apple.Query{Country: "BR", Locale: "pt-BR", Term: fmt.Sprintf("termo novo %d", n)}, 1, page)
	}
	// Failures that say nothing about the session keep it.
	for i, tc := range []struct {
		answer func(apple.KeywordQuery) (apple.AdsResponse, error)
		code   string
	}{
		{status(400, `{"error":"x"}`), "http_400"},
		{status(500, `{"error":"x"}`), "http_500"},
		{status(503, `service unavailable`), "http_503"},
		{func(apple.KeywordQuery) (apple.AdsResponse, error) {
			return apple.AdsResponse{}, errors.New("dial timeout")
		}, "network"},
		{status(200, `{"status":"success","data":[]}`), "no_answer"},
		{status(200, `{"status":"success"`), "invalid"},
		// Apple accepted the session and refused the app.
		{status(403, `{"status":"error","error":{"errors":[{"messageCode":"NO_USER_OWNED_APPS_FOUND_CODE"}]}}`), "no_owned_app"},
	} {
		client.answer = tc.answer
		dueNow(t, s)
		due()
		check(t, s.SyncAdsSession(ctx))
		if v = sessionState(t, s); client.calls() != 5+i || v.State != "active" || v.LastError != tc.code || v.ExpiredAt != nil {
			t.Fatal(tc.code, client.calls(), v)
		}
		assertSessionRetry(t, s, tc.code)
		check(t, s.SyncAdsSession(ctx))
		if client.calls() != 5+i {
			t.Fatal("retried early", tc.code)
		}
	}

	// Apple rejects the session: it is marked, and no further request is made.
	calls := client.calls()
	for i, tc := range []struct {
		answer func(apple.KeywordQuery) (apple.AdsResponse, error)
		code   string
	}{
		{status(401, `{"error":"unauthorized"}`), "http_401"},
		{status(403, `{"errorMsg":"User is not logged in. Please Refresh","errorCode":"403","internalErrorCode":"REFRESH"}`), "http_403"},
		{status(302, ``), "http_302"},
		{status(200, "\n<!DOCTYPE html><html><title>Sign In</title></html>"), "sign_in_page"},
	} {
		check(t, s.Ads.SaveSession(ctx, 42, testAdsCookie))
		client.answer = tc.answer
		due()
		check(t, s.SyncAdsSession(ctx))
		v = sessionState(t, s)
		if client.calls() != calls+i+1 || v.State != "expired" || v.LastError != tc.code || v.ExpiredAt == nil || v.NextAt != nil || v.LastRunID == nil {
			t.Fatal(tc.code, client.calls(), v)
		}
		dueNow(t, s)
		check(t, s.SyncAdsSession(ctx))
		if client.calls() != calls+i+1 {
			t.Fatal("asked with an expired session")
		}
	}
	assertDB(t, p, `SELECT NOT EXISTS (SELECT FROM ads_runs WHERE position('synthetic' IN query::text||error_message)>0)
		AND NOT EXISTS (SELECT FROM river_job WHERE position('synthetic' IN args::text)>0)
		AND NOT EXISTS (SELECT FROM http_responses WHERE position('synthetic' IN error_message)>0)
		AND NOT EXISTS (SELECT FROM http_attempts WHERE position('synthetic' IN url)>0)
		AND NOT EXISTS (SELECT FROM ads_session WHERE position('synthetic' IN last_error)>0)`)

	// A stop during the request says nothing about the session: it is tried
	// again soon and no failure is shown.
	check(t, s.Ads.SaveSession(ctx, 42, testAdsCookie))
	stopping, stop := context.WithCancel(ctx)
	client.answer = func(apple.KeywordQuery) (apple.AdsResponse, error) {
		stop()
		return apple.AdsResponse{}, context.Canceled
	}
	due()
	check(t, s.SyncAdsSession(stopping))
	if v = sessionState(t, s); v.State != "active" || v.LastError != "" || v.NextAt.After(time.Now().Add(2*time.Minute)) {
		t.Fatal("a stop parked the session", v)
	}
	// A session saved while a request is in flight keeps its own state.
	check(t, s.Ads.SaveSession(ctx, 42, testAdsCookie))
	client.answer = func(apple.KeywordQuery) (apple.AdsResponse, error) {
		time.Sleep(5 * time.Millisecond)
		check(t, s.Ads.SaveSession(ctx, 43, "fresh=another-synthetic-session-value-000111222"))
		return status(401, ``)(apple.KeywordQuery{})
	}
	due()
	check(t, s.SyncAdsSession(ctx))
	if v = sessionState(t, s); v.State != "active" || *v.AppID != 43 || v.LastError != "" || v.CheckedAt != nil {
		t.Fatal("the old session's outcome was written to the new one", v)
	}

	// A changed key cannot open the stored value.
	calls = client.calls()
	s.Ads.SetSessionKey([]byte("another-key-0123456789abcdef0123456789"))
	dueNow(t, s)
	check(t, s.SyncAdsSession(ctx))
	if v = sessionState(t, s); v.State != "expired" || v.LastError != "unreadable" || client.calls() != calls {
		t.Fatal(v)
	}
	check(t, s.Ads.DeleteSession(ctx))
	if v = sessionState(t, s); v.State != "none" || v.AppID != nil {
		t.Fatal(v)
	}
	assertDB(t, p, `SELECT count(*)>0 FROM ads_keyword_popularity`)
}

func TestAdsSessionSkipsRejectedStorefrontsOnlyForAutomaticCalls(t *testing.T) {
	s, ctx := lookupSearchService(t), t.Context()
	s.Ads.SetSessionKey([]byte("fixture-key-0123456789abcdef0123456789"))
	check(t, s.Ads.SaveSession(ctx, 42, testAdsCookie))
	client := &sessionClient{answer: keywordAnswer(33)}
	s.AdsClient = client
	for _, country := range []string{"VE", "YE"} {
		trackedSearch(t, s, apple.Query{Country: country, Term: "notes"}, 1, page)
	}
	check(t, s.SyncAdsSession(ctx))
	if client.calls() != 0 || sessionState(t, s).LastError != "" {
		t.Fatal("sent an automatic request to a rejected storefront")
	}
	// A storefront outside the advertising list without a confirmed
	// rejection still participates in both normal and probe requests.
	for _, term := range []string{"notes", "music"} {
		trackedSearch(t, s, apple.Query{Country: "ZW", Term: term}, 1, page)
	}
	for i, size := range []int{2, 1} {
		if i == 0 {
			dueNow(t, s)
		} else {
			idleDue(t, s)
		}
		check(t, s.SyncAdsSession(ctx))
		if client.calls() != i+1 || client.asked[i].Country != "ZW" || len(client.asked[i].Terms) != size {
			t.Fatal("unexpected automatic request", client.asked)
		}
	}
	// The same watches remain visible and eligible for manual --watched.
	for _, country := range []string{"VE", "YE"} {
		if v := watchPopularity(t, s.pool, "notes", country); v.Score != nil {
			t.Fatal("invented a score", v)
		}
		terms, err := KeywordTargets(ctx, s.pool, country, sessionMaxAge, 100)
		check(t, err)
		if len(terms) != 1 || terms[0] != "notes" {
			t.Fatal("missing manual target", country, terms)
		}
		ticket, err := s.Ads.FetchKeywords(ctx, client, testAdsCookie, apple.KeywordQuery{App: 42, Country: country, Terms: terms})
		check(t, err)
		check(t, s.Ads.Finish(ctx, ticket.RunID))
		if v := watchPopularity(t, s.pool, "notes", country); v.Score == nil || *v.Score != 33 {
			t.Fatal("manual answer missing", v)
		}
	}
}

func TestAdsSessionRetrySameBatch(t *testing.T) {
	s, ctx := lookupSearchService(t), t.Context()
	s.Ads.SetSessionKey([]byte("fixture-key-0123456789abcdef0123456789"))
	check(t, s.Ads.SaveSession(ctx, 42, testAdsCookie))
	trackedSearch(t, s, apple.Query{Country: "BR", Locale: "pt-BR", Term: "galeria"}, 1, page)
	client := &sessionClient{answer: status(503, "")}
	s.AdsClient = client
	check(t, s.SyncAdsSession(ctx))
	assertSessionRetry(t, s, "http_503")
	client.answer = status(200, `{"status":"success","data":[]}`)
	dueNow(t, s)
	check(t, s.SyncAdsSession(ctx))
	assertSessionRetry(t, s, "no_answer")
	client.answer = keywordAnswer(32)
	dueNow(t, s)
	check(t, s.SyncAdsSession(ctx))
	if client.calls() != 3 || sessionState(t, s).LastError != "" {
		t.Fatal("same batch could not recover", client.calls())
	}
	assertDB(t, s.pool, `SELECT count(*)=3 AND count(DISTINCT request_key)=1 AND count(attempt_id)=3
		AND (SELECT count(*)=1 AND max(score)=32 FROM ads_keyword_popularity) FROM ads_runs`)
}

func TestAdsSessionRetryQuota(t *testing.T) {
	for _, seconds := range []int{60, 900} {
		t.Run(fmt.Sprint(seconds), func(t *testing.T) {
			s, ctx := lookupSearchService(t), t.Context()
			s.Ads.SetSessionKey([]byte("fixture-key-0123456789abcdef0123456789"))
			check(t, s.Ads.SaveSession(ctx, 42, testAdsCookie))
			client := &sessionClient{answer: func(apple.KeywordQuery) (apple.AdsResponse, error) {
				return apple.AdsResponse{Response: apple.Response{Status: 429, RetryAfter: time.Duration(seconds) * time.Second}}, nil
			}}
			next := func(context.Context, bool) ([]ads.SessionBatch, error) {
				return []ads.SessionBatch{{Country: "BR", Terms: []string{"galeria"}, Probe: true}}, nil
			}
			// A report has its own, longer wait.
			_, err := s.Ads.Fetch(ctx, adsFetcher(func() (apple.AdsResponse, error) {
				return apple.AdsResponse{Response: apple.Response{Status: 429, RetryAfter: time.Hour}}, nil
			}), 1, testAdsToken, adsQuery)
			check(t, err)
			check(t, s.Ads.SyncSession(ctx, client, next))
			for _, code := range []string{"http_429", "busy"} {
				if code == "busy" {
					dueNow(t, s)
					if err := s.Ads.SyncSession(ctx, client, next); err == nil || client.calls() != 1 {
						t.Fatal("did not honor keyword quota", err, client.calls())
					}
				}
				if seconds < 300 {
					assertSessionRetry(t, s, code)
				} else {
					assertDB(t, s.pool, `SELECT s.state='active' AND s.last_error=$1 AND s.next_at=r.resume_at
						AND s.next_at>now()+interval '14 minutes' FROM ads_session s JOIN ads_runs r ON r.id=s.last_run_id`, code)
				}
			}
		})
	}
}

func TestAdsSessionUpgradeRetry(t *testing.T) {
	for _, tc := range []struct {
		name, code    string
		before, after int
	}{
		{"error", "http_400", 360, 5},
		{"idle", "", 360, 0},
		{"claim", "http_400", 10, 10},
		{"quota", "http_429", 360, 30},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := databaseSeeded(t, func(db *pgxpool.Pool) {
				seedDiscoverySchema(t, db, "025_difficulty_score.sql")
				_, err := db.Exec(t.Context(), `
					INSERT INTO ads_runs(request_key,query,request_body) VALUES
						(decode(repeat('00',32),'hex'),'{"country":"BR","terms":["galeria"]}','{}');
					INSERT INTO http_attempts(ads_run_id,url) VALUES (1,'https://example.test');
					INSERT INTO http_responses(attempt_id,received_at,status,content_type,body_gzip,body_sha256,error_message)
						VALUES (1,now(),400,'application/json','x',decode(repeat('00',32),'hex'),'');
					UPDATE ads_runs SET state='failed',attempt_id=1;`)
				check(t, err)
				if tc.name == "quota" {
					_, err = db.Exec(t.Context(), `UPDATE ads_runs SET resume_at=(SELECT received_at FROM http_responses)+interval '30 minutes'`)
					check(t, err)
				}
				_, err = db.Exec(t.Context(), `INSERT INTO ads_session(id,app_id,cookie,state,saved_at,last_run_id,last_error,next_at)
					SELECT 1,42,'x','active',received_at-interval '1 hour',1,$1,received_at+make_interval(mins=>$2) FROM http_responses`, tc.code, tc.before)
				check(t, err)
			})
			if tc.name == "idle" {
				assertDB(t, p, `SELECT next_at<=clock_timestamp() AND probe_at=received_at+interval '6 hours'
					FROM ads_session CROSS JOIN http_responses`)
				return
			}
			assertDB(t, p, `SELECT next_at=received_at+make_interval(mins=>$1) AND last_error=$2 AND last_run_id=1
				FROM ads_session CROSS JOIN http_responses`, tc.after, tc.code)
		})
	}
}

func TestAdsSessionDiscoveryBacklogWhileProbesSleep(t *testing.T) {
	s, ctx := lookupSearchService(t), t.Context()
	s.Ads.SetSessionKey([]byte("fixture-key-0123456789abcdef0123456789"))
	check(t, s.Ads.SaveSession(ctx, 42, testAdsCookie))
	client := &sessionClient{answer: keywordAnswer(27)}
	s.AdsClient = client

	// No work yet. The next local check must not be six hours away.
	check(t, s.SyncAdsSession(ctx))
	if client.calls() != 0 || sessionState(t, s).NextAt.After(time.Now().Add(2*time.Minute)) {
		t.Fatal("empty check parked the worker")
	}
	_, err := s.pool.Exec(ctx, "UPDATE ads_session SET probe_at=now()+interval '6 hours'")
	check(t, err)
	_, err = s.pool.Exec(ctx, `INSERT INTO search_watches(term,country,language,result_limit,interval_seconds,active,keyword_key,locale)
		SELECT 'word'||i,'US','en_us',200,0,false,'word'||i,'en-US' FROM generate_series(1,205) i;
		INSERT INTO search_watch_sources SELECT id,'loop' FROM search_watches;
		INSERT INTO search_runs(watch_id,scheduled_at) SELECT id,now() FROM search_watches`)
	check(t, err)
	_, err = s.Start(ctx, apple.Query{Term: "word1", Country: "US", Locale: "es-MX"}, Options{})
	check(t, err)
	for i, want := range []int{100, 100, 5} {
		check(t, s.SyncAdsSession(ctx))
		if client.calls() != i {
			t.Fatal("new discovery bypassed batch pacing")
		}
		dueNow(t, s)
		check(t, s.SyncAdsSession(ctx))
		if client.calls() != i+1 || client.asked[i].Country != "US" || len(client.asked[i].Terms) != want {
			t.Fatal("unexpected batch", client.asked)
		}
	}
	dueNow(t, s)
	check(t, s.SyncAdsSession(ctx))
	if client.calls() != 3 {
		t.Fatal("probe or duplicate request")
	}
	assertDB(t, s.pool, `SELECT count(*)=205 AND count(DISTINCT keyword_key)=205 AND bool_and(score=27)
		AND (SELECT count(*)=206 AND bool_and(state='queued') FROM search_runs)
		AND (SELECT NOT enabled FROM loop_settings) FROM ads_keyword_popularity`)
}

func TestAdsSessionUpgradeFrom041(t *testing.T) {
	for _, tc := range []struct {
		name, code string
		delay      int
	}{
		{"idle", "", 360},
		{"near expiry", "", 5},
		{"claim", "", 10},
		{"batch", "", 1},
		{"retry", "http_503", 5},
		{"quota", "http_429", 30},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := databaseSeeded(t, func(db *pgxpool.Pool) {
				seedDiscoverySchema(t, db, "041_mcp_operations.sql")
				_, err := db.Exec(t.Context(), `INSERT INTO ads_session(id,app_id,cookie,state,saved_at,checked_at,next_at,last_error)
					VALUES(1,42,'x','active',now()-interval '1 hour',now(),now()+make_interval(mins=>$1),$2)`, tc.delay, tc.code)
				check(t, err)
				if tc.name == "near expiry" {
					_, err = db.Exec(t.Context(), `UPDATE ads_session SET saved_at=now()-interval '7 hours',
						checked_at=next_at-interval '6 hours'`)
					check(t, err)
				}
			})
			switch tc.name {
			case "idle":
				assertDB(t, p, `SELECT next_at=checked_at+interval '1 minute'
					AND probe_at=checked_at+interval '6 hours' FROM ads_session`)
			case "near expiry":
				// At most ten minutes remain. An older worker may own this deadline.
				assertDB(t, p, `SELECT next_at=checked_at+interval '6 hours' AND probe_at IS NULL FROM ads_session`)
			default:
				assertDB(t, p, `SELECT next_at=checked_at+make_interval(mins=>$1) AND probe_at IS NULL
					AND last_error=$2 FROM ads_session`, tc.delay, tc.code)
			}
		})
	}
}

func TestAdsSessionUnsupportedStorefrontDoesNotBackoffOrLoop(t *testing.T) {
	s, ctx := lookupSearchService(t), t.Context()
	s.Ads.SetSessionKey([]byte("fixture-key-0123456789abcdef0123456789"))
	check(t, s.Ads.SaveSession(ctx, 42, testAdsCookie))
	trackedSearch(t, s, apple.Query{Country: "AF", Term: "notes"}, 1, page)
	trackedSearch(t, s, apple.Query{Country: "US", Term: "notes"}, 1, page)
	client := &sessionClient{answer: func(q apple.KeywordQuery) (apple.AdsResponse, error) {
		if q.Country == "AF" {
			return status(400, `{"requestID":"fixture","status":"error","error":{"errors":[{"messageCode":"INVALID_STOREFRONT","message":"Storefront is not supported","field":"storefronts"}]}}`)(q)
		}
		return keywordAnswer(45)(q)
	}}
	s.AdsClient = client

	// AF runs first alphabetically (both have 1 term), returns unsupported_storefront 400.
	// Session must stay healthy with normal 1-minute spacing (not 5-minute retry backoff).
	check(t, s.SyncAdsSession(ctx))
	v := sessionState(t, s)
	if client.calls() != 1 || client.asked[0].Country != "AF" {
		t.Fatal("expected AF first", client.asked)
	}
	if v.State != "active" || v.Health != "active" || v.Failures != 0 || v.LastError != "" || v.NextAt == nil || v.NextAt.After(time.Now().Add(2*time.Minute)) {
		t.Fatal("unsupported storefront penalized session health or backoff", v)
	}

	// Next tick advances to US and succeeds.
	dueNow(t, s)
	check(t, s.SyncAdsSession(ctx))
	if client.calls() != 2 || client.asked[1].Country != "US" {
		t.Fatal("expected US next", client.asked)
	}

	// Subsequent automatic tick must NOT loop back to AF during sessionMaxAge.
	dueNow(t, s)
	check(t, s.SyncAdsSession(ctx))
	if client.calls() != 2 {
		t.Fatal("re-attempted unsupported storefront automatically", client.asked)
	}

	// Manual KeywordTargets for AF remains available.
	terms, err := KeywordTargets(ctx, s.pool, "AF", sessionMaxAge, 100)
	check(t, err)
	if len(terms) != 1 || terms[0] != "notes" {
		t.Fatal("manual target for AF was hidden", terms)
	}
}

func TestAdsSessionPrioritizesLargerUnrunBatches(t *testing.T) {
	s, ctx := lookupSearchService(t), t.Context()
	s.Ads.SetSessionKey([]byte("fixture-key-0123456789abcdef0123456789"))
	check(t, s.Ads.SaveSession(ctx, 42, testAdsCookie))
	trackedSearch(t, s, apple.Query{Country: "AE", Term: "notes"}, 1, page)
	for _, term := range []string{"pc gamepad", "wireless gamepad", "gyro controller"} {
		trackedSearch(t, s, apple.Query{Country: "US", Locale: "en-US", Term: term}, 1, page)
	}
	client := &sessionClient{answer: keywordAnswer(50)}
	s.AdsClient = client

	// Unrun US (3 terms) must run before unrun AE (1 term).
	check(t, s.SyncAdsSession(ctx))
	if client.calls() != 1 || client.asked[0].Country != "US" || len(client.asked[0].Terms) != 3 {
		t.Fatal("expected larger unrun batch US first", client.asked)
	}
	// Round-robin fairness still runs AE next.
	dueNow(t, s)
	check(t, s.SyncAdsSession(ctx))
	if client.calls() != 2 || client.asked[1].Country != "AE" {
		t.Fatal("expected AE second", client.asked)
	}
}
