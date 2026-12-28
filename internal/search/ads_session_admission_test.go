package search

import (
	"bytes"
	"context"
	"testing"
	"time"

	"findaso/internal/ads"
	"findaso/internal/apple"
	"findaso/internal/archive"
)

func TestAdsSessionChangeAtAdmission(t *testing.T) {
	for _, tc := range []struct {
		name              string
		replace, admitted bool
	}{
		{"delete before admission", false, false},
		{"replace before admission", true, false},
		{"delete during request", false, true},
		{"replace during request", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, ctx := lookupSearchService(t), t.Context()
			s.Ads.SetSessionKey([]byte("fixture-key-0123456789abcdef0123456789"))
			check(t, s.Ads.SaveSession(ctx, 42, testAdsCookie))
			const replacement = "myacinfo=synthetic-replacement-for-test-only"
			change := func() {
				// A session lock held over the network would block this change.
				write, cancel := context.WithTimeout(ctx, 5*time.Second)
				defer cancel()
				if tc.replace {
					// Even another session for the same app supersedes the claim.
					check(t, s.Ads.SaveSession(write, 42, replacement))
				} else {
					check(t, s.Ads.DeleteSession(write))
				}
			}
			var body []byte
			client := &sessionClient{answer: func(q apple.KeywordQuery) (apple.AdsResponse, error) {
				if tc.admitted {
					assertDB(t, s.pool, `SELECT count(*)=1 FROM ads_runs r JOIN http_attempts a
						ON a.ads_run_id=r.id WHERE r.state='fetching'`)
					change()
				}
				r, err := keywordAnswer(33)(q)
				body = r.Body
				return r, err
			}}
			check(t, s.Ads.SyncSession(ctx, client, func(context.Context, bool) ([]ads.SessionBatch, error) {
				if !tc.admitted {
					change()
				}
				return []ads.SessionBatch{{Country: "BR", Terms: []string{"calma"}}}, nil
			}))
			if tc.replace {
				assertDB(t, s.pool, `SELECT state='active' AND app_id=42 AND checked_at IS NULL
					AND next_at<=clock_timestamp() AND last_error='' AND last_run_id IS NULL FROM ads_session`)
			} else if sessionState(t, s).State != "none" {
				t.Fatal("deleted session restored")
			}
			if !tc.admitted {
				if client.calls() != 0 {
					t.Fatal("used a superseded session")
				}
				assertDB(t, s.pool, `SELECT NOT EXISTS(SELECT FROM ads_runs)
					AND NOT EXISTS(SELECT FROM http_attempts WHERE ads_run_id IS NOT NULL)`)
			} else {
				if client.calls() != 1 {
					t.Fatal("expected one admitted request")
				}
				assertDB(t, s.pool, `SELECT count(*)=1 AND bool_and(r.state='done')
					FROM ads_runs r JOIN http_responses h ON h.attempt_id=r.attempt_id`)
				var attempt int64
				check(t, s.pool.QueryRow(ctx, "SELECT attempt_id FROM ads_runs").Scan(&attempt))
				rec, err := archive.Load(ctx, s.pool, attempt)
				check(t, err)
				if !bytes.Equal(rec.Body, body) {
					t.Fatal("lost the original response")
				}
			}
			if tc.replace {
				fresh := &sessionClient{answer: keywordAnswer(20)}
				check(t, s.Ads.SyncSession(ctx, fresh, func(context.Context, bool) ([]ads.SessionBatch, error) {
					return []ads.SessionBatch{{Country: "BR", Terms: []string{"mente"}}}, nil
				}))
				if fresh.calls() != 1 || fresh.cookies[0] != replacement {
					t.Fatal("the next request did not use the replacement session")
				}
			}
		})
	}
}
