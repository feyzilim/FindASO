-- The original version_id reference alone cannot verify the app identity.
ALTER TABLE app_versions
    ADD CONSTRAINT app_versions_track_id_id_key UNIQUE (track_id, id);

-- MATCH SIMPLE allows a missing Lookup result. The existing CHECK still
-- requires a version for Search. Validate all history in this transaction.
ALTER TABLE app_observations
    ADD CONSTRAINT app_observations_track_version_fkey
    FOREIGN KEY (track_id, version_id) REFERENCES app_versions (track_id, id) MATCH SIMPLE;
