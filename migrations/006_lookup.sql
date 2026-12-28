-- Local replay may parse a run before its original worker gets the lock.
-- A separate marker preserves that worker's one-time discovery decision.
ALTER TABLE search_runs ADD COLUMN lookup_planned_at timestamptz;

-- IDs in each batch are unique, sorted and scoped to one storefront.
CREATE TABLE lookup_runs (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    country text NOT NULL,
    locale text NOT NULL,
    requested_locale text NOT NULL,
    language text NOT NULL,
    ids bigint[] NOT NULL CHECK (cardinality(ids) BETWEEN 1 AND 20 AND 0 < ALL(ids)),
    scheduled_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    state text NOT NULL DEFAULT 'queued' CHECK (state IN ('queued','processing','done','invalid','failed')),
    attempt_id bigint UNIQUE REFERENCES http_responses,
    result_count integer CHECK (result_count BETWEEN 0 AND cardinality(ids)),
    error_message text NOT NULL DEFAULT '',
    reuse_until timestamptz,
    retry_at timestamptz,
    job_id bigint,
    FOREIGN KEY (country,locale) REFERENCES apple_storefront_locales(country,locale),
    CHECK ((state='done') = (result_count IS NOT NULL)),
    CHECK (state IN ('queued','failed') OR attempt_id IS NOT NULL),
    CHECK (state<>'done' OR reuse_until IS NOT NULL)
);
CREATE INDEX lookup_pending ON lookup_runs(scheduled_at) WHERE state IN ('queued','processing');
CREATE INDEX lookup_errors ON lookup_runs(scheduled_at) WHERE state IN ('failed','invalid');
ALTER TABLE http_attempts ALTER COLUMN run_id DROP NOT NULL,
    ADD COLUMN lookup_run_id bigint REFERENCES lookup_runs,
    ADD CHECK (num_nonnulls(run_id,lookup_run_id)=1);
CREATE INDEX http_attempts_lookup ON http_attempts(lookup_run_id,id) WHERE lookup_run_id IS NOT NULL;

-- One lock and one current job/cache owner per application and context.
-- next_at=NULL only while the current job is in flight.
CREATE TABLE lookup_targets (
    track_id bigint NOT NULL CHECK (track_id>0),
    country text NOT NULL,
    locale text NOT NULL,
    run_id bigint REFERENCES lookup_runs,
    next_at timestamptz DEFAULT now(),
    active boolean NOT NULL DEFAULT false,
    requested_locale text NOT NULL DEFAULT '',
    single_request boolean NOT NULL DEFAULT false,
    PRIMARY KEY(track_id,country,locale),
    FOREIGN KEY(country,locale) REFERENCES apple_storefront_locales(country,locale),
    CHECK(next_at IS NOT NULL OR run_id IS NOT NULL)
);
CREATE INDEX lookup_targets_owner ON lookup_targets(run_id);
CREATE INDEX lookup_due ON lookup_targets(next_at) WHERE active AND next_at IS NOT NULL;
