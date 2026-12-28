-- Use only the observed competitors, never the hypothetical subtitle ceiling.
-- Materialize once per immutable revision instead of expanding JSON on each
-- dashboard poll. The original v2 bounds and evidence remain available.
CREATE FUNCTION observed_difficulty_v1(rivals jsonb)
RETURNS smallint
LANGUAGE sql IMMUTABLE STRICT PARALLEL SAFE
RETURN (
    SELECT round(avg((app->>'competition')::numeric))::smallint
    FROM jsonb_array_elements(rivals) WITH ORDINALITY AS ranked(app, pos)
    WHERE pos <= 10
    HAVING count(app->>'competition') = 10 AND count(DISTINCT app->>'track_id') = 10
);

ALTER TABLE search_difficulty ADD COLUMN difficulty_score smallint
    GENERATED ALWAYS AS (
        CASE WHEN formula = 2 AND difficulty IS NOT NULL
             THEN observed_difficulty_v1(evidence->'rivals') END
    ) STORED CHECK (difficulty_score BETWEEN 0 AND 100);
