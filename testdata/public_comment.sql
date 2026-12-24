-- The public schema with its comment removed, and an extension whose comment changed.
COMMENT ON SCHEMA public IS NULL;
CREATE EXTENSION pg_trgm;
COMMENT ON EXTENSION pg_trgm IS 'changed comment';
CREATE EXTENSION citext;
COMMENT ON EXTENSION citext IS NULL;
