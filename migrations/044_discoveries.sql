-- One active intent. Market progress and search receipts outlive the UI row.
INSERT INTO loop_markets(country,locale) SELECT country,locale FROM apple_storefront_locales ON CONFLICT DO NOTHING;
CREATE TABLE discoveries (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 track_id bigint REFERENCES tracked_apps, country text, locale text,
 FOREIGN KEY(country,locale) REFERENCES loop_markets MATCH FULL,
 state text NOT NULL CHECK(state IN ('running','waiting','paused','history','deleted')),
 revision bigint NOT NULL DEFAULT 1, created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now(), ai_settings_at timestamptz,
 legacy jsonb, focus integer, CHECK (ai_settings_at IS NULL OR track_id IS NOT NULL)
);
CREATE UNIQUE INDEX discovery_single ON discoveries ((true)) WHERE state IN ('running','waiting');
CREATE TABLE discovery_actions (
 request_id uuid PRIMARY KEY, command jsonb NOT NULL, result jsonb NOT NULL
);
CREATE TABLE discovery_markets (
 discovery_id bigint NOT NULL REFERENCES discoveries, country text NOT NULL, locale text NOT NULL,
 turn bigint NOT NULL DEFAULT 1, ordinal integer NOT NULL, pass bigint NOT NULL DEFAULT 1, phase text NOT NULL DEFAULT 'ready',
 due_at timestamptz NOT NULL DEFAULT '-infinity', lookup_id bigint REFERENCES lookup_runs,
 subtitle_id bigint REFERENCES subtitle_requests, input_key text NOT NULL DEFAULT '',
 PRIMARY KEY(discovery_id,country,locale),
 UNIQUE(discovery_id,ordinal), FOREIGN KEY(country,locale) REFERENCES loop_markets
);
CREATE INDEX discovery_rotation ON discovery_markets(discovery_id,turn,ordinal);
CREATE TABLE discovery_hits (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY, discovery_id bigint NOT NULL REFERENCES discoveries,
 run_id bigint NOT NULL REFERENCES search_runs, country text NOT NULL, locale text NOT NULL, pass bigint NOT NULL,
 source text NOT NULL, words text[], fresh boolean NOT NULL, created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(discovery_id,run_id)
);
CREATE INDEX discovery_page ON discovery_hits(discovery_id,id DESC);
CREATE INDEX discovery_counts ON discovery_hits(discovery_id,country,locale,pass);
CREATE INDEX discovery_work ON discovery_hits(run_id);
-- Localized phrases may be shared. Evidence never crosses storefronts.
CREATE TABLE discovery_terms (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY, app bigint NOT NULL, locale text NOT NULL,
 keyword_key text NOT NULL, term text NOT NULL, words text[], source text NOT NULL,
 priority smallint NOT NULL, source_country text NOT NULL, origin bigint,
 UNIQUE(app,locale,keyword_key)
);
CREATE INDEX discovery_terms_order ON discovery_terms(app,locale,priority,id);
CREATE TABLE discovery_seen (
 discovery_id bigint NOT NULL, country text NOT NULL, locale text NOT NULL,
 term_id bigint NOT NULL REFERENCES discovery_terms, retry_at timestamptz, run_id bigint REFERENCES search_runs,
 PRIMARY KEY(discovery_id,country,locale,term_id),
 FOREIGN KEY(discovery_id,country,locale) REFERENCES discovery_markets
);
CREATE INDEX discovery_seen_run ON discovery_seen(run_id) WHERE run_id IS NOT NULL;
-- Arm the exact expiry after a fresh query completes. The latest valid
-- observation controls pruning, never a missing score or a transport error.
CREATE FUNCTION discovery_retry_zero() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog,public AS $$
BEGIN
 UPDATE discovery_seen SET retry_at=NEW.blocked_until WHERE run_id=NEW.run_id;
 RETURN NEW;
END $$;
CREATE TRIGGER discovery_zero AFTER INSERT ON loop_search_inputs
 FOR EACH ROW WHEN (NEW.valid AND NEW.result_count=0) EXECUTE FUNCTION discovery_retry_zero();
CREATE TABLE discovery_texts (
 app bigint NOT NULL, locale text NOT NULL, digest text NOT NULL, cursor text NOT NULL DEFAULT '',
 done boolean NOT NULL DEFAULT false, PRIMARY KEY(app,locale,digest)
);
CREATE TABLE discovery_generations (
 app bigint NOT NULL, locale text NOT NULL, digest text NOT NULL, model text NOT NULL,
 ai_id bigint NOT NULL REFERENCES discovery_ai_runs, discovery_id bigint NOT NULL REFERENCES discoveries, published boolean NOT NULL DEFAULT false,
 PRIMARY KEY(app,locale,digest,model)
);
CREATE INDEX discovery_ai_owner ON discovery_generations(ai_id);
-- Preserve plan state before 014 and 041 clear pending batches and approvals.
INSERT INTO discoveries(country,locale,state,legacy)
 SELECT target_country,target_locale,CASE WHEN enabled THEN 'running' ELSE 'paused' END,to_jsonb(s)
 FROM loop_settings s WHERE enabled OR target_country IS NOT NULL OR EXISTS(SELECT FROM loop_rounds);
INSERT INTO discoveries(track_id,country,locale,state,legacy)
 SELECT track_id,country,locale,CASE WHEN mode='once' THEN 'history' ELSE 'paused' END,to_jsonb(p)
 FROM app_discovery_plans p;
INSERT INTO discovery_hits(discovery_id,run_id,country,locale,pass,source,fresh)
 SELECT d.id,a.run_id,w.country,w.locale,0,a.reason,false FROM app_discovery_searches a
 JOIN search_runs r ON r.id=a.run_id JOIN search_watches w ON w.id=r.watch_id
 JOIN discoveries d ON d.track_id=a.track_id AND d.country=w.country AND d.locale=w.locale;
INSERT INTO discovery_hits(discovery_id,run_id,country,locale,pass,source,fresh)
 SELECT d.id,l.run_id,r.country,r.locale,0,'loop',false FROM loop_dispatches l
 JOIN loop_rounds r ON r.id=l.round_id JOIN discoveries d ON d.track_id IS NULL AND
 (d.country IS NULL OR (r.country,r.locale)=(d.country,d.locale)) ON CONFLICT DO NOTHING;
UPDATE app_discovery_plans SET mode='off',lookup_run_id=NULL,next_at=NULL,
 lookup_status=CASE WHEN lookup_status NOT IN ('pending','deferred') THEN lookup_status END WHERE mode<>'off';

CREATE VIEW discovery_order AS
 WITH c AS (SELECT country,row_number() OVER(ORDER BY array_position(
 ARRAY['US','GB','CN','JP','BR','RU','DE','IN','VN','FR'],country) NULLS LAST,country COLLATE "C")-1 AS n
 FROM apple_storefront_locales WHERE is_default)
 SELECT country,locale,row_number() OVER(ORDER BY n/10,is_default DESC,n,locale COLLATE "C")::int AS ordinal
 FROM apple_storefront_locales JOIN c USING(country);
INSERT INTO discovery_markets(discovery_id,country,locale,ordinal)
 SELECT d.id,m.country,m.locale,m.ordinal FROM discoveries d JOIN discovery_order m
 ON d.country IS NULL OR (d.country,d.locale)=(m.country,m.locale);

-- Match exclusive requests by stable run ID, even after River retries.
CREATE TABLE discovery_details (
 discovery_id bigint NOT NULL REFERENCES discoveries, kind text NOT NULL, request_id bigint NOT NULL,
 PRIMARY KEY(discovery_id,kind,request_id)
);
INSERT INTO discovery_details
 SELECT d.id,j.kind,coalesce(j.args->>'run_id',j.args->>'request_id')::bigint
 FROM loop_waiting w JOIN river_job j ON j.id=w.job_id JOIN discoveries d ON d.track_id IS NULL
 WHERE j.kind IN ('lookup_fetch','product_subtitle') AND (d.country IS NULL OR (w.country,w.locale)=(d.country,d.locale))
 ON CONFLICT DO NOTHING;
-- Legacy exclusive app jobs have priority 4. Manual and calendar joins
-- were promoted, so they remain independently runnable. Park before startup.
INSERT INTO discovery_details
 SELECT d.id,'lookup_fetch',r.id FROM discoveries d JOIN lookup_runs r ON r.id=(d.legacy->>'lookup_run_id')::bigint
 JOIN river_job j ON j.id=r.job_id AND j.priority=4 AND j.kind='lookup_fetch'
 WHERE d.track_id IS NOT NULL AND r.state='queued'
 AND EXISTS (SELECT FROM lookup_targets t WHERE t.run_id=r.id AND t.discovery_only)
 AND NOT EXISTS (SELECT FROM lookup_targets t WHERE t.run_id=r.id AND (t.active OR NOT t.discovery_only))
 ON CONFLICT DO NOTHING;
INSERT INTO loop_requests(lookup_id)
 SELECT request_id FROM discovery_details WHERE kind='lookup_fetch' ON CONFLICT DO NOTHING;
INSERT INTO loop_requests(search_id)
 SELECT h.run_id FROM discovery_hits h JOIN discoveries d ON d.id=h.discovery_id
 JOIN search_runs r ON r.id=h.run_id JOIN river_job j ON j.id=r.job_id AND j.priority=4 AND j.kind='search_fetch'
 JOIN search_watches w ON w.id=r.watch_id
 WHERE d.track_id IS NOT NULL AND r.state='queued' AND NOT r.auto_lookup AND NOT w.active
 AND NOT EXISTS(SELECT FROM search_receipts x WHERE x.run_id=r.id)
 AND NOT EXISTS(SELECT FROM search_watch_sources x WHERE x.watch_id=coalesce(w.alias_of,w.id) AND x.source='manual')
 ON CONFLICT DO NOTHING;
ALTER TABLE subtitle_requests DROP CONSTRAINT subtitle_requests_state_check,
 ADD CONSTRAINT subtitle_requests_state_check CHECK (state IN ('queued','processing','done','invalid','failed','cancelled'));
CREATE INDEX discovery_detail_owners ON discovery_details(kind,request_id);
CREATE VIEW discovery_permitted AS
 SELECT w.* FROM loop_waiting w JOIN loop_active_markets USING(country,locale)
 JOIN river_job j ON j.id=w.job_id
 LEFT JOIN discoveries d ON d.state IN ('running','waiting')
 WHERE (d.id IS NULL AND NOT EXISTS(SELECT FROM discoveries)) OR
 (j.kind='search_fetch' AND EXISTS (SELECT FROM discovery_hits h WHERE h.discovery_id=d.id
    AND h.run_id=(j.args->>'run_id')::bigint))
 OR (j.kind<>'search_fetch' AND EXISTS(
   SELECT FROM discovery_details o WHERE o.discovery_id=d.id AND o.kind=j.kind AND
    o.request_id=coalesce(j.args->>'run_id',j.args->>'request_id')::bigint
   AND (d.track_id IS NULL OR j.kind<>'lookup_fetch' OR EXISTS(
     SELECT FROM lookup_runs r WHERE r.id=o.request_id AND d.track_id=ANY(r.ids)))));
CREATE OR REPLACE VIEW loop_active_waiting AS SELECT * FROM discovery_permitted;
UPDATE river_job SET state='pending' WHERE state IN ('available','scheduled','retryable')
 AND id IN (SELECT job_id FROM loop_waiting EXCEPT SELECT job_id FROM loop_active_waiting);
CREATE FUNCTION pause_removed_discovery() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog,public AS $$
BEGIN
 PERFORM singleton FROM loop_settings FOR UPDATE;
 UPDATE discoveries SET state='paused',revision=revision+1,updated_at=clock_timestamp()
 WHERE track_id=NEW.track_id AND state IN ('running','waiting');
 IF FOUND THEN UPDATE loop_settings SET enabled=false,updated_at=clock_timestamp(); END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER pause_removed_discovery AFTER UPDATE OF active ON tracked_apps
 FOR EACH ROW WHEN (OLD.active AND NOT NEW.active) EXECUTE FUNCTION pause_removed_discovery();
