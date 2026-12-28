package search

import (
	"sync"
	"testing"
	"time"

	"findaso/internal/apple"
)

// Advance only the session clock, never the append-only responses.
func idleDue(t *testing.T, s *Service) {
	t.Helper()
	_, err := s.pool.Exec(t.Context(), `UPDATE ads_session SET next_at=now(),
		checked_at=now()-interval '10 minutes',probe_at=now()`)
	check(t, err)
}

func TestKeepaliveOldestFirst(t *testing.T) {
	s, ctx := lookupSearchService(t), t.Context()
	s.Ads.SetSessionKey([]byte("fixture-key-0123456789abcdef0123456789"))
	check(t, s.Ads.SaveSession(ctx, 42, testAdsCookie))
	c := &sessionClient{answer: keywordAnswer(38)}
	s.AdsClient = c
	// The watch insertion order, market order and observation order
	// disagree. Two locales for a keyword still represent just one score.
	for _, q := range []apple.Query{
		{Country: "BR", Term: "recente"}, {Country: "US", Term: "notes", Locale: "es-MX"},
		{Country: "US", Term: "notes", Locale: "en-US"}, {Country: "US", Term: "tools"},
		{Country: "BR", Term: "musica"},
	} {
		_, err := s.Start(ctx, q, Options{})
		check(t, err)
	}
	for _, q := range []apple.KeywordQuery{
		{App: 42, Country: "US", Terms: []string{"notes", "tools"}},
		{App: 42, Country: "BR", Terms: []string{"recente", "musica"}},
	} {
		ticket, err := s.Ads.FetchKeywords(ctx, keywordAnswer(31), testAdsCookie, q)
		check(t, err)
		check(t, s.Ads.Finish(ctx, ticket.RunID))
	}
	for i, want := range []string{"notes", "tools", "recente", "musica"} {
		if i > 0 {
			idleDue(t, s)
		}
		check(t, s.SyncAdsSession(ctx))
		if c.calls() != i+1 || len(c.asked[i].Terms) != 1 || c.asked[i].Terms[0] != want {
			t.Fatal("unexpected refresh order", i, c.asked)
		}
		v := watchPopularity(t, s.pool, want, c.asked[i].Country)
		if v.Score == nil || *v.Score != 38 {
			t.Fatal("refresh not visible", want)
		}
		assertDB(t, s.pool, `SELECT probe_at=checked_at+interval '10 minutes' AND last_error='' FROM ads_session`)
		dueNow(t, s)
		check(t, s.SyncAdsSession(ctx))
		if c.calls() != i+1 {
			t.Fatal("early refresh")
		}
	}
	// All the singletons are cached. The service must not send another
	// request or treat a cached response as a new session success.
	idleDue(t, s)
	before := sessionState(t, s)
	check(t, s.SyncAdsSession(ctx))
	after := sessionState(t, s)
	if c.calls() != 4 || *before.LastRunID != *after.LastRunID || !after.CheckedAt.Equal(*before.CheckedAt) {
		t.Fatal("cache counted as new work")
	}
	assertDB(t, s.pool, `SELECT count(*)=8 AND count(*) FILTER (WHERE score=31)=4 FROM ads_keyword_popularity`)
	assertDB(t, s.pool, `SELECT count(*)=4 AND bool_and(jsonb_array_length(query->'terms')=1) FROM ads_runs WHERE session_probe`)
}

func TestKeepalivePriorityLeaseAndLegacyDeadline(t *testing.T) {
	s, ctx := lookupSearchService(t), t.Context()
	s.Ads.SetSessionKey([]byte("fixture-key-0123456789abcdef0123456789"))
	check(t, s.Ads.SaveSession(ctx, 42, testAdsCookie))
	c := &sessionClient{answer: keywordAnswer(35)}
	s.AdsClient = c
	for _, term := range []string{"old", "second"} {
		_, err := s.Start(ctx, apple.Query{Country: "US", Term: term}, Options{})
		check(t, err)
	}
	check(t, s.SyncAdsSession(ctx))
	// Release 043 may have left its six-hour idle deadline in place.
	age := func(seconds int) {
		_, err := s.pool.Exec(ctx, `UPDATE ads_session SET checked_at=clock_timestamp()-make_interval(secs=>$1),
			probe_at=now()+interval '6 hours',next_at=now()`, seconds)
		check(t, err)
	}
	age(580)
	check(t, s.SyncAdsSession(ctx))
	if c.calls() != 1 || sessionState(t, s).NextAt.After(time.Now().Add(22*time.Second)) {
		t.Fatal("missed imminent refresh deadline")
	}
	age(605)
	for _, term := range []string{"new", "fresh"} {
		_, err := s.Start(ctx, apple.Query{Country: "GB", Term: term}, Options{})
		check(t, err)
	}
	check(t, s.SyncAdsSession(ctx))
	if c.calls() != 2 || c.asked[1].Country != "GB" || len(c.asked[1].Terms) != 2 {
		t.Fatal("probe preempted ordinary work", c.asked)
	}
	age(605)
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			if err := s.SyncAdsSession(ctx); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if c.calls() != 3 || len(c.asked[2].Terms) != 1 || c.asked[2].Terms[0] != "old" {
		t.Fatal("expected one global oldest term", c.asked)
	}
	idleDue(t, s)
	c.answer = html503
	check(t, s.SyncAdsSession(ctx))
	assertSessionRetry(t, s, "http_503")
	check(t, s.SyncAdsSession(ctx))
	if c.calls() != 4 {
		t.Fatal("retry launched during cooldown")
	}
	// A pre-upgrade error can coexist with a legacy future deadline.
	// Once the retry backoff ends that deadline must not park this session.
	age(905)
	c.answer = keywordAnswer(35)
	check(t, s.SyncAdsSession(ctx))
	if c.calls() != 5 || c.asked[4].Terms[0] != "second" || sessionState(t, s).Health != "active" {
		t.Fatal("failed retry", c.asked)
	}
}

func TestKeepaliveSkipsCachedSingletonWithinCountry(t *testing.T) {
	s, ctx := lookupSearchService(t), t.Context()
	s.Ads.SetSessionKey([]byte("fixture-key-0123456789abcdef0123456789"))
	check(t, s.Ads.SaveSession(ctx, 42, testAdsCookie))
	for _, term := range []string{"cached", "next", "later"} {
		_, err := s.Start(ctx, apple.Query{Country: "US", Term: term}, Options{})
		check(t, err)
	}
	for _, terms := range [][]string{{"cached"}, {"next", "later"}} {
		ticket, err := s.Ads.FetchKeywords(ctx, keywordAnswer(12), testAdsCookie, apple.KeywordQuery{App: 42, Country: "US", Terms: terms})
		check(t, err)
		check(t, s.Ads.Finish(ctx, ticket.RunID))
	}
	c := &sessionClient{answer: keywordAnswer(12)}
	s.AdsClient = c
	check(t, s.SyncAdsSession(ctx))
	if c.calls() != 1 || len(c.asked[0].Terms) != 1 || c.asked[0].Terms[0] != "next" {
		t.Fatal(c.asked)
	}
	assertDB(t, s.pool, `SELECT count(*)=2 AND count(DISTINCT run_id)=2 AND min(score)=12
		AND max(score)=12 FROM ads_keyword_popularity WHERE term='next'`)
	// An explicit idle experiment overrides the keepalive's 10 minute target.
	check(t, s.Ads.MeasureSession(ctx, true))
	_, err := s.pool.Exec(ctx, `UPDATE ads_session SET measurement_minutes=20`)
	check(t, err)
	idleDue(t, s)
	check(t, s.SyncAdsSession(ctx))
	if c.calls() != 1 {
		t.Fatal("keepalive interrupted the experiment")
	}
	check(t, s.Ads.MeasureSession(ctx, false))
	dueNow(t, s)
	check(t, s.SyncAdsSession(ctx))
	if c.calls() != 2 || c.asked[1].Terms[0] != "later" {
		t.Fatal("failed to resume after experiment", c.asked)
	}
}
