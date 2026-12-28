-- One Apple Ads web session entered in the local panel, so that keyword
-- popularity can be refreshed without a command. cookie is ciphertext. The
-- key is derived from a secret that lives outside the database, so a dump
-- alone does not contain a usable session. This row is configuration, not
-- history: replacing or removing it loses no observation.
CREATE TABLE ads_session (
    id smallint PRIMARY KEY CHECK (id=1),
    app_id bigint NOT NULL CHECK (app_id>0),
    cookie bytea NOT NULL,
    state text NOT NULL CHECK (state IN ('active','expired')),
    saved_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    checked_at timestamptz,
    expired_at timestamptz,
    next_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    last_run_id bigint REFERENCES ads_runs,
    last_error text NOT NULL DEFAULT '',
    CHECK ((state='expired') = (expired_at IS NOT NULL))
);
