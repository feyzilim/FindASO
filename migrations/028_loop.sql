-- Only source links and local progress. No River jobs or HTTP side effects.
CREATE TABLE loop_settings (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    enabled boolean NOT NULL DEFAULT false,
    updated_at timestamptz NOT NULL DEFAULT now()
);
INSERT INTO loop_settings DEFAULT VALUES;

CREATE TABLE loop_markets (
    country text NOT NULL, locale text NOT NULL,
    intake bigint NOT NULL DEFAULT 1 CHECK (intake > 0),
    PRIMARY KEY(country,locale),
    FOREIGN KEY(country,locale) REFERENCES apple_storefront_locales
);
INSERT INTO loop_markets(country,locale) SELECT country,locale FROM apple_storefront_locales;

-- The initial scan and the triggers share the same unique event keys.
-- Ceilings bound the historical scan, never the capture of live commits.
CREATE TABLE loop_backfill (
    kind text PRIMARY KEY CHECK (kind IN ('apps','subtitles','search')),
    after_id bigint NOT NULL DEFAULT 0,
    after_track bigint NOT NULL DEFAULT 0,
    ceiling bigint,
    done boolean NOT NULL DEFAULT false
);
INSERT INTO loop_backfill(kind) VALUES ('apps'),('subtitles'),('search');

CREATE TABLE catalog_loop_inputs (
    attempt_id bigint NOT NULL REFERENCES http_responses,
    track_id bigint NOT NULL,
    country text NOT NULL, locale text NOT NULL, generation bigint NOT NULL,
    observed_at timestamptz NOT NULL,
    kind text NOT NULL CHECK (kind IN ('app','subtitle','rank')),
    PRIMARY KEY(attempt_id,track_id,kind),
    FOREIGN KEY(country,locale) REFERENCES loop_markets
);
CREATE INDEX catalog_loop_dirty ON catalog_loop_inputs(country,locale,generation,track_id);
CREATE INDEX catalog_loop_latest ON catalog_loop_inputs(country,locale,track_id,kind,observed_at DESC,attempt_id DESC);

-- FOR SHARE is held to commit. A round boundary updates just one market row.
-- A producer either commits before that boundary or reads the new generation.
CREATE FUNCTION capture_loop_apps() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog,public AS $$
BEGIN
    INSERT INTO catalog_loop_inputs(attempt_id,track_id,country,locale,generation,observed_at,kind)
    SELECT n.attempt_id,n.track_id,n.country,n.locale,m.intake,n.received_at,'app'
    FROM inserted n JOIN loop_markets m USING(country,locale)
    WHERE n.version_id IS NOT NULL FOR SHARE OF m
    ON CONFLICT DO NOTHING;
    RETURN NULL;
END $$;
CREATE TRIGGER loop_apps AFTER INSERT ON app_observations
    REFERENCING NEW TABLE AS inserted FOR EACH STATEMENT EXECUTE FUNCTION capture_loop_apps();

CREATE FUNCTION capture_loop_subtitle() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog,public AS $$
BEGIN
    INSERT INTO catalog_loop_inputs(attempt_id,track_id,country,locale,generation,observed_at,kind)
    SELECT NEW.attempt_id,q.track_id,q.country,q.locale,m.intake,NEW.observed_at,'subtitle'
    FROM subtitle_requests q JOIN loop_markets m USING(country,locale)
    WHERE q.id=NEW.request_id FOR SHARE OF m
    ON CONFLICT DO NOTHING;
    RETURN NULL;
END $$;
CREATE TRIGGER loop_subtitle AFTER INSERT ON app_subtitles
    FOR EACH ROW EXECUTE FUNCTION capture_loop_subtitle();

-- Keep a failed physical attempt as historical input, never as evidence of
-- a zero. A successful reparse of that run can later add the valid row.
CREATE TABLE loop_search_inputs (
    run_id bigint NOT NULL REFERENCES search_runs,
    valid boolean NOT NULL,
    country text NOT NULL, locale text NOT NULL, generation bigint NOT NULL,
    term text NOT NULL, keyword_key text NOT NULL,
    attempt_id bigint NOT NULL REFERENCES http_attempts,
    observed_at timestamptz NOT NULL,
    result_count integer,
    blocked_until timestamptz,
    PRIMARY KEY(run_id,valid),
    FOREIGN KEY(country,locale) REFERENCES loop_markets,
    CHECK(valid=(result_count IS NOT NULL)),
    CHECK((blocked_until IS NOT NULL)=(result_count IS NOT DISTINCT FROM 0))
);
CREATE INDEX loop_search_generation ON loop_search_inputs(country,locale,generation,keyword_key,observed_at DESC,attempt_id DESC);
CREATE INDEX loop_search_latest ON loop_search_inputs(country,locale,keyword_key,valid DESC,observed_at DESC,attempt_id DESC);
CREATE INDEX loop_search_expiry ON loop_search_inputs(country,locale,blocked_until) WHERE result_count=0;

CREATE VIEW loop_search_events AS
SELECT r.id AS run_id, r.state='done' AS valid,w.country,w.locale,w.term,w.keyword_key,
    a.id AS attempt_id,coalesce(h.received_at,a.started_at) AS observed_at,r.result_count,
    CASE WHEN r.result_count=0 THEN h.received_at + interval '720 hours' END AS blocked_until
FROM search_runs r JOIN search_watches o ON o.id=r.watch_id
JOIN search_watches w ON w.id=coalesce(o.alias_of,o.id)
JOIN http_attempts a ON a.id=coalesce(r.attempt_id,
    (SELECT x.id FROM http_attempts x WHERE x.run_id=r.id ORDER BY x.id DESC LIMIT 1))
LEFT JOIN http_responses h ON h.attempt_id=a.id
WHERE r.state IN ('done','invalid','failed','cancelled') AND w.locale IS NOT NULL AND w.keyword_key IS NOT NULL
  AND (r.state<>'done' OR (h.status=200 AND h.error_message=''));

CREATE FUNCTION capture_loop_search() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog,public AS $$
BEGIN
    INSERT INTO loop_search_inputs
    SELECT e.run_id,e.valid,e.country,e.locale,m.intake,e.term,e.keyword_key,
           e.attempt_id,e.observed_at,e.result_count,e.blocked_until
    FROM loop_search_events e JOIN loop_markets m USING(country,locale)
    WHERE e.run_id=NEW.id FOR SHARE OF m
    ON CONFLICT DO NOTHING;
    RETURN NULL;
END $$;
CREATE TRIGGER loop_search AFTER INSERT OR UPDATE OF state ON search_runs
    FOR EACH ROW WHEN (NEW.state IN ('done','invalid','failed','cancelled'))
    EXECUTE FUNCTION capture_loop_search();

CREATE TABLE loop_rounds (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    country text NOT NULL, locale text NOT NULL, generation bigint NOT NULL,
    parser text NOT NULL DEFAULT 'loop-v1',
    phase text NOT NULL DEFAULT 'apps' CHECK(phase IN ('apps','history','generate','complete')),
    after_track bigint NOT NULL DEFAULT 0, after_key text NOT NULL DEFAULT '',
    cursor text NOT NULL DEFAULT '', depth integer NOT NULL DEFAULT 1,
    exhausted boolean NOT NULL DEFAULT false, rescan boolean NOT NULL DEFAULT false,
    revision bigint NOT NULL DEFAULT 0, inspected bigint NOT NULL DEFAULT 0,
    wait_reason text NOT NULL DEFAULT '',
    started_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    completed_at timestamptz,
    UNIQUE(country,locale,generation),
    FOREIGN KEY(country,locale) REFERENCES loop_markets,
    CHECK((phase='complete')=(completed_at IS NOT NULL))
);
CREATE UNIQUE INDEX loop_one_open ON loop_rounds(country,locale) WHERE completed_at IS NULL;

-- Copy only changed documents. The latest document up to this generation
-- preserves the old vocabulary and its support with no full-round copies.
CREATE TABLE loop_documents (
    country text NOT NULL, locale text NOT NULL, generation bigint NOT NULL,
    track_id bigint NOT NULL, attempt_id bigint NOT NULL REFERENCES http_responses,
    subtitle_id bigint REFERENCES app_subtitles,
    tokens jsonb NOT NULL,
    PRIMARY KEY(country,locale,track_id,generation),
    FOREIGN KEY(country,locale,generation) REFERENCES loop_rounds(country,locale,generation)
);
CREATE INDEX loop_documents_batch ON loop_documents(country,locale,generation,track_id);

CREATE TABLE loop_score_sources (
    round_id bigint REFERENCES loop_rounds,
    ads_run_id bigint REFERENCES ads_runs,
    PRIMARY KEY(round_id,ads_run_id)
);
CREATE TABLE loop_blocks (
    round_id bigint REFERENCES loop_rounds, keyword_key text NOT NULL,
    run_id bigint NOT NULL REFERENCES search_runs,
    blocked_until timestamptz NOT NULL,
    released_at timestamptz,
    PRIMARY KEY(round_id,keyword_key,run_id)
);
CREATE UNIQUE INDEX loop_current_block ON loop_blocks(round_id,keyword_key) WHERE released_at IS NULL;

CREATE TABLE loop_candidates (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    round_id bigint NOT NULL REFERENCES loop_rounds,
    keyword_key text NOT NULL, term text NOT NULL,
    depth integer NOT NULL CHECK(depth BETWEEN 0 AND 30),
    origin jsonb NOT NULL,
    historical boolean NOT NULL DEFAULT false,
    state text NOT NULL CHECK(state IN ('ready','shared','reused','zero','expired','failed','deferred')),
    owner text NOT NULL CHECK(owner IN ('loop','shared','archive')),
    run_id bigint REFERENCES search_runs, retry_at timestamptz,
    UNIQUE(round_id,keyword_key)
);
CREATE INDEX loop_candidates_page ON loop_candidates(round_id,id);
CREATE INDEX loop_pending ON loop_candidates(round_id,depth,id) WHERE state IN ('ready','shared');
CREATE INDEX loop_by_run ON loop_candidates(run_id) WHERE run_id IS NOT NULL;

