-- Keep the dispatch class even if a River job must be reconstructed.
ALTER TABLE lookup_targets ADD COLUMN discovery_only boolean NOT NULL DEFAULT false;

-- A NULL keyword_limit belongs to a pre-014 calendar. Retain its original
-- batch_size. In newer calendars zero explicitly means all eligible terms.
-- The bounded legacy column still protects a pre-014 scheduler on rollback.
ALTER TABLE app_discovery_plans
    ADD COLUMN keyword_limit integer CHECK (keyword_limit >= 0),
    ADD COLUMN candidate_batches jsonb,
    ADD COLUMN candidate_count integer NOT NULL DEFAULT 0,
    ADD COLUMN batch_cursor integer NOT NULL DEFAULT 0,
    ADD COLUMN processed_count integer NOT NULL DEFAULT 0,
    ADD COLUMN current_search_count integer NOT NULL DEFAULT 0,
    ADD CHECK (candidate_count >= processed_count AND processed_count >= current_search_count
               AND current_search_count >= 0 AND batch_cursor >= 0),
    ADD CHECK ((candidate_batches IS NULL AND candidate_count=0 AND batch_cursor=0)
            OR (candidate_batches IS NOT NULL AND lookup_run_id IS NOT NULL
                AND candidate_count > processed_count AND batch_cursor < jsonb_array_length(candidate_batches)));

-- Each version writes its own limit column. A rollback followed by a
-- finite edit on 013 must supersede any old unlimited setting on 014.
CREATE FUNCTION sync_discovery_limit() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_ARGV[0] = 'legacy' THEN
        NEW.keyword_limit := NULL;
    ELSIF NEW.keyword_limit IS NOT NULL THEN
        NEW.batch_size := least(nullif(NEW.keyword_limit,0),10);
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER legacy_discovery_limit BEFORE UPDATE OF batch_size ON app_discovery_plans
    FOR EACH ROW EXECUTE FUNCTION sync_discovery_limit('legacy');
CREATE TRIGGER current_discovery_limit BEFORE INSERT OR UPDATE OF keyword_limit ON app_discovery_plans
    FOR EACH ROW EXECUTE FUNCTION sync_discovery_limit('current');

-- Clear only unsubmitted planning state. Completed observations and River
-- jobs already submitted survive termination, disable and app removal.
CREATE FUNCTION clear_discovery_batches() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    NEW.candidate_batches := NULL;
    NEW.candidate_count := 0;
    NEW.batch_cursor := 0;
    NEW.processed_count := 0;
    NEW.current_search_count := 0;
    RETURN NEW;
END;
$$;
CREATE TRIGGER clear_finished_discovery BEFORE UPDATE OF lookup_run_id ON app_discovery_plans
    FOR EACH ROW WHEN (NEW.lookup_run_id IS NULL) EXECUTE FUNCTION clear_discovery_batches();
