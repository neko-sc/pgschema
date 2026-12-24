// Copyright 2026 Neko Works LLC. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Proprietary

package pgschema_test

import (
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/neko-sc/pgschema"
)

// TestPlanWithoutOwners checks that a plan without owners gives the source owner's privileges to the role that runs
// the plan and never names the source owner.
func TestPlanWithoutOwners(t *testing.T) {
	t.Parallel()
	forEachCluster(t, func(t *testing.T, cluster *cluster) {
		model := inspect(t, cluster.connect(t, createSourceDatabase(t, cluster, `
			DO $$ BEGIN CREATE ROLE pgschema_options_owner; EXCEPTION WHEN duplicate_object OR unique_violation THEN NULL; END $$;
			CREATE TABLE public.shared (a int);
			ALTER TABLE public.shared OWNER TO pgschema_options_owner;
			GRANT SELECT ON public.shared TO PUBLIC;
			GRANT UPDATE (a) ON public.shared TO pgschema_options_owner;`)))

		target := newDatabaseName()
		plan, err := model.Plan(pgschema.PlanOptions{DatabaseName: target, NoOwners: true})
		require.NoError(t, err)
		script := plan.SQL()
		require.NotContains(t, script, "pgschema_options_owner")
		require.NoError(t, cluster.createDatabase(t, target, plan.CreateDatabase))
		cluster.runScript(t, target, script)

		executor := cluster.config.User
		asExecutor := func(acl []pgschema.Privilege) []pgschema.Privilege {
			renamed := slices.Clone(acl)
			for position := range renamed {
				if renamed[position].Grantee == "pgschema_options_owner" {
					renamed[position].Grantee = executor
				}

				renamed[position].Grantor = executor
			}

			return renamed
		}

		source, restored := model.Tables[0], inspect(t, cluster.connect(t, target)).Tables[0]
		require.Equal(t, executor, restored.Owner)
		require.Equal(t, asExecutor(source.ACL), restored.ACL)
		require.Equal(t, asExecutor(source.Columns[0].ACL), restored.Columns[0].ACL)
	})
}

// TestPlanOwnersAndPrivileges checks plans with and without owners and privileges on one source, whose materialized
// view reads another owner's table through a grant.
func TestPlanOwnersAndPrivileges(t *testing.T) {
	t.Parallel()
	setup, err := os.ReadFile("testdata/privileges.sql")
	require.NoError(t, err)

	forEachCluster(t, func(t *testing.T, cluster *cluster) {
		source := createSourceDatabase(t, cluster, string(setup))
		model := inspect(t, cluster.connect(t, source))
		sourceOwners := owners(t, cluster.connect(t, source))
		plan := func(t *testing.T, options pgschema.PlanOptions) (*pgschema.Plan, *pgx.Conn) {
			t.Helper()
			options.DatabaseName = newDatabaseName()
			plan, err := model.Plan(options)
			require.NoError(t, err)
			require.NoError(t, cluster.createDatabase(t, options.DatabaseName, plan.CreateDatabase))
			return plan, cluster.connect(t, options.DatabaseName)
		}

		// Every object but the preexisting public schema gets its owner by the statement after the one that creates it.
		t.Run("with owners and privileges", func(t *testing.T) {
			t.Parallel()
			plan, connection := plan(t, pgschema.PlanOptions{})
			runStatements(t, connection, plan.Session)
			preexisting := owners(t, connection)
			current := preexisting
			for _, statement := range plan.PreData {
				existing := current
				runStatements(t, connection, []string{statement})
				current = owners(t, connection)
				for object := range existing {
					if _, found := preexisting[object]; !found {
						require.Equal(t, sourceOwners[object], current[object], "owner of %s after %q", object, statement)
					}
				}
			}

			for object, owner := range current {
				require.Equal(t, sourceOwners[object], owner, "owner of %s at the data load", object)
			}

			runSteps(t, connection, plan.PostData)
			runStatements(t, connection, plan.Privileges)
			runSteps(t, connection, plan.Refresh)
			runStatements(t, connection, plan.Final)
			require.Equal(t, sourceOwners, owners(t, connection))
		})

		// Without its grant, the owner of the materialized view cannot refresh it, so the role that runs the plan must do so first.
		t.Run("with owners without privileges", func(t *testing.T) {
			t.Parallel()
			plan, connection := plan(t, pgschema.PlanOptions{NoPrivileges: true})
			script := plan.SQL()
			for _, statement := range []string{"GRANT ", "REVOKE ", "DEFAULT PRIVILEGES"} {
				require.NotContains(t, script, statement)
			}

			cluster.runScript(t, connection.Config().Database, script)
			require.Equal(t, sourceOwners, owners(t, connection))
			restored := inspect(t, connection)
			require.Empty(t, restored.DefaultPrivileges)
			for _, table := range restored.Tables {
				require.Nil(t, table.ACL, table.Name)
			}
		})

		t.Run("without owners and privileges", func(t *testing.T) {
			t.Parallel()
			plan, connection := plan(t, pgschema.PlanOptions{NoOwners: true, NoPrivileges: true})
			script := plan.SQL()
			for _, statement := range []string{"OWNER TO", "GRANT ", "REVOKE ", "DEFAULT PRIVILEGES"} {
				require.NotContains(t, script, statement)
			}

			cluster.runScript(t, connection.Config().Database, script)
			encoded, err := json.Marshal(inspect(t, connection))
			require.NoError(t, err)
			for _, role := range []string{`"pgschema_owner"`, `"pgschema_reader"`, `"pgschema \"quoted\" role"`} {
				require.NotContains(t, string(encoded), role)
			}
		})
	})
}

func owners(t *testing.T, connection *pgx.Conn) map[string]string {
	t.Helper()
	rows, err := connection.Query(t.Context(), `WITH objects AS (
			SELECT 'schema' AS kind, n.nspname AS name, n.nspowner AS owner, n.oid AS namespace FROM pg_catalog.pg_namespace n
			UNION ALL SELECT 'relation', c.relname, c.relowner, c.relnamespace FROM pg_catalog.pg_class c WHERE c.relkind IN ('r', 'p', 'v', 'm', 'S', 'c')
			UNION ALL SELECT 'type', t.typname, t.typowner, t.typnamespace FROM pg_catalog.pg_type t WHERE t.typtype IN ('e', 'd')
			UNION ALL SELECT 'function', p.proname || '(' || pg_catalog.pg_get_function_identity_arguments(p.oid) || ')', p.proowner, p.pronamespace
				FROM pg_catalog.pg_proc p
			UNION ALL SELECT 'statistics', s.stxname, s.stxowner, s.stxnamespace FROM pg_catalog.pg_statistic_ext s)
		SELECT pg_catalog.concat_ws(' ', o.kind, n.nspname, o.name), pg_catalog.pg_get_userbyid(o.owner)
		FROM objects o JOIN pg_catalog.pg_namespace n ON n.oid = o.namespace
		WHERE n.nspname NOT LIKE 'pg\_%' AND n.nspname <> 'information_schema'`)
	require.NoError(t, err)
	owners := make(map[string]string)
	var object, owner string
	_, err = pgx.ForEachRow(rows, []any{&object, &owner}, func() error {
		owners[object] = owner
		return nil
	})
	require.NoError(t, err)
	return owners
}
