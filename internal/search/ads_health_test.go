package search

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"findaso/internal/ads"
	"findaso/internal/apple"
	"github.com/jackc/pgx/v5/pgxpool"
)

func html503(q apple.KeywordQuery) (apple.AdsResponse, error) {
	return apple.AdsResponse{Response: apple.Response{Status: 503, ContentType: "Text/HTML; charset=utf-8", Body: []byte("<html>Unavailable</html>")}}, nil
}

func TestSessionHealthAndRecovery(t *testing.T) {
	s, ctx := lookupSearchService(t), t.Context()
	s.Ads.SetSessionKey([]byte("fixture-key-0123456789abcdef0123456789"))
	check(t, s.Ads.SaveSession(ctx, 42, testAdsCookie))
	client := &sessionClient{answer: html503}
	next := func(context.Context, bool) ([]ads.SessionBatch, error) {
		return []ads.SessionBatch{{Country: "US", Terms: []string{"notes"}}}, nil
	}
	for i, want := range []string{"retry", "suspected", "suspected", "retry", "active"} {
		if i == 3 {
			client.answer = status(503, "plain text")
		}
		if i == 4 {
			client.answer = keywordAnswer(5)
		}
		dueNow(t, s)
		check(t, s.Ads.SyncSession(ctx, client, next))
		v := sessionState(t, s)
		if v.Health != want || v.State != "active" || (i < 4 && v.Failures != i+1) || (i < 3 && v.HTML503s != i+1) || (i >= 3 && v.HTML503s != 0) {
			t.Fatal(i, v)
		}
		if i == 1 {
			assertSessionRetry(t, s, "http_503")
			dueNow(t, s)
			check(t, s.Ads.SyncSession(ctx, client, func(context.Context, bool) ([]ads.SessionBatch, error) { return nil, nil }))
			if sessionState(t, s).Health != "suspected" {
				t.Fatal("empty poll cleared warning")
			}
		}
	}
	v := sessionState(t, s)
	b, err := json.Marshal(v)
	check(t, err)
	if v.Failures != 0 || v.CheckedAt == nil || strings.Contains(string(b), "synthetic") || strings.Contains(string(b), "Unavailable") {
		t.Fatal("session health or redaction")
	}
	check(t, s.Ads.SaveSession(ctx, 42, testAdsCookie))
	if string(sessionState(t, s).History) != "[]" {
		t.Fatal("mixed two sessions")
	}
	assertDB(t, s.pool, "SELECT count(*)=5 FROM ads_runs WHERE session_saved_at IS NOT NULL")
}

func TestSessionIdleMeasurement(t *testing.T) {
	s, ctx := lookupSearchService(t), t.Context()
	s.Ads.SetSessionKey([]byte("fixture-key-0123456789abcdef0123456789"))
	check(t, s.Ads.SaveSession(ctx, 42, testAdsCookie))
	client := &sessionClient{answer: keywordAnswer(54)}
	var probe bool
	next := func(context.Context, bool) ([]ads.SessionBatch, error) {
		return []ads.SessionBatch{{Country: "US", Terms: []string{fmt.Sprintf("query %d", client.calls())}, Probe: probe}}, nil
	}
	age := func(minutes int) {
		_, err := s.pool.Exec(ctx, `UPDATE ads_session SET checked_at=now()-make_interval(mins=>$1),
			next_at=now(),probe_at=now()+interval '6 hours'`, minutes)
		check(t, err)
	}
	check(t, s.Ads.MeasureSession(ctx, true))
	check(t, s.Ads.SyncSession(ctx, client, next))
	probe = true
	age(9)
	check(t, s.Ads.SyncSession(ctx, client, next))
	if client.calls() != 1 {
		t.Fatal("early probe")
	}
	probe = false
	age(10)
	check(t, s.Ads.SyncSession(ctx, client, next))
	if client.calls() != 2 || sessionState(t, s).MeasurementMinutes != 10 {
		t.Fatal("ordinary work delayed or counted as probe")
	}
	probe = true
	age(45)
	check(t, s.Ads.SyncSession(ctx, client, next))
	if client.calls() != 3 || sessionState(t, s).MeasurementMinutes != 10 {
		t.Fatal("missed deadline treated as sample")
	}
	for i, m := range []int{10, 15, 20, 30, 60} {
		age(m)
		check(t, s.Ads.MeasureSession(ctx, true))
		if sessionState(t, s).MeasurementMinutes != m {
			t.Fatal(m)
		}
		check(t, s.Ads.SyncSession(ctx, client, next))
		if client.calls() != i+4 {
			t.Fatal(i)
		}
		assertDB(t, s.pool, `SELECT measurement_minutes=$1 AND session_probe FROM ads_runs ORDER BY id DESC LIMIT 1`, m)
	}
	v := sessionState(t, s)
	if v.MeasurementMinutes != 0 || strings.Count(string(v.History), "gap_seconds") != 6 {
		t.Fatal(string(v.History))
	}
	dueNow(t, s)
	check(t, s.Ads.SyncSession(ctx, client, next))
	if client.calls() != 8 {
		t.Fatal("completed experiment issued extra probe")
	}
	check(t, s.Ads.MeasureSession(ctx, true))
	age(10)
	client.answer = html503
	check(t, s.Ads.SyncSession(ctx, client, next))
	assertSessionRetry(t, s, "http_503")
	if sessionState(t, s).MeasurementMinutes != 0 {
		t.Fatal("continued after a failed sample")
	}
	dueNow(t, s)
	check(t, s.Ads.SyncSession(ctx, client, next))
	if sessionState(t, s).Health != "suspected" {
		t.Fatal("failed probe retry was parked")
	}
	check(t, s.Ads.MeasureSession(ctx, true))
	check(t, s.Ads.SaveSession(ctx, 42, testAdsCookie))
	v = sessionState(t, s)
	if v.MeasurementMinutes != 10 || v.Failures != 0 || v.CheckedAt != nil || string(v.History) != "[]" {
		t.Fatal(v)
	}
	age(10)
	check(t, s.Ads.SyncSession(ctx, client, func(ctx context.Context, probeDue bool) ([]ads.SessionBatch, error) {
		check(t, s.Ads.MeasureSession(ctx, false))
		return next(ctx, probeDue)
	}))
	if client.calls() != 10 || sessionState(t, s).NextAt.After(time.Now().Add(2*time.Minute)) {
		t.Fatal("stopped sample was admitted or claim stalled")
	}
}

func TestSessionUpgrade042(t *testing.T) {
	p := databaseSeeded(t, func(db *pgxpool.Pool) {
		seedDiscoverySchema(t, db, "042_ads_probe.sql")
		_, err := db.Exec(t.Context(), `INSERT INTO ads_session(id,app_id,cookie,state,next_at,probe_at)
			VALUES (1,42,'x','active',now()+interval '5 minutes',now()+interval '1 hour')`)
		check(t, err)
	})
	assertDB(t, p, `SELECT next_at>now()+interval '4 minutes' AND probe_at>now()+interval '59 minutes'
		AND failures=0 AND measurement_minutes=0 FROM ads_session`)
}

func TestSessionDelayedSampleAndLegacySave(t *testing.T) {
	s, ctx := lookupSearchService(t), t.Context()
	s.Ads.SetSessionKey([]byte("fixture-key-0123456789abcdef0123456789"))
	check(t, s.Ads.SaveSession(ctx, 42, testAdsCookie))
	check(t, s.Ads.MeasureSession(ctx, true))
	_, err := s.pool.Exec(ctx, `UPDATE ads_session SET checked_at=now()-interval '11 minutes 59.5 seconds'`)
	check(t, err)
	client := &sessionClient{answer: keywordAnswer(37)}
	check(t, s.Ads.SyncSession(ctx, client, func(context.Context, bool) ([]ads.SessionBatch, error) {
		time.Sleep(550 * time.Millisecond)
		return []ads.SessionBatch{{Country: "US", Terms: []string{"music"}, Probe: true}}, nil
	}))
	assertDB(t, s.pool, `SELECT measurement_minutes IS NULL AND session_probe FROM ads_runs`)
	if sessionState(t, s).MeasurementMinutes != 10 {
		t.Fatal("late sample advanced the test")
	}
	// Simulate an older worker replacing the saved session during rollback.
	_, err = s.pool.Exec(ctx, `UPDATE ads_session SET saved_at=clock_timestamp(),checked_at=NULL,last_error='',html_503s=2,failures=2`)
	check(t, err)
	v := sessionState(t, s)
	if v.MeasurementMinutes != 0 || v.Failures != 0 || v.Health != "active" || string(v.History) != "[]" {
		t.Fatal(v)
	}
	_, err = s.pool.Exec(ctx, `UPDATE ads_session SET last_error='http_429', health_run_id=last_run_id+1`)
	check(t, err)
	if v := sessionState(t, s); v.Health != "retry" || v.HTML503s != 0 || v.Failures != 0 {
		t.Fatal("stale 503 after a legacy response", v)
	}
	check(t, s.Ads.SaveSession(ctx, 42, testAdsCookie))
	if sessionState(t, s).MeasurementMinutes != 0 {
		t.Fatal("re-enabled legacy measurement")
	}
	dueNow(t, s)
	check(t, s.Ads.SyncSession(ctx, client, func(context.Context, bool) ([]ads.SessionBatch, error) { return nil, nil }))
	assertDB(t, s.pool, `SELECT failures=0 AND html_503s=0 AND measurement_minutes=0 FROM ads_session`)
}
