-- Imported reference observations are independent of Apple report runs.
CREATE TABLE astro_imports (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 country text NOT NULL CHECK(country ~ '^[A-Z]{2}$'),
 observed_on date NOT NULL,
 imported_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 payload bytea NOT NULL,
 digest bytea NOT NULL CHECK (octet_length(digest)=32),
 UNIQUE(country,observed_on,digest),
 UNIQUE(id,country,observed_on)
);
CREATE TABLE astro_popularity (
 import_id bigint NOT NULL,
 country text NOT NULL,
 observed_on date NOT NULL,
 keyword_key text NOT NULL,
 term text NOT NULL,
 score smallint NOT NULL CHECK(score BETWEEN 0 AND 100),
 FOREIGN KEY(import_id,country,observed_on) REFERENCES astro_imports(id,country,observed_on),
 PRIMARY KEY(import_id,keyword_key)
);
CREATE INDEX astro_latest ON astro_popularity(country,keyword_key,observed_on DESC,import_id DESC);
