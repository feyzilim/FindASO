-- A committed attempt without a response is observable even after a crash.
CREATE TABLE http_attempts (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    run_id bigint NOT NULL,
    url text NOT NULL CHECK (url <> ''),
    started_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

CREATE INDEX http_attempts_run_idx ON http_attempts (run_id, id);

-- Only one immutable outcome per physical request, including transport errors.
CREATE TABLE http_responses (
    attempt_id bigint PRIMARY KEY REFERENCES http_attempts (id),
    received_at timestamptz NOT NULL,
    status integer NOT NULL CHECK (status = 0 OR status BETWEEN 100 AND 999),
    content_type text NOT NULL,
    body_gzip bytea NOT NULL CHECK (octet_length(body_gzip) > 0),
    body_sha256 bytea NOT NULL CHECK (octet_length(body_sha256) = 32),
    error_message text NOT NULL
);
