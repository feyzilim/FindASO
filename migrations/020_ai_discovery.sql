CREATE TABLE openrouter_settings (
    id smallint PRIMARY KEY CHECK (id=1),
    model text NOT NULL,
    api_key bytea NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

ALTER TABLE app_discovery_plans ADD COLUMN use_ai boolean NOT NULL DEFAULT false;

-- Old binaries can reopen an inactive plan without setting use_ai.
-- A stopped plan must never carry consent over to that new schedule.
CREATE FUNCTION clear_discovery_ai() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    NEW.use_ai := false;
    RETURN NEW;
END;
$$;
CREATE TRIGGER clear_stopped_ai BEFORE UPDATE OF mode ON app_discovery_plans
    FOR EACH ROW WHEN (NEW.mode='off' AND NEW.use_ai) EXECUTE FUNCTION clear_discovery_ai();

-- Only the request body and the provider's response are historical.
-- Credentials stay out of both the run and the River arguments.
CREATE TABLE discovery_ai_runs (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    track_id bigint NOT NULL REFERENCES tracked_apps,
    country text NOT NULL,
    locale text NOT NULL,
    version_id bigint NOT NULL REFERENCES app_versions,
    model text NOT NULL,
    settings_at timestamptz NOT NULL,
    from_plan boolean NOT NULL,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    state text NOT NULL DEFAULT 'queued' CHECK (state IN ('queued','fetching','processing','done','failed')),
    request_body bytea NOT NULL,
    started_at timestamptz,
    received_at timestamptz,
    http_status integer,
    response_body bytea,
    error_code text NOT NULL DEFAULT '',
    terms text[] NOT NULL DEFAULT '{}',
    FOREIGN KEY(country,locale) REFERENCES apple_storefront_locales
);
-- Fetch records the receipt exactly once. Parsing can only change derived fields.
CREATE FUNCTION protect_ai_receipt() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.received_at IS NOT NULL OR OLD.state <> 'fetching' OR NEW.received_at IS NULL THEN
        RAISE EXCEPTION 'AI receipt is immutable';
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER protect_ai_receipt BEFORE UPDATE OF received_at,http_status,response_body ON discovery_ai_runs
    FOR EACH ROW EXECUTE FUNCTION protect_ai_receipt();

CREATE INDEX discovery_ai_recent ON discovery_ai_runs(track_id,country,locale,version_id,model,created_at DESC);
