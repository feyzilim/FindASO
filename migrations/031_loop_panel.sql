-- Each source can request a watch independently, even on a cache hit.
-- Neither a hidden row nor a completed historical run proves a manual request.
CREATE TABLE search_watch_sources (
    watch_id bigint NOT NULL REFERENCES search_watches,
    source text NOT NULL CHECK(source IN ('manual','app','loop')),
    PRIMARY KEY(watch_id,source)
);
CREATE INDEX watch_source_filter ON search_watch_sources(source,watch_id DESC);
INSERT INTO search_watch_sources
SELECT DISTINCT coalesce(w.alias_of,w.id),'manual' FROM search_watches w
WHERE w.interval_seconds>0 OR w.auto_lookup OR EXISTS (
    SELECT FROM search_runs r WHERE r.watch_id=w.id AND (r.retry_of IS NOT NULL OR r.auto_lookup)
);
INSERT INTO search_watch_sources
SELECT DISTINCT coalesce(w.alias_of,w.id),'app' FROM app_discovery_searches d
JOIN search_runs r ON r.id=d.run_id JOIN search_watches w ON w.id=r.watch_id;
INSERT INTO search_watch_sources
SELECT DISTINCT coalesce(w.alias_of,w.id),'loop' FROM loop_requests o
JOIN search_runs r ON r.id=o.search_id JOIN search_watches w ON w.id=r.watch_id;
-- A real generated term may have been satisfied by a manual result.
-- Exclude imported history (depth=0) and offline preparation rounds.
INSERT INTO search_watch_sources
SELECT DISTINCT coalesce(w.alias_of,w.id),'loop' FROM loop_candidates c
JOIN loop_rounds b ON b.id=c.round_id AND b.detailed
JOIN search_runs r ON r.id=c.run_id JOIN search_watches w ON w.id=r.watch_id
WHERE c.depth>0 AND c.state IN ('shared','reused','zero')
ON CONFLICT DO NOTHING;

-- Reconciliation can replace a shared run with an archived one. Remember
-- the original demand before that happens. A retry is still one keyword.
CREATE TABLE loop_dispatches (
    round_id bigint NOT NULL REFERENCES loop_rounds,
    run_id bigint NOT NULL REFERENCES search_runs,
    PRIMARY KEY(round_id,run_id)
);
INSERT INTO loop_dispatches
SELECT DISTINCT c.round_id,c.run_id FROM loop_candidates c
JOIN loop_requests o ON o.search_id=c.run_id JOIN loop_rounds r ON r.id=c.round_id
JOIN search_runs s ON s.id=c.run_id WHERE c.depth>0 AND s.scheduled_at>=r.started_at;

CREATE FUNCTION remember_loop_dispatch() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog,public AS $$
BEGIN
    IF (SELECT enabled FROM loop_settings) THEN
        IF NEW.state='shared' THEN
            INSERT INTO loop_dispatches VALUES(NEW.round_id,NEW.run_id) ON CONFLICT DO NOTHING;
        END IF;
        INSERT INTO search_watch_sources
        SELECT coalesce(w.alias_of,w.id),'loop' FROM search_runs r JOIN search_watches w ON w.id=r.watch_id
        WHERE r.id=NEW.run_id ON CONFLICT DO NOTHING;
    END IF;
    RETURN NULL;
END $$;
CREATE TRIGGER loop_dispatch AFTER INSERT OR UPDATE OF state,run_id,depth ON loop_candidates
    FOR EACH ROW WHEN (NEW.state IN ('shared','reused','zero') AND NEW.run_id IS NOT NULL AND NEW.depth>0)
    EXECUTE FUNCTION remember_loop_dispatch();

-- Tokenize once as details become ready. The UI only reads compact word
-- keys for the current intake, never re-parses descriptions on polling.
-- Bind keys to immutable title, description and subtitle references. A
-- previous binary may replace any of them without updating the cache.
ALTER TABLE loop_detail_tasks ADD COLUMN word_keys text[], ADD COLUMN word_refs bigint[];
ALTER TABLE loop_ready_sources ADD COLUMN word_keys text[], ADD COLUMN word_refs bigint[];
CREATE INDEX loop_single_words ON loop_candidates(keyword_key,round_id) WHERE depth=1;
CREATE INDEX loop_last_measurement ON loop_search_inputs(country,locale,observed_at DESC);
CREATE INDEX loop_ready_time ON loop_ready_sources(country,locale,ready_at DESC);
CREATE INDEX watch_visible_page ON search_watches(id DESC) WHERE alias_of IS NULL AND NOT hidden_from_searches;
CREATE INDEX watch_tracking_page ON search_watches(id DESC) WHERE alias_of IS NULL AND interval_seconds>0;
