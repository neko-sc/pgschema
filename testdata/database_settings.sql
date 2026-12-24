-- Database settings for every role and for one role, in the order they were set, database privileges and a comment.
DO $$ BEGIN CREATE ROLE pgschema_settings_role; EXCEPTION WHEN duplicate_object OR unique_violation THEN NULL; END $$;
DO $$
DECLARE
    database text := pg_catalog.quote_ident(pg_catalog.current_database());
BEGIN
    EXECUTE 'ALTER DATABASE ' || database || ' SET work_mem = ''8MB''';
    EXECUTE 'ALTER DATABASE ' || database || ' SET search_path = "$user", public, "Odd, ""schema"""';
    EXECUTE 'ALTER DATABASE ' || database || ' SET statement_timeout = ''5min''';
    EXECUTE 'ALTER DATABASE ' || database || ' SET "pgschema.Custom" = ''it''''s set''';
    EXECUTE 'ALTER DATABASE ' || database || ' SET work_mem = ''4MB''';
    EXECUTE 'ALTER ROLE pgschema_settings_role IN DATABASE ' || database || ' SET work_mem = ''16MB''';
    EXECUTE 'REVOKE TEMPORARY ON DATABASE ' || database || ' FROM PUBLIC';
    EXECUTE 'GRANT CONNECT, CREATE ON DATABASE ' || database || ' TO pgschema_settings_role';
    EXECUTE 'COMMENT ON DATABASE ' || database || ' IS ''settings''';
END
$$;
