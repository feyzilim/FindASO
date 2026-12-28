-- A country-wide plan has no unambiguous owner. Retain its settings and
-- provenance, but do not fan it out to every present or future membership.
UPDATE discovery_plans SET mode='off',next_at=NULL WHERE mode<>'off';

CREATE TABLE app_discovery_plans (
    track_id bigint NOT NULL REFERENCES tracked_apps,
    country text NOT NULL,
    locale text NOT NULL,
    requested_locale text NOT NULL,
    mode text NOT NULL CHECK (mode IN ('once','daily','off')),
    batch_size integer NOT NULL CHECK (batch_size BETWEEN 1 AND 50),
    next_at timestamptz,
    lookup_run_id bigint REFERENCES lookup_runs,
    last_planned_at timestamptz,
    last_search_count integer,
    missing_title boolean,
    PRIMARY KEY(track_id,country,locale),
    FOREIGN KEY (country,locale) REFERENCES apple_storefront_locales,
    CHECK ((mode='off') = (next_at IS NULL)),
    CHECK (mode<>'off' OR lookup_run_id IS NULL)
);
CREATE INDEX app_discovery_due ON app_discovery_plans(next_at,track_id,country,locale)
    WHERE next_at IS NOT NULL;

-- Removal and stopping this app's calendar must commit together. Reactivating
-- membership never restores a previously enabled calendar.
CREATE FUNCTION stop_app_discovery() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    UPDATE public.app_discovery_plans SET mode='off',next_at=NULL,lookup_run_id=NULL
    WHERE track_id=NEW.track_id AND mode<>'off';
    RETURN NEW;
END;
$$;
CREATE TRIGGER stop_removed_app_discovery AFTER UPDATE OF active ON tracked_apps
    FOR EACH ROW WHEN (OLD.active AND NOT NEW.active) EXECUTE FUNCTION stop_app_discovery();

-- The same physical Search response may back several independent app
-- requests. Only a requested target gets an entry, even if other IDs ranked.
CREATE TABLE app_discovery_searches (
    track_id bigint NOT NULL REFERENCES tracked_apps,
    run_id bigint NOT NULL REFERENCES search_runs,
    discovered_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    reason text NOT NULL,
    ads_run_id bigint REFERENCES ads_runs,
    score smallint CHECK (score BETWEEN 1 AND 100),
    PRIMARY KEY(track_id,run_id)
);
CREATE INDEX app_discovery_latest ON app_discovery_searches(track_id,discovered_at DESC,run_id DESC);
INSERT INTO app_discovery_searches(track_id,run_id,discovered_at,reason,ads_run_id,score)
    SELECT DISTINCT target.id,d.run_id,r.scheduled_at,d.reason,d.ads_run_id,d.score
    FROM discovery_searches d JOIN search_runs r ON r.id=d.run_id
    CROSS JOIN LATERAL unnest(d.suggested_for) AS target(id);
