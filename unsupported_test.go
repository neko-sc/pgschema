// Copyright 2026 Neko Works LLC. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Proprietary

package pgschema_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neko-sc/pgschema"
)

// TestUnsupportedObjects checks that Inspect fails and names every object outside the supported set. Each setup runs in
// a transaction that is rolled back, so it may change objects of the whole cluster. In setup and expected names,
// "{prefix}" stands for a name unique to the test, and "{database}" for the database name.
func TestUnsupportedObjects(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		// databaseOptions are appended to CREATE DATABASE.
		databaseOptions string
		setup           string
		expected        []pgschema.UnsupportedObject
	}{
		{
			name:     "rule",
			setup:    `CREATE TABLE t (a int); CREATE RULE "my rule" AS ON INSERT TO t DO INSTEAD NOTHING;`,
			expected: []pgschema.UnsupportedObject{{Kind: "rule", Name: `"my rule" on public.t`}},
		},
		{
			name: "event trigger",
			setup: `CREATE FUNCTION on_ddl() RETURNS event_trigger LANGUAGE plpgsql AS $$BEGIN END$$;
				CREATE EVENT TRIGGER audit ON ddl_command_start EXECUTE FUNCTION on_ddl();`,
			expected: []pgschema.UnsupportedObject{{Kind: "event trigger", Name: "audit"}},
		},
		{
			name:     "publication",
			setup:    `CREATE PUBLICATION everything FOR ALL TABLES;`,
			expected: []pgschema.UnsupportedObject{{Kind: "publication", Name: "everything"}},
		},
		{
			name:     "subscription",
			setup:    `CREATE SUBSCRIPTION incoming CONNECTION 'dbname=nowhere' PUBLICATION everything WITH (connect = false);`,
			expected: []pgschema.UnsupportedObject{{Kind: "subscription", Name: "incoming"}},
		},
		{
			name: "foreign data",
			setup: `CREATE FOREIGN DATA WRAPPER wrapper; CREATE SERVER remote FOREIGN DATA WRAPPER wrapper;
				CREATE USER MAPPING FOR PUBLIC SERVER remote; CREATE FOREIGN TABLE remote_table (a int) SERVER remote;`,
			expected: []pgschema.UnsupportedObject{
				{Kind: "foreign-data wrapper", Name: "wrapper"},
				{Kind: "foreign server", Name: "remote"},
				{Kind: "user mapping", Name: "for public on server remote"},
				{Kind: "foreign table", Name: "public.remote_table"},
			},
		},
		{
			// Simulate a relation kind the server supports but the inspector does not know.
			name: "unknown relation kind",
			setup: `CREATE TABLE public."odd relation" ();
				SET allow_system_table_mods = on;
				UPDATE pg_catalog.pg_class SET relkind = 'z' WHERE oid = 'public."odd relation"'::regclass;`,
			expected: []pgschema.UnsupportedObject{{Kind: "unknown relation kind", Name: `public."odd relation" (relkind 'z')`}},
		},
		{
			name:     "table inheritance",
			setup:    `CREATE TABLE parent (a int); CREATE TABLE child () INHERITS (parent);`,
			expected: []pgschema.UnsupportedObject{{Kind: "table inheritance", Name: "public.child inherits public.parent"}},
		},
		{
			name:     "typed table",
			setup:    `CREATE TYPE shape AS (a int); CREATE TABLE shaped OF shape;`,
			expected: []pgschema.UnsupportedObject{{Kind: "typed table", Name: "public.shaped"}},
		},
		{
			name: "operator, operator class and family",
			setup: `CREATE OPERATOR === (LEFTARG = text, RIGHTARG = text, FUNCTION = pg_catalog.textcat);
				CREATE OPERATOR CLASS reverse_int4_ops FOR TYPE int4 USING btree AS
					OPERATOR 1 >, OPERATOR 2 >=, OPERATOR 3 =, OPERATOR 4 <=, OPERATOR 5 <, FUNCTION 1 btint4cmp(int4, int4);`,
			expected: []pgschema.UnsupportedObject{
				{Kind: "operator", Name: "public.===(text, text)"},
				{Kind: "operator class", Name: "public.reverse_int4_ops using btree"},
				{Kind: "operator family", Name: "public.reverse_int4_ops using btree"},
			},
		},
		{
			name:     "cast",
			setup:    `CREATE CAST (date AS bytea) WITH INOUT;`,
			expected: []pgschema.UnsupportedObject{{Kind: "cast", Name: "(date AS bytea)"}},
		},
		{
			name:     "conversion",
			setup:    `CREATE CONVERSION to_latin FOR 'UTF8' TO 'LATIN1' FROM utf8_to_iso8859_1;`,
			expected: []pgschema.UnsupportedObject{{Kind: "conversion", Name: "public.to_latin"}},
		},
		{
			name:     "aggregate",
			setup:    `CREATE AGGREGATE total(int) (SFUNC = int4pl, STYPE = int);`,
			expected: []pgschema.UnsupportedObject{{Kind: "aggregate", Name: "public.total(integer)"}},
		},
		{
			name:  "range and base types",
			setup: `CREATE TYPE float_range AS RANGE (SUBTYPE = float8); CREATE TYPE shell;`,
			expected: []pgschema.UnsupportedObject{
				{Kind: "range type", Name: "public.float_range"},
				{Kind: "multirange type", Name: "public.float_multirange"},
				{Kind: "base type", Name: "public.shell"},
			},
		},
		{
			name:     "collation",
			setup:    `CREATE COLLATION binary_order (LOCALE = 'C');`,
			expected: []pgschema.UnsupportedObject{{Kind: "collation", Name: "public.binary_order"}},
		},
		{
			name: "text search objects",
			setup: `CREATE TEXT SEARCH CONFIGURATION search (COPY = english);
				CREATE TEXT SEARCH DICTIONARY words (TEMPLATE = simple);
				CREATE TEXT SEARCH TEMPLATE lexer (LEXIZE = dsimple_lexize);
				CREATE TEXT SEARCH PARSER tokens (START = prsd_start, GETTOKEN = prsd_nexttoken, END = prsd_end, LEXTYPES = prsd_lextype);`,
			expected: []pgschema.UnsupportedObject{
				{Kind: "text search configuration", Name: "public.search"},
				{Kind: "text search dictionary", Name: "public.words"},
				{Kind: "text search template", Name: "public.lexer"},
				{Kind: "text search parser", Name: "public.tokens"},
			},
		},
		{
			name:     "transform",
			setup:    `CREATE TRANSFORM FOR int LANGUAGE sql (FROM SQL WITH FUNCTION pg_catalog.brin_minmax_opcinfo(internal));`,
			expected: []pgschema.UnsupportedObject{{Kind: "transform", Name: "for integer language sql"}},
		},
		{
			name:     "access method",
			setup:    `CREATE ACCESS METHOD other_heap TYPE TABLE HANDLER heap_tableam_handler;`,
			expected: []pgschema.UnsupportedObject{{Kind: "access method", Name: "other_heap"}},
		},
		{
			name:     "procedural language",
			setup:    `CREATE LANGUAGE other_plpgsql HANDLER plpgsql_call_handler;`,
			expected: []pgschema.UnsupportedObject{{Kind: "procedural language", Name: "other_plpgsql"}},
		},
		{
			name:     "large object",
			setup:    `SELECT pg_catalog.lo_create(4242);`,
			expected: []pgschema.UnsupportedObject{{Kind: "large object", Name: "4242"}},
		},
		{
			name:     "tablespace",
			setup:    `CREATE TABLE stored (a int) TABLESPACE {prefix};`,
			expected: []pgschema.UnsupportedObject{{Kind: "non-default tablespace", Name: "public.stored in {prefix}"}},
		},
		{
			name:            "database tablespace",
			databaseOptions: "TABLESPACE {prefix}",
			expected:        []pgschema.UnsupportedObject{{Kind: "non-default tablespace", Name: "database {database} in {prefix}"}},
		},
		{
			name: "security label",
			setup: `CREATE TABLE labeled (a int);
				SET allow_system_table_mods = on;
				INSERT INTO pg_catalog.pg_seclabel VALUES ('labeled'::regclass, 'pg_class'::regclass, 0, 'provider', 'secret');`,
			expected: []pgschema.UnsupportedObject{{Kind: "security label", Name: "provider on table public.labeled"}},
		},
		{
			name: "security label on the database",
			setup: `SET allow_system_table_mods = on;
				INSERT INTO pg_catalog.pg_shseclabel SELECT oid, 'pg_catalog.pg_database'::regclass, 'provider', 'secret'
					FROM pg_catalog.pg_database WHERE datname = current_database();`,
			expected: []pgschema.UnsupportedObject{{Kind: "security label", Name: "provider on database {database}"}},
		},
		{
			name: "privilege granted by another role",
			setup: `CREATE ROLE {prefix}_grantor; CREATE ROLE {prefix}_grantee;
				CREATE TABLE shared (a int);
				GRANT SELECT ON shared TO {prefix}_grantor WITH GRANT OPTION;
				SET ROLE {prefix}_grantor; GRANT SELECT ON public.shared TO {prefix}_grantee; RESET ROLE;`,
			expected: []pgschema.UnsupportedObject{
				{Kind: "privilege granted by a role other than the owner", Name: "table public.shared to {prefix}_grantee by {prefix}_grantor"},
			},
		},
		{
			name: "column privilege granted by another role",
			setup: `CREATE ROLE {prefix}_grantor; CREATE ROLE {prefix}_grantee;
				CREATE TABLE shared (a int);
				GRANT SELECT (a) ON shared TO {prefix}_grantor WITH GRANT OPTION;
				SET ROLE {prefix}_grantor; GRANT SELECT (a) ON public.shared TO {prefix}_grantee; RESET ROLE;`,
			expected: []pgschema.UnsupportedObject{
				{Kind: "privilege granted by a role other than the owner", Name: "column a of table public.shared to {prefix}_grantee by {prefix}_grantor"},
			},
		},
		{
			// Only a catalog change makes another role the grantor of a default privilege.
			name: "default privilege granted by another role",
			setup: `CREATE ROLE {prefix}_role; CREATE ROLE {prefix}_grantor; CREATE ROLE {prefix}_grantee;
				ALTER DEFAULT PRIVILEGES FOR ROLE {prefix}_role GRANT SELECT ON TABLES TO {prefix}_grantee;
				SET allow_system_table_mods = on;
				UPDATE pg_catalog.pg_default_acl SET defaclacl = '{"{prefix}_grantee=r/{prefix}_grantor"}';`,
			expected: []pgschema.UnsupportedObject{{
				Kind: "privilege granted by a role other than the owner",
				Name: "default privileges on new relations belonging to role {prefix}_role to {prefix}_grantee by {prefix}_grantor",
			}},
		},
		{
			name: "changed privileges on system and extension objects",
			setup: `REVOKE EXECUTE ON FUNCTION pg_catalog.now() FROM PUBLIC;
				CREATE EXTENSION citext; GRANT USAGE ON TYPE public.citext TO PUBLIC;
				CREATE EXTENSION postgres_fdw; GRANT USAGE ON FOREIGN DATA WRAPPER postgres_fdw TO PUBLIC;
				CREATE SERVER remote FOREIGN DATA WRAPPER postgres_fdw; ALTER EXTENSION postgres_fdw ADD SERVER remote;
				GRANT USAGE ON FOREIGN SERVER remote TO PUBLIC;`,
			expected: []pgschema.UnsupportedObject{
				{Kind: "changed privileges on a system or extension object", Name: "function now()"},
				{Kind: "changed privileges on a system or extension object", Name: "type public.citext"},
				{Kind: "changed privileges on a system or extension object", Name: "foreign-data wrapper postgres_fdw"},
				{Kind: "changed privileges on a system or extension object", Name: "server remote"},
			},
		},
		{
			name:     "changed privileges on a system schema without a public schema",
			setup:    `DROP SCHEMA public; GRANT CREATE ON SCHEMA pg_catalog TO PUBLIC;`,
			expected: []pgschema.UnsupportedObject{{Kind: "changed privileges on a system or extension object", Name: "schema pg_catalog"}},
		},
		{
			name:     "changed privileges on a row type",
			setup:    `CREATE TABLE t (a int); REVOKE USAGE ON TYPE t FROM PUBLIC;`,
			expected: []pgschema.UnsupportedObject{{Kind: "changed privileges on a row type", Name: "public.t"}},
		},
		{
			name:  "privilege on a configuration parameter",
			setup: `GRANT SET ON PARAMETER work_mem TO PUBLIC; GRANT ALTER SYSTEM ON PARAMETER log_min_duration_statement TO PUBLIC;`,
			expected: []pgschema.UnsupportedObject{
				{Kind: "privilege on a configuration parameter", Name: "work_mem"},
				{Kind: "privilege on a configuration parameter", Name: "log_min_duration_statement"},
			},
		},
		{
			name: "dependency cycle",
			setup: `CREATE TABLE a (x int); CREATE TABLE b (y int CHECK ((NULL::a) IS NULL));
				ALTER TABLE a ADD CHECK ((NULL::b) IS NULL); CREATE TABLE c (z int CHECK ((NULL::a) IS NULL));`,
			expected: []pgschema.UnsupportedObject{{Kind: "dependency cycle", Name: `table "public"."a", table "public"."b"`}},
		},
		{
			name:     "internal trigger in a changed state",
			setup:    `CREATE TABLE p (id int PRIMARY KEY); CREATE TABLE c (p_id int REFERENCES p); ALTER TABLE c DISABLE TRIGGER ALL;`,
			expected: []pgschema.UnsupportedObject{{Kind: "internal trigger in a changed state", Name: "of constraint c_p_id_fkey on public.c"}},
		},
		{
			name: "dependency cycle across kinds",
			setup: `CREATE DOMAIN positive AS int;
				CREATE FUNCTION is_positive(value positive) RETURNS boolean LANGUAGE sql IMMUTABLE BEGIN ATOMIC SELECT value > 0; END;
				ALTER DOMAIN positive ADD CONSTRAINT positive_check CHECK (is_positive(VALUE));`,
			expected: []pgschema.UnsupportedObject{
				{Kind: "dependency cycle", Name: `function "public"."is_positive"(value public.positive), type "public"."positive"`},
			},
		},
		{
			name: "replica identity index that was dropped",
			setup: `CREATE TABLE t (id int NOT NULL); CREATE UNIQUE INDEX t_id ON t (id); ALTER TABLE t REPLICA IDENTITY USING INDEX t_id;
				DROP INDEX t_id;`,
			expected: []pgschema.UnsupportedObject{{Kind: "replica identity index that was dropped", Name: "public.t"}},
		},
		{
			name: "explicit dependency on an extension",
			setup: `CREATE EXTENSION citext; CREATE FUNCTION f() RETURNS int LANGUAGE sql AS 'SELECT 1';
				ALTER FUNCTION f() DEPENDS ON EXTENSION citext;`,
			expected: []pgschema.UnsupportedObject{{Kind: "explicit dependency on an extension", Name: "function public.f() on extension citext"}},
		},
		{
			name:  "comment on a row or array type",
			setup: `CREATE TABLE t (a int); COMMENT ON TYPE t IS 'row type'; CREATE TYPE color AS ENUM ('red'); COMMENT ON TYPE _color IS 'array type';`,
			expected: []pgschema.UnsupportedObject{
				{Kind: "comment on a row or array type", Name: "public.t"},
				{Kind: "comment on a row or array type", Name: "public._color"},
			},
		},
		{
			// Internal triggers are named after their OID, so the setup gives this one a name to expect.
			name: "comment on an object that the model does not list",
			setup: `CREATE TABLE referenced (id int PRIMARY KEY);
				CREATE TABLE p (id int REFERENCES referenced, k int) PARTITION BY LIST (k); CREATE TABLE p1 PARTITION OF p FOR VALUES IN (1);
				CREATE FUNCTION f() RETURNS trigger LANGUAGE plpgsql AS $$BEGIN RETURN NULL; END$$;
				CREATE CONSTRAINT TRIGGER cloned AFTER INSERT ON p FOR EACH ROW EXECUTE FUNCTION f();
				COMMENT ON CONSTRAINT p_id_fkey ON p1 IS 'foreign key'; COMMENT ON CONSTRAINT cloned ON p1 IS 'constraint';
				COMMENT ON TRIGGER cloned ON p1 IS 'trigger';
				SET allow_system_table_mods = on;
				UPDATE pg_catalog.pg_trigger SET tgname = 'internal' || tgtype WHERE tgrelid = 'p'::regclass AND tgisinternal;
				COMMENT ON TRIGGER internal5 ON p IS 'internal trigger';`,
			expected: []pgschema.UnsupportedObject{
				{Kind: "comment on the constraint of an inherited foreign key or trigger", Name: "p_id_fkey on public.p1"},
				{Kind: "comment on the constraint of an inherited foreign key or trigger", Name: "cloned on public.p1"},
				{Kind: "comment on an inherited or internal trigger", Name: "cloned on public.p1"},
				{Kind: "comment on an inherited or internal trigger", Name: "internal5 on public.p"},
			},
		},
		{
			// Attaching the partition makes the constraint inherited only, so dropping the parent's would drop it too.
			name: "NOT VALID not-null constraint attached under its own name",
			setup: `CREATE TABLE p (id int, k int) PARTITION BY LIST (k); ALTER TABLE p ADD CONSTRAINT p_id NOT NULL id NOT VALID;
				CREATE TABLE p1 (k int, id int); ALTER TABLE p1 ADD CONSTRAINT p1_id NOT NULL id NOT VALID;
				ALTER TABLE p ATTACH PARTITION p1 FOR VALUES IN (1);`,
			expected: []pgschema.UnsupportedObject{{Kind: "NOT VALID not-null constraint attached under its own name", Name: "p1_id on public.p1"}},
		},
		{
			name: "constraint trigger renamed to the name of another constraint",
			setup: `CREATE TABLE t (id int); CREATE FUNCTION f() RETURNS trigger LANGUAGE plpgsql AS $$BEGIN RETURN NULL; END$$;
				CREATE CONSTRAINT TRIGGER original AFTER INSERT ON t FOR EACH ROW EXECUTE FUNCTION f(); ALTER TRIGGER original ON t RENAME TO positive;
				ALTER TABLE t ADD CONSTRAINT positive CHECK (id > 0);`,
			expected: []pgschema.UnsupportedObject{{Kind: "constraint trigger renamed to the name of another constraint", Name: "positive on public.t"}},
		},
		{
			name: "dependency on a post-data object",
			setup: `CREATE TABLE t (id int PRIMARY KEY, x int);
				CREATE VIEW grouped AS SELECT id, x FROM t GROUP BY id;`,
			expected: []pgschema.UnsupportedObject{
				{Kind: "dependency on a post-data object", Name: `view "public"."grouped" depends on constraint "public"."t"."t_pkey"`},
			},
		},
	}

	forEachCluster(t, func(t *testing.T, cluster *cluster) {
		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				t.Parallel()
				database := newDatabaseName()
				prefix := database + "_object"
				replace := strings.NewReplacer("{prefix}", prefix, "{database}", database).Replace
				if strings.Contains(test.setup+test.databaseOptions, "TABLESPACE {prefix}") {
					createTablespace(t, cluster, prefix)
				}

				require.NoError(t, cluster.createDatabase(t, database, "CREATE DATABASE "+database+" TEMPLATE template0 "+replace(test.databaseOptions)))
				tx, err := cluster.connect(t, database).Begin(t.Context())
				require.NoError(t, err)
				defer func() { _ = tx.Rollback(context.Background()) }()
				_, err = tx.Exec(t.Context(), replace(test.setup))
				require.NoError(t, err)

				_, err = pgschema.Inspect(t.Context(), tx)
				var unsupported *pgschema.UnsupportedError
				require.ErrorAs(t, err, &unsupported)
				for _, expected := range test.expected {
					expected.Name = replace(expected.Name)
					require.Contains(t, unsupported.Objects, expected)
				}
			})
		}
	})
}

// createTablespace creates a tablespace and drops it when the test ends, after the databases created later.
func createTablespace(t *testing.T, cluster *cluster, name string) {
	t.Helper()
	directory := "/tmp/" + name
	_, err := cluster.run(t.Context(), "sh", "-c", "mkdir -p "+directory+" && chown postgres "+directory)
	require.NoError(t, err)
	_, err = cluster.maintenance.Exec(t.Context(), "CREATE TABLESPACE "+name+" LOCATION '"+directory+"'")
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = cluster.maintenance.Exec(context.Background(), "DROP TABLESPACE "+name) })
}
