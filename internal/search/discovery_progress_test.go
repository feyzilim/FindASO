package search

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Both the HTTP routes and the discover command return this exact plan list.
func assertDiscoveryProgress(t *testing.T, s *Service, reason, notice string) {
	t.Helper()
	var out bytes.Buffer
	check(t, s.DiscoveryList(t.Context(), 91, &out))
	var rows []struct {
		Reason string `json:"progress_reason"`
		Notice string `json:"ai_notice"`
	}
	check(t, json.Unmarshal(out.Bytes(), &rows))
	if len(rows) != 1 || rows[0].Reason != reason || rows[0].Notice != notice {
		t.Fatalf("want %q / %q, got %s", reason, notice, out.String())
	}
}

func TestDiscoveryProgressSettingsChange(t *testing.T) {
	for _, action := range []string{"model", "delete", "changed_then_failed"} {
		t.Run(action, func(t *testing.T) {
			ctx := t.Context()
			s, d := aiFixture(t)
			check(t, s.ConfigureDiscoveryAI(ctx, "once", d, true))
			assertDiscoveryProgress(t, s, "scheduled", "")
			check(t, s.scheduleDiscovery(ctx))
			assertDiscoveryProgress(t, s, "lookup_pending", "")
			check(t, s.scheduleDiscovery(ctx))
			assertDiscoveryProgress(t, s, "ai_pending", "")
			check(t, s.SaveAI(ctx, "fixture/model", ""))
			assertDiscoveryProgress(t, s, "ai_pending", "")
			if action == "delete" {
				check(t, s.DeleteAI(ctx))
			} else {
				check(t, s.SaveAI(ctx, "fixture/second", ""))
			}
			s.aiClient.Transport = aiTransport(func(*http.Request) (*http.Response, error) {
				t.Fatal("attempted to use superseded settings")
				return nil, nil
			})
			check(t, s.fetchAI(ctx, 1))
			assertDiscoveryProgress(t, s, "ai_settings_changed", "settings_changed")

			// Keep the notice through a restart and the rest of the round.
			s, err := New(s.pool, testApple{})
			check(t, err)
			s.SetAIKey([]byte(strings.Repeat("x", 32)))
			tick := func() {
				t.Helper()
				_, err := s.pool.Exec(ctx, "UPDATE app_discovery_plans SET next_at=now() WHERE mode<>'off'")
				check(t, err)
				check(t, s.scheduleDiscovery(ctx))
			}
			assertDiscoveryProgress(t, s, "ai_settings_changed", "settings_changed")
			tick()
			if action == "changed_then_failed" {
				assertDiscoveryProgress(t, s, "ai_pending", "settings_changed")
				s.aiClient.Transport = aiTransport(func(*http.Request) (*http.Response, error) {
					return &http.Response{StatusCode: 429, Body: io.NopCloser(strings.NewReader("busy"))}, nil
				})
				check(t, s.fetchAI(ctx, 2))
				tick()
				assertDiscoveryProgress(t, s, "planned", "settings_changed_fallback")
			} else if action == "model" {
				assertDiscoveryProgress(t, s, "ai_pending", "settings_changed")
				s.aiClient.Transport = aiTransport(func(*http.Request) (*http.Response, error) {
					return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"choices":[{"finish_reason":"stop","message":{"content":"{\"keywords\":[]}"}}]}`))}, nil
				})
				check(t, s.fetchAI(ctx, 2))
				check(t, s.parseAI(ctx, 2))
				tick()
				assertDiscoveryProgress(t, s, "no_candidates", "settings_changed")
			} else {
				assertDiscoveryProgress(t, s, "planned", "settings_changed")
			}
			check(t, s.ConfigureDiscovery(ctx, "once", d))
			assertDiscoveryProgress(t, s, "scheduled", "")
		})
	}
}

func TestUpgradeDiscoveryProgress(t *testing.T) {
	ctx := t.Context()
	p := databaseSeeded(t, func(db *pgxpool.Pool) {
		seedDiscoverySchema(t, db, "036_discovery_lookup.sql")
		_, err := db.Exec(ctx, `INSERT INTO apple_storefront_locales VALUES ('US','USA','United States','en-US',true,'en_us',current_date);
			INSERT INTO tracked_apps(track_id) VALUES (91),(92);
			INSERT INTO app_discovery_plans(track_id,country,locale,requested_locale,mode,keyword_limit,next_at,lookup_status,last_search_count)
			VALUES (91,'US','en-US','','once',1,now()+interval '20 minutes','deferred',NULL),
			       (92,'US','en-US','','off',1,NULL,NULL,0)`)
		check(t, err)
	})
	assertDB(t, p, "SELECT legacy->>'progress_reason'='lookup_deferred' AND state='history' FROM discoveries WHERE track_id=91")
	assertDB(t, p, "SELECT progress_reason IS NULL AND ai_notice IS NULL FROM app_discovery_plans WHERE track_id=92")
}

func TestDiscoveryProgressOldWriter(t *testing.T) {
	ctx := t.Context()
	s, d := aiFixture(t)
	check(t, s.ConfigureDiscovery(ctx, "once", d))
	assertDiscoveryProgress(t, s, "scheduled", "")
	write036 := func(q string) {
		t.Helper()
		_, err := s.pool.Exec(ctx, "UPDATE app_discovery_plans SET "+q+" WHERE track_id=91")
		check(t, err)
	}
	// 036 updates existing columns only. A stale 039 explanation must not
	// outlive completion, a restart or a change to the Lookup state.
	write036("mode='off',last_planned_at=clock_timestamp(),last_search_count=0,missing_title=false,lookup_status='done',next_at=NULL")
	assertDiscoveryProgress(t, s, "", "")
	write036("mode='once',next_at=now(),lookup_status=NULL,missing_title=NULL")
	assertDiscoveryProgress(t, s, "scheduled", "")
	write036("lookup_status='deferred',next_at=now()+interval '1 hour'")
	assertDiscoveryProgress(t, s, "lookup_deferred", "")
	write036("mode='off',next_at=NULL")
	assertDiscoveryProgress(t, s, "stopped", "")
	write036("mode='daily',next_at=now(),lookup_status=NULL,missing_title=NULL")
	assertDiscoveryProgress(t, s, "scheduled", "")
}

func TestDiscoveryProgressLegacyInsert(t *testing.T) {
	s, _ := aiFixture(t)
	_, err := s.pool.Exec(t.Context(), `INSERT INTO app_discovery_plans(track_id,country,locale,mode,keyword_limit,next_at,requested_locale,use_ai)
 VALUES (91,'BR','pt-BR','once',10,now(),'pt-BR',false)`)
	check(t, err)
	assertDiscoveryProgress(t, s, "scheduled", "")
}
