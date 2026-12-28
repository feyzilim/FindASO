-- The last plan step is independent of the preview and of the state of
-- individual Search runs. Keep AI notices through the end of the same round.
ALTER TABLE app_discovery_plans
    ADD COLUMN progress_reason text CHECK (progress_reason IN (
        'scheduled','lookup_pending','lookup_deferred','lookup_empty','lookup_failed',
        'lookup_cancelled','missing_title','ai_pending','ai_settings_changed',
        'planning','planned','no_candidates','stopped')),
    ADD COLUMN ai_notice text CHECK (ai_notice IN ('settings_changed','fallback','settings_changed_fallback'));

-- A prior lookup_status of 'done' alone does not prove the outcome of a
-- round. In particular, a stopped plan may retain a still older search count.
UPDATE app_discovery_plans SET progress_reason=CASE
    WHEN mode<>'off' AND candidate_count>0 THEN 'planning'
    WHEN mode<>'off' AND lookup_status IN ('pending','deferred') THEN 'lookup_'||lookup_status
    WHEN mode<>'off' AND lookup_run_id IS NOT NULL AND lookup_status='done' AND use_ai THEN 'ai_pending'
    WHEN lookup_status IN ('empty','failed','cancelled') THEN 'lookup_'||lookup_status
    WHEN lookup_status='missing_title' THEN 'missing_title'
END WHERE lookup_status IS NOT NULL OR candidate_count>0;

-- Removing an app also stops its plans, without going through the discovery
-- command. A completed one-off round updates last_planned_at when it closes.
-- A rollback to 036 can keep writing the older fields. Retire explanations
-- left by a newer binary when the corresponding stage changes underneath it.
CREATE FUNCTION sync_discovery_progress() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP='INSERT' THEN
        IF NEW.mode<>'off' AND NEW.last_planned_at IS NULL AND NEW.lookup_status IS NULL
           AND NEW.lookup_run_id IS NULL AND NEW.progress_reason IS NULL THEN
            NEW.progress_reason := 'scheduled';
        END IF;
    ELSIF OLD.mode='off' AND NEW.mode<>'off' THEN
        NEW.progress_reason := 'scheduled';
        NEW.ai_notice := NULL;
    ELSIF NEW.mode='off' AND OLD.mode<>'off'
        AND NEW.last_planned_at IS NOT DISTINCT FROM OLD.last_planned_at THEN
        NEW.progress_reason := 'stopped';
        NEW.ai_notice := NULL;
    ELSIF NEW.progress_reason IS NOT DISTINCT FROM OLD.progress_reason AND
          (NEW.last_planned_at IS DISTINCT FROM OLD.last_planned_at OR
           NEW.lookup_status IS DISTINCT FROM OLD.lookup_status) THEN
        NEW.progress_reason := CASE
            WHEN NEW.lookup_status IN ('pending','deferred','empty','failed','cancelled')
                THEN 'lookup_'||NEW.lookup_status
            WHEN NEW.lookup_status='missing_title' THEN 'missing_title'
        END;
        NEW.ai_notice := NULL;
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER sync_discovery_progress BEFORE INSERT OR UPDATE OF mode,lookup_status,last_planned_at
    ON app_discovery_plans FOR EACH ROW EXECUTE FUNCTION sync_discovery_progress();
