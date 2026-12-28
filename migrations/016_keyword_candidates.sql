CREATE TABLE keyword_candidates (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 track_id bigint NOT NULL REFERENCES tracked_apps,
 country text NOT NULL, locale text NOT NULL,
 keyword_key text NOT NULL, term text NOT NULL,
 discovery_score smallint NOT NULL CHECK(discovery_score BETWEEN 0 AND 100),
 current_sources jsonb NOT NULL,
 run_id bigint,
 created_at timestamptz NOT NULL DEFAULT now(),
 FOREIGN KEY(country,locale) REFERENCES apple_storefront_locales,
 FOREIGN KEY(track_id,run_id) REFERENCES app_discovery_searches(track_id,run_id),
 UNIQUE(track_id,country,locale,keyword_key),
 UNIQUE(track_id,run_id)
);
CREATE TABLE keyword_candidate_sources (
 candidate_id bigint NOT NULL REFERENCES keyword_candidates,
 source text NOT NULL,
 PRIMARY KEY(candidate_id,source)
);
