-- database: LOCALE_PROVIDER = icu ICU_LOCALE = 'und-u-ks-level2' LOCALE = 'C.UTF-8'
-- A database with the ICU locale provider and a comment.
DO $$ BEGIN EXECUTE pg_catalog.format('COMMENT ON DATABASE %I IS %L', pg_catalog.current_database(), 'ICU database'); END $$;
