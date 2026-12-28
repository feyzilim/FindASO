-- Membership can precede the first Search or Lookup observation.
CREATE TABLE tracked_apps (
    track_id bigint PRIMARY KEY CHECK (track_id > 0),
    active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
