-- A cancelled measurement is distinct from a failed request. A new network
-- retry has its own attempt sequence and points back to the original failure.
ALTER TABLE search_runs
    DROP CONSTRAINT search_runs_state_check,
    DROP CONSTRAINT search_runs_check1,
    ADD COLUMN cancelled_at timestamptz,
    ADD COLUMN retry_of bigint REFERENCES search_runs(id) CHECK (retry_of < id),
    ADD CONSTRAINT search_runs_state_check CHECK (state IN ('queued','processing','done','invalid','failed','cancelled')),
    ADD CONSTRAINT search_runs_attempt_check CHECK (state IN ('queued','failed','cancelled') OR attempt_id IS NOT NULL),
    ADD CONSTRAINT search_runs_cancel_check CHECK ((state='cancelled')=(cancelled_at IS NOT NULL));

ALTER TABLE lookup_runs
    DROP CONSTRAINT lookup_runs_state_check,
    DROP CONSTRAINT lookup_runs_check2,
    ADD COLUMN cancelled_at timestamptz,
    ADD COLUMN retry_of bigint REFERENCES lookup_runs(id) CHECK (retry_of < id),
    ADD CONSTRAINT lookup_runs_state_check CHECK (state IN ('queued','processing','done','invalid','failed','cancelled')),
    ADD CONSTRAINT lookup_runs_attempt_check CHECK (state IN ('queued','failed','cancelled') OR attempt_id IS NOT NULL),
    ADD CONSTRAINT lookup_runs_cancel_check CHECK ((state='cancelled')=(cancelled_at IS NOT NULL));

CREATE UNIQUE INDEX search_retry_once ON search_runs(retry_of) WHERE retry_of IS NOT NULL;
CREATE UNIQUE INDEX lookup_retry_once ON lookup_runs(retry_of) WHERE retry_of IS NOT NULL;
CREATE INDEX search_job_history ON search_runs(scheduled_at,id);
CREATE INDEX lookup_job_history ON lookup_runs(scheduled_at,id);
CREATE INDEX search_cancelled ON search_runs(scheduled_at,id) WHERE state='cancelled';
CREATE INDEX lookup_cancelled ON lookup_runs(scheduled_at,id) WHERE state='cancelled';
