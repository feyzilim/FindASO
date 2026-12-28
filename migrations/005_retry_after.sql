-- Preserve the provider's directive independently of our local retry policy.
-- Existing observations did not record the header.
ALTER TABLE http_responses ADD COLUMN retry_after text;
