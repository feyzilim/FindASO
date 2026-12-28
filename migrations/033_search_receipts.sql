-- A receipt acknowledges one submitted item, including a hit on an existing
-- search. The original ticket survives later changes to the run or watch.
CREATE TABLE search_receipts (
    request_id uuid PRIMARY KEY,
    term text NOT NULL CHECK (term <> ''),
    watch_id bigint NOT NULL REFERENCES search_watches,
    run_id bigint NOT NULL REFERENCES search_runs,
    requested_lookup boolean NOT NULL,
    auto_lookup boolean NOT NULL,
    source text NOT NULL CHECK (source IN ('queued','archive','cache')),
    reuse_until timestamptz,
    accepted_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
