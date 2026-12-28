-- One durable notification per archived response. Only positive searches
-- create a group. Expanding their ranks is local, bounded scheduler work.
CREATE TABLE loop_detail_events (
    attempt_id bigint PRIMARY KEY REFERENCES http_responses,
    run_id bigint UNIQUE REFERENCES search_runs,
    country text NOT NULL, locale text NOT NULL,
    indexed_at timestamptz, released_at timestamptz,
    needs_check boolean NOT NULL DEFAULT false,
    FOREIGN KEY(country,locale) REFERENCES loop_markets
);
CREATE INDEX loop_unindexed ON loop_detail_events(attempt_id) WHERE indexed_at IS NULL;
CREATE INDEX loop_check_group ON loop_detail_events(attempt_id) WHERE needs_check;
CREATE INDEX loop_wait_group ON loop_detail_events(country,locale,run_id) WHERE released_at IS NULL AND run_id IS NOT NULL;

CREATE FUNCTION loop_detail_search() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog,public AS $$
BEGIN
    INSERT INTO loop_detail_events(attempt_id,run_id,country,locale)
    SELECT attempt_id,run_id,country,locale FROM incoming WHERE valid AND result_count>0
    ON CONFLICT DO NOTHING;
    RETURN NULL;
END $$;
CREATE TRIGGER loop_detail_search AFTER INSERT ON loop_search_inputs
    REFERENCING NEW TABLE AS incoming FOR EACH STATEMENT EXECUTE FUNCTION loop_detail_search();

CREATE FUNCTION loop_detail_catalog() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog,public AS $$
BEGIN
    INSERT INTO loop_detail_events(attempt_id,country,locale)
    SELECT DISTINCT i.attempt_id,i.country,i.locale FROM incoming i JOIN http_attempts a ON a.id=i.attempt_id
    WHERE a.lookup_run_id IS NOT NULL OR a.subtitle_id IS NOT NULL
    ON CONFLICT DO NOTHING;
    RETURN NULL;
END $$;
CREATE TRIGGER loop_detail_catalog AFTER INSERT ON catalog_loop_inputs
    REFERENCING NEW TABLE AS incoming FOR EACH STATEMENT EXECUTE FUNCTION loop_detail_catalog();

INSERT INTO loop_detail_events(attempt_id,run_id,country,locale)
SELECT attempt_id,run_id,country,locale FROM loop_search_inputs WHERE valid AND result_count>0;
INSERT INTO loop_detail_events(attempt_id,country,locale)
SELECT DISTINCT i.attempt_id,i.country,i.locale FROM http_attempts a
JOIN catalog_loop_inputs i ON i.attempt_id=a.id
WHERE a.lookup_run_id IS NOT NULL OR a.subtitle_id IS NOT NULL;

-- One current check per localized app, regardless of how many searches need it.
-- Actual measurements and prior versions stay in their original archives.
CREATE TABLE loop_detail_tasks (
    country text NOT NULL, locale text NOT NULL, track_id bigint NOT NULL,
    priority boolean NOT NULL, eligible boolean NOT NULL, published boolean NOT NULL DEFAULT false,
    phase text NOT NULL DEFAULT 'inspect' CHECK(phase IN ('inspect','lookup','lookup_wait','subtitle','subtitle_wait','done')),
    since timestamptz NOT NULL DEFAULT clock_timestamp(), due_at timestamptz NOT NULL DEFAULT now(),
    identity_since timestamptz, identity_start bigint REFERENCES http_responses, source_id bigint REFERENCES http_responses, lookup_id bigint REFERENCES lookup_runs,
    lookup_attempt bigint REFERENCES http_responses, description_id bigint REFERENCES http_responses, subtitle_id bigint REFERENCES subtitle_requests,
    lookup_missing boolean NOT NULL DEFAULT false, subtitle_missing boolean NOT NULL DEFAULT false,
    PRIMARY KEY(country,locale,track_id), FOREIGN KEY(country,locale) REFERENCES loop_markets
);
CREATE INDEX loop_pick_source ON catalog_loop_inputs(country,locale,track_id,observed_at DESC,attempt_id DESC) WHERE kind IN ('app','rank');
CREATE INDEX loop_check_app ON loop_detail_tasks(priority DESC,since,track_id) WHERE phase='inspect';
CREATE INDEX loop_wait_lookup ON loop_detail_tasks(lookup_id) WHERE phase='lookup_wait';
CREATE INDEX loop_wait_subtitle ON loop_detail_tasks(subtitle_id) WHERE phase='subtitle_wait';
CREATE INDEX loop_need_request ON loop_detail_tasks(country,locale,priority DESC,due_at,since,track_id)
    WHERE phase IN ('lookup','subtitle');
CREATE INDEX loop_publish ON loop_detail_tasks(country,locale,track_id) WHERE phase='done' AND eligible AND NOT published;
CREATE INDEX loop_detail_pending ON loop_detail_tasks(country,locale,priority,since) WHERE phase<>'done';

-- Pin the exact observations that passed the group barrier. Intake changes
-- under the same market lock as the original source journal.
CREATE TABLE loop_ready_sources (
    country text NOT NULL, locale text NOT NULL, generation bigint NOT NULL, track_id bigint NOT NULL,
    source_id bigint NOT NULL REFERENCES http_responses, lookup_attempt bigint REFERENCES http_responses, description_id bigint REFERENCES http_responses,
    subtitle_id bigint REFERENCES app_subtitles, ready_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY(country,locale,generation,track_id), FOREIGN KEY(country,locale) REFERENCES loop_markets
);
ALTER TABLE loop_rounds ADD COLUMN detailed boolean NOT NULL DEFAULT false;
ALTER TABLE loop_turns ADD COLUMN last_detail boolean NOT NULL DEFAULT false;
