// Package migrations runs immutable, numbered SQL files in filename order.
package migrations

import (
	"context"
	"crypto/sha256"
	"embed"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"
)

//go:embed *.sql
var files embed.FS

func Apply(ctx context.Context, pool *pgxpool.Pool, initialPassword string) error {
	if initialPassword == "" {
		return errors.New("missing initial app password")
	}
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(651239901)"); err != nil {
			return err
		}
		m, err := rivermigrate.New(riverpgxv5.New(pool), nil)
		if err != nil {
			return err
		}
		// River commits each version separately. New enum values must be
		// committed before the next version can reference them in PostgreSQL.
		if _, err = m.Migrate(ctx, rivermigrate.DirectionUp, nil); err != nil {
			return fmt.Errorf("river schema: %w", err)
		}
		if _, err = tx.Exec(ctx, `CREATE TABLE IF NOT EXISTS openaso_migrations (
            filename text PRIMARY KEY, checksum text NOT NULL, applied_at timestamptz DEFAULT now())`); err != nil {
			return err
		}
		entries, err := files.ReadDir(".")
		if err != nil {
			return err
		}
		for _, entry := range entries {
			name := entry.Name()
			content, err := files.ReadFile(name)
			if err != nil {
				return err
			}
			sum := fmt.Sprintf("%x", sha256.Sum256(content))
			var previous string
			err = tx.QueryRow(ctx, "SELECT checksum FROM openaso_migrations WHERE filename=$1", name).Scan(&previous)
			if err == nil {
				if previous != sum {
					return fmt.Errorf("migration changed after installation: %s", name)
				}
				continue
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			if _, err = tx.Exec(ctx, string(content)); err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
			if name == "015_lowercase_keywords.sql" {
				if err = lowercaseKeywords(ctx, tx); err != nil {
					return fmt.Errorf("lowercase keywords: %w", err)
				}
			}
			if name == "003_localization.sql" {
				if err = installLocales(ctx, tx); err != nil {
					return fmt.Errorf("install Apple storefronts: %w", err)
				}
			}
			if _, err = tx.Exec(ctx, "INSERT INTO openaso_migrations (filename,checksum) VALUES ($1,$2)", name, sum); err != nil {
				return err
			}
		}
		// A database may already exist after an interrupted first boot. Create the
		// login and its grants atomically, never changing an existing password.
		// Bind the secret as a transaction-local parameter, not part of the SQL text.
		if _, err = tx.Exec(ctx, "SELECT set_config('openaso.initial_password', $1, true)", initialPassword); err != nil {
			return err
		}
		// Only the migration role owns the schema. Workers cannot mutate archived responses or ranked rows.
		_, err = tx.Exec(ctx, `
        DO $role$
        BEGIN
            IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname='openaso') THEN
                EXECUTE format('CREATE ROLE openaso LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE PASSWORD %L',
                               current_setting('openaso.initial_password'));
            END IF;
        END $role$;
        REVOKE CREATE ON SCHEMA public FROM PUBLIC;
        GRANT USAGE ON SCHEMA public TO openaso;
        GRANT SELECT (filename) ON openaso_migrations TO openaso;
        GRANT SELECT, INSERT, UPDATE ON discovery_seen, discoveries, discovery_markets, discovery_texts, discovery_terms TO openaso;
        GRANT SELECT, INSERT, UPDATE(request_id) ON discovery_details TO openaso;
        GRANT SELECT, INSERT ON discovery_hits, discovery_actions TO openaso;
        GRANT SELECT, INSERT, UPDATE(discovery_id,published) ON discovery_generations TO openaso;
        GRANT SELECT ON discovery_order, discovery_permitted TO openaso;
        GRANT SELECT, INSERT, UPDATE(planned_at,planning) ON mcp_operations TO openaso;
        GRANT SELECT, INSERT ON mcp_operation_items TO openaso;
        GRANT SELECT, INSERT ON search_watch_sources, loop_dispatches, search_receipts TO openaso;
        GRANT SELECT, INSERT, UPDATE(shared_at) ON loop_requests TO openaso;
        GRANT SELECT, INSERT, UPDATE(indexed_at,released_at,needs_check) ON loop_detail_events TO openaso;
        GRANT SELECT, INSERT, UPDATE ON loop_detail_tasks TO openaso;
        GRANT SELECT, INSERT, UPDATE(source_id,lookup_attempt,description_id,subtitle_id,ready_at,word_keys,word_refs) ON loop_ready_sources TO openaso;
        GRANT SELECT, UPDATE(last_slot,last_detail,search_slot,lookup_slot,page_slot) ON loop_turns TO openaso;
        GRANT SELECT ON loop_kind_order, loop_order, loop_fetch_jobs, loop_waiting, loop_active_markets, loop_active_waiting TO openaso;
        GRANT SELECT, UPDATE(enabled,updated_at,target_country,target_locale) ON loop_settings TO openaso;
        GRANT SELECT, UPDATE(intake) ON loop_markets TO openaso;
        GRANT SELECT, UPDATE(revision) ON loop_word_revisions TO openaso;
        GRANT SELECT, UPDATE(after_id,after_track,ceiling,done) ON loop_backfill TO openaso;
        GRANT SELECT ON loop_search_events TO openaso;
        GRANT SELECT, INSERT ON catalog_loop_inputs, loop_search_inputs, loop_documents, loop_score_sources TO openaso;
        GRANT SELECT, INSERT, UPDATE(phase,after_track,after_key,cursor,depth,exhausted,rescan,revision,inspected,wait_reason,updated_at,completed_at) ON loop_rounds TO openaso;
        GRANT SELECT, INSERT, UPDATE(released_at) ON loop_blocks TO openaso;
        GRANT SELECT, INSERT, UPDATE(depth,origin,state,owner,run_id,retry_at) ON loop_candidates TO openaso;
        GRANT SELECT, INSERT ON search_difficulty, difficulty_samples, search_subtitles, app_subtitles TO openaso;
        GRANT SELECT, INSERT, UPDATE, DELETE ON difficulty_pending TO openaso;
        GRANT SELECT, INSERT, UPDATE (state, attempt_id, retry_at, job_id) ON subtitle_requests TO openaso;
        GRANT SELECT, INSERT, UPDATE (state,reuse_until,results) ON app_finder_requests TO openaso;
        GRANT SELECT, INSERT ON http_attempts, http_responses, search_results, app_versions, app_observations TO openaso;
        GRANT SELECT, INSERT, UPDATE ON search_watches, search_runs, lookup_targets, lookup_runs TO openaso;
        GRANT SELECT, INSERT (track_id), UPDATE (active, updated_at) ON tracked_apps TO openaso;
        GRANT SELECT, INSERT, UPDATE (state, attempt_id, rate_limit, remaining, reset_seconds,
            resume_at, row_count, total_count, error_message) ON ads_runs TO openaso;
        GRANT SELECT, INSERT ON ads_popularity, ads_keyword_popularity, astro_imports, astro_popularity TO openaso;
        GRANT SELECT, INSERT, UPDATE, DELETE ON ads_session, openrouter_settings TO openaso;
        GRANT SELECT, INSERT, UPDATE (state,started_at,received_at,http_status,response_body,error_code,terms)
            ON discovery_ai_runs TO openaso;
        GRANT SELECT, INSERT, UPDATE ON discovery_plans TO openaso;
        GRANT SELECT, INSERT ON discovery_searches TO openaso;
        GRANT SELECT, INSERT, UPDATE ON app_discovery_plans TO openaso;
        GRANT SELECT, INSERT ON app_discovery_searches, keyword_candidate_sources TO openaso;
        GRANT SELECT, INSERT, UPDATE (term,discovery_score,current_sources,run_id) ON keyword_candidates TO openaso;
        GRANT SELECT ON apple_storefront_locales TO openaso;
        GRANT SELECT, UPDATE ON apple_budget TO openaso;
        GRANT USAGE ON ALL SEQUENCES IN SCHEMA public TO openaso;
        DO $grant$
        DECLARE t record;
        BEGIN
            FOR t IN SELECT tablename FROM pg_tables WHERE schemaname='public' AND starts_with(tablename,'river_') AND tablename <> 'river_migration'
            LOOP
                EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON TABLE public.%I TO openaso', t.tablename);
            END LOOP;
        END $grant$;`)
		return err
	})
}
