-- Owners and privileges on every kind of object, and default privileges. Roles exist in the whole cluster.
DO $$ BEGIN CREATE ROLE pgschema_owner; EXCEPTION WHEN duplicate_object OR unique_violation THEN NULL; END $$;
DO $$ BEGIN CREATE ROLE pgschema_reader; EXCEPTION WHEN duplicate_object OR unique_violation THEN NULL; END $$;
DO $$ BEGIN CREATE ROLE "pgschema ""quoted"" role"; EXCEPTION WHEN duplicate_object OR unique_violation THEN NULL; END $$;

ALTER SCHEMA public OWNER TO pgschema_owner;
REVOKE CREATE ON SCHEMA public FROM PUBLIC;
GRANT USAGE ON SCHEMA public TO pgschema_reader WITH GRANT OPTION;

CREATE SCHEMA owned AUTHORIZATION pgschema_owner;
GRANT USAGE ON SCHEMA owned TO pgschema_reader, "pgschema ""quoted"" role";
GRANT CREATE ON SCHEMA owned TO pgschema_reader;

CREATE TYPE owned.status AS ENUM ('on', 'off');
ALTER TYPE owned.status OWNER TO pgschema_owner;
REVOKE USAGE ON TYPE owned.status FROM PUBLIC;
GRANT USAGE ON TYPE owned.status TO pgschema_reader;
CREATE DOMAIN owned.percent AS int CHECK (VALUE BETWEEN 0 AND 100);
ALTER DOMAIN owned.percent OWNER TO pgschema_owner;
GRANT USAGE ON DOMAIN owned.percent TO "pgschema ""quoted"" role";
CREATE TYPE owned.point2 AS (x int, y int);
ALTER TYPE owned.point2 OWNER TO pgschema_owner;

CREATE FUNCTION owned.answer() RETURNS int LANGUAGE sql AS 'SELECT 42';
ALTER FUNCTION owned.answer() OWNER TO pgschema_owner;
REVOKE EXECUTE ON FUNCTION owned.answer() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION owned.answer() TO pgschema_reader WITH GRANT OPTION;
CREATE PROCEDURE owned.nothing() LANGUAGE sql AS 'SELECT 1';
ALTER PROCEDURE owned.nothing() OWNER TO "pgschema ""quoted"" role";

CREATE TABLE owned.accounts (id int GENERATED ALWAYS AS IDENTITY, name text, secret text);
CREATE SEQUENCE owned.account_numbers OWNED BY owned.accounts.id;
ALTER TABLE owned.accounts OWNER TO pgschema_owner;
GRANT SELECT, INSERT, MAINTAIN ON owned.accounts TO pgschema_reader;
GRANT UPDATE ON owned.accounts TO pgschema_reader WITH GRANT OPTION;
GRANT SELECT (id, name), UPDATE (name) ON owned.accounts TO "pgschema ""quoted"" role";
GRANT REFERENCES (id) ON owned.accounts TO PUBLIC;
-- Revoking the only column privilege leaves the column with its default privileges.
GRANT INSERT (secret) ON owned.accounts TO "pgschema ""quoted"" role";
REVOKE INSERT (secret) ON owned.accounts FROM "pgschema ""quoted"" role";
GRANT SELECT ON owned.accounts TO PUBLIC;
GRANT USAGE ON SEQUENCE owned.accounts_id_seq TO pgschema_reader;
COMMENT ON SEQUENCE owned.accounts_id_seq IS 'identity sequence';

CREATE TABLE owned.locked (id int);
REVOKE ALL ON owned.locked FROM CURRENT_USER;

CREATE SEQUENCE owned.numbers;
ALTER SEQUENCE owned.numbers OWNER TO pgschema_owner;
GRANT USAGE ON SEQUENCE owned.numbers TO pgschema_reader;

CREATE VIEW owned.account_names AS SELECT id, name FROM owned.accounts;
ALTER VIEW owned.account_names OWNER TO pgschema_owner;
GRANT SELECT ON owned.account_names TO pgschema_reader;
GRANT SELECT (name) ON owned.account_names TO "pgschema ""quoted"" role";
CREATE MATERIALIZED VIEW owned.account_count AS SELECT count(*) FROM owned.accounts;
ALTER MATERIALIZED VIEW owned.account_count OWNER TO pgschema_owner;
GRANT SELECT ON owned.account_count TO PUBLIC;
GRANT SELECT, MAINTAIN ON owned.account_count TO pgschema_reader WITH GRANT OPTION;
-- Its owner reads another owner's table through a grant, which a plan without privileges never makes.
CREATE MATERIALIZED VIEW owned.reader_names AS SELECT name FROM owned.accounts;
ALTER MATERIALIZED VIEW owned.reader_names OWNER TO pgschema_reader;
CREATE STATISTICS owned.accounts_statistics ON id, name FROM owned.accounts;
ALTER STATISTICS owned.accounts_statistics OWNER TO pgschema_owner;

ALTER DEFAULT PRIVILEGES GRANT SELECT, MAINTAIN ON TABLES TO pgschema_reader;
ALTER DEFAULT PRIVILEGES GRANT SELECT ON LARGE OBJECTS TO pgschema_reader;
ALTER DEFAULT PRIVILEGES REVOKE USAGE ON TYPES FROM PUBLIC;
ALTER DEFAULT PRIVILEGES GRANT USAGE ON SCHEMAS TO pgschema_reader;
ALTER DEFAULT PRIVILEGES FOR ROLE pgschema_owner REVOKE EXECUTE ON FUNCTIONS FROM PUBLIC;
ALTER DEFAULT PRIVILEGES FOR ROLE pgschema_owner IN SCHEMA owned GRANT USAGE ON SEQUENCES TO pgschema_reader;
ALTER DEFAULT PRIVILEGES FOR ROLE pgschema_owner IN SCHEMA owned GRANT USAGE ON TYPES TO "pgschema ""quoted"" role" WITH GRANT OPTION;
CREATE TABLE owned.after_defaults (id int);
