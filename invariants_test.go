// Copyright 2026 Neko Works LLC. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Proprietary

package pgschema_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/neko-sc/pgschema"
)

func TestFixtures(t *testing.T) {
	t.Parallel()
	fixtures := loadFixtures(t)
	forEachCluster(t, func(t *testing.T, cluster *cluster) {
		for _, fixture := range fixtures {
			t.Run(fixture.name, func(t *testing.T) {
				if cluster.version < fixture.minimumVersion {
					t.Skipf("requires PostgreSQL %d", fixture.minimumVersion)
				}

				t.Parallel()
				source := newDatabaseName()
				require.NoError(t, cluster.createDatabase(t, source, "CREATE DATABASE "+pgx.Identifier{source}.Sanitize()+" TEMPLATE template0 "+fixture.databaseOptions))
				_, err := cluster.connect(t, source).Exec(t.Context(), fixture.sql)
				require.NoError(t, err)
				requireInvariants(t, cluster, source)
			})
		}
	})
}

// requireInvariants checks that inspecting a source database is deterministic, and that the plan, applied with PostData
// and Refresh in two orders and as one psql script, recreates a database with an equal model and an equal pg_dump.
// Without a container to run commands in, the pg_dump comparison and the psql round trip are skipped.
func requireInvariants(t *testing.T, cluster *cluster, source string) {
	t.Helper()
	sourceConnection := cluster.connect(t, source)
	model := inspect(t, sourceConnection)

	t.Run("determinism", func(t *testing.T) {
		t.Parallel()
		requireEqualModels(t, model, inspect(t, sourceConnection))
		requireEqualModels(t, model, inspectFromHostileSession(t, cluster, source))

		require.NotRegexp(t, `[^\\]":null`, requireEqualEncodings(t, *model), "empty lists are [], and absent values are omitted")
		requireNoServerOptions(t, model)
	})

	plan, err := model.Plan(pgschema.PlanOptions{})
	require.NoError(t, err)

	t.Run("step graphs", func(t *testing.T) {
		requireValidSteps(t, plan.PostData)
		requireValidSteps(t, plan.Refresh)
	})

	var sourceDump string
	if cluster.run != nil {
		sourceDump = cluster.schemaDump(t, source)
	}

	sourceFacts := catalogFacts(t, sourceConnection)
	requireRoundTrip := func(t *testing.T, apply func(plan *pgschema.Plan, target string)) {
		t.Helper()
		target := newDatabaseName()
		plan, err := model.Plan(pgschema.PlanOptions{DatabaseName: target})
		require.NoError(t, err)
		require.NoError(t, cluster.createDatabase(t, target, plan.CreateDatabase))
		apply(plan, target)
		targetConnection := cluster.connect(t, target)
		targetModel := inspect(t, targetConnection)
		targetModel.Database.Name = model.Database.Name
		requireEqualModels(t, model, targetModel)
		require.Equal(t, sourceFacts, catalogFacts(t, targetConnection))

		if cluster.run != nil {
			require.Equal(t, sourceDump, cluster.schemaDump(t, target))
		}
	}

	t.Run("round trip in plan order with lock checks", func(t *testing.T) {
		t.Parallel()
		requireRoundTrip(t, func(plan *pgschema.Plan, target string) {
			applyPlan(t, cluster.connect(t, target), plan, func(steps []pgschema.Step) []pgschema.Step { return steps }, runStepsCheckingLocks)
		})
	})

	t.Run("round trip in another order", func(t *testing.T) {
		t.Parallel()
		requireRoundTrip(t, func(plan *pgschema.Plan, target string) {
			applyPlan(t, cluster.connect(t, target), plan, func(steps []pgschema.Step) []pgschema.Step {
				return reverseTopologicalOrder(t, steps)
			}, runSteps)
		})
	})

	t.Run("round trip with psql", func(t *testing.T) {
		if cluster.run == nil {
			t.Skip("no container to run psql in")
		}

		t.Parallel()
		requireRoundTrip(t, func(plan *pgschema.Plan, target string) {
			cluster.runScript(t, target, plan.SQL())
		})
	})
}

// requireNoServerOptions checks that no column lists pg_attver, an option that the server keeps for itself.
func requireNoServerOptions(t *testing.T, model *pgschema.Model) {
	t.Helper()
	var columns []pgschema.Column
	for _, table := range model.Tables {
		columns = append(columns, table.Columns...)
	}

	for _, view := range model.Views {
		columns = append(columns, view.Columns...)
	}

	for _, view := range model.MaterializedViews {
		columns = append(columns, view.Columns...)
	}

	for _, compositeType := range model.CompositeTypes {
		columns = append(columns, compositeType.Attributes...)
	}

	for _, column := range columns {
		for _, option := range column.Options {
			require.False(t, strings.HasPrefix(option, "pg_attver="), "column %s has the option %s", column.Name, option)
		}
	}
}

// catalogFacts lists catalog state that pg_dump does not reproduce, so the round trip compares it separately: every
// comment, the statistics targets of index columns, the constraint names of constraint triggers, and which check and
// not-null constraints that are not valid stay when those they are inherited from are dropped.
func catalogFacts(t *testing.T, connection *pgx.Conn) []string {
	t.Helper()
	rows, err := connection.Query(t.Context(), `SELECT pg_catalog.format('comment on %s: %s',
			pg_catalog.pg_describe_object(d.classoid, d.objoid, d.objsubid), d.description)
		FROM pg_catalog.pg_description d WHERE d.objoid >= 16384
		UNION ALL
		SELECT pg_catalog.format('statistics target %s of column %s of %s', a.attstattarget, a.attnum, a.attrelid::pg_catalog.regclass)
		FROM pg_catalog.pg_attribute a JOIN pg_catalog.pg_class c ON c.oid = a.attrelid
		WHERE c.oid >= 16384 AND c.relkind IN ('i', 'I') AND a.attstattarget IS NOT NULL
		UNION ALL
		SELECT pg_catalog.format('constraint %I behind trigger %I on %s', c.conname, t.tgname, t.tgrelid::pg_catalog.regclass)
		FROM pg_catalog.pg_trigger t JOIN pg_catalog.pg_constraint c ON c.oid = t.tgconstraint WHERE NOT t.tgisinternal
		UNION ALL
		SELECT pg_catalog.format('constraint %I on %s, local: %s', c.conname, c.conrelid::pg_catalog.regclass, c.conislocal)
		FROM pg_catalog.pg_constraint c WHERE c.conrelid <> 0 AND c.contype IN ('c', 'n') AND NOT c.convalidated
		ORDER BY 1`)
	require.NoError(t, err)
	facts, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(t, err)
	return facts
}

func inspect(t *testing.T, querier pgschema.Querier) *pgschema.Model {
	t.Helper()
	model, err := pgschema.Inspect(t.Context(), querier)
	require.NoError(t, err)
	return model
}

func requireEqualModels(t *testing.T, expected, actual *pgschema.Model) {
	t.Helper()
	if difference := cmp.Diff(expected, actual); difference != "" {
		t.Fatalf("models differ (-expected +actual):\n%s", difference)
	}
}

// inspectFromHostileSession inspects from a session whose settings change how the server renders names and
// constants, once through the connection and once inside a transaction of the caller, whose settings must survive.
// Its search path puts every user schema before pg_catalog, so user objects shadow unqualified catalog names, and
// unless the database is read-only, temporary tables shadow catalog tables.
func inspectFromHostileSession(t *testing.T, cluster *cluster, database string) *pgschema.Model {
	t.Helper()
	connection := cluster.connect(t, database)
	_, err := connection.Exec(t.Context(), `
		SELECT pg_catalog.set_config('search_path', pg_catalog.concat_ws(', ', pg_catalog.string_agg(pg_catalog.quote_ident(nspname), ', '), 'pg_catalog'), false)
			FROM pg_catalog.pg_namespace WHERE nspname NOT LIKE 'pg\_%' AND nspname <> 'information_schema';
		SET DateStyle = 'SQL, DMY';
		SET IntervalStyle = 'iso_8601';
		SET TimeZone = 'Pacific/Chatham';
		SET extra_float_digits = -15;
		SET bytea_output = 'escape';
		SET quote_all_identifiers = on;
		-- PostgreSQL 19 no longer allows non-standard string literals.
		SELECT pg_catalog.set_config('standard_conforming_strings', 'off', false)
			WHERE pg_catalog.current_setting('server_version_num')::pg_catalog.int4 < 190000;`)
	require.NoError(t, err)
	if database != cluster.readOnlyDatabase {
		_, err = connection.Exec(t.Context(), `
			CREATE TEMPORARY TABLE pg_class (oid pg_catalog.oid);
			CREATE TEMPORARY TABLE pg_namespace (oid pg_catalog.oid);`)
		require.NoError(t, err)
	}

	model := inspect(t, connection)

	tx, err := connection.Begin(t.Context())
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(t.Context()) }()

	var searchPathBefore, searchPathAfter string
	require.NoError(t, tx.QueryRow(t.Context(), "SHOW search_path").Scan(&searchPathBefore))
	requireEqualModels(t, model, inspect(t, tx))
	require.NoError(t, tx.QueryRow(t.Context(), "SHOW search_path").Scan(&searchPathAfter))
	require.Equal(t, searchPathBefore, searchPathAfter)

	return model
}

// requireValidSteps checks that step IDs are unique and every dependency exists and precedes its dependent, so the
// listed order is topological and the graph has no cycles. Steps may lack a table and locks; the round trip checks
// the locks against those the server takes.
func requireValidSteps(t *testing.T, steps []pgschema.Step) {
	t.Helper()
	positions := make(map[string]int, len(steps))
	for position, step := range steps {
		_, duplicate := positions[step.ID]
		require.False(t, duplicate, "duplicate step %q", step.ID)
		positions[step.ID] = position
		require.NotEmpty(t, step.SQL, step.ID)
		for _, dependency := range step.DependsOn {
			dependencyPosition, found := positions[dependency]
			require.True(t, found, "step %q depends on %q, which does not precede it", step.ID, dependency)
			require.Less(t, dependencyPosition, position)
		}
	}
}

// reverseTopologicalOrder returns a valid order of the steps that, among ready steps, takes the one the plan lists
// last. It fails the test if some steps never become ready.
func reverseTopologicalOrder(t *testing.T, steps []pgschema.Step) []pgschema.Step {
	t.Helper()
	done := make(map[string]bool, len(steps))
	remaining := slices.Clone(steps)
	order := make([]pgschema.Step, 0, len(steps))
	for len(remaining) > 0 {
		position := len(remaining) - 1
		for position >= 0 && slices.ContainsFunc(remaining[position].DependsOn, func(dependency string) bool { return !done[dependency] }) {
			position--
		}

		require.GreaterOrEqual(t, position, 0, "steps wait on dependencies that never finish: %v", remaining)
		done[remaining[position].ID] = true
		order = append(order, remaining[position])
		remaining = slices.Delete(remaining, position, position+1)
	}

	return order
}

// applyPlan runs the plan, with run executing the steps of PostData and Refresh in the order that order puts them.
func applyPlan(t *testing.T, connection *pgx.Conn, plan *pgschema.Plan, order func(steps []pgschema.Step) []pgschema.Step,
	run func(t *testing.T, connection *pgx.Conn, steps []pgschema.Step),
) {
	t.Helper()
	runStatements(t, connection, slices.Concat(plan.Session, plan.PreData))
	run(t, connection, order(plan.PostData))
	runStatements(t, connection, plan.Privileges)
	run(t, connection, order(plan.Refresh))
	runStatements(t, connection, plan.Final)
}

func runStatements(t *testing.T, connection *pgx.Conn, statements []string) {
	t.Helper()
	for _, statement := range statements {
		_, err := connection.Exec(t.Context(), statement)
		require.NoError(t, err, statement)
	}
}

func runSteps(t *testing.T, connection *pgx.Conn, steps []pgschema.Step) {
	t.Helper()
	for _, step := range steps {
		_, err := connection.Exec(t.Context(), step.SQL)
		require.NoError(t, err, step.SQL)
	}
}

var lockModes = map[string]pgschema.LockMode{
	"AccessShareLock":          pgschema.LockAccessShare,
	"RowShareLock":             pgschema.LockRowShare,
	"RowExclusiveLock":         pgschema.LockRowExclusive,
	"ShareUpdateExclusiveLock": pgschema.LockShareUpdateExclusive,
	"ShareLock":                pgschema.LockShare,
	"ShareRowExclusiveLock":    pgschema.LockShareRowExclusive,
	"ExclusiveLock":            pgschema.LockExclusive,
	"AccessExclusiveLock":      pgschema.LockAccessExclusive,
}

// runStepsCheckingLocks runs the steps in order, each in its own transaction, and checks that every lock a step took
// on a relation that existed before it is covered by an annotation on that table: a lock on an index counts as a lock
// on its table, and an annotated mode covers an actual mode if it conflicts with everything the actual mode conflicts
// with. Relations a step creates are invisible to other sessions until it commits. The server assigns OIDs in
// increasing order, so they are the relations with an OID above the newest one before the step.
func runStepsCheckingLocks(t *testing.T, connection *pgx.Conn, steps []pgschema.Step) {
	t.Helper()
	var newestRelation uint32
	require.NoError(t, connection.QueryRow(t.Context(), "SELECT pg_catalog.max(c.oid) FROM pg_catalog.pg_class c").Scan(&newestRelation))

	for _, step := range steps {
		tx, err := connection.Begin(t.Context())
		require.NoError(t, err)
		_, err = tx.Exec(t.Context(), step.SQL)
		require.NoError(t, err, step.SQL)

		rows, err := tx.Query(t.Context(), `WITH locked AS (SELECT n.nspname, COALESCE(indexed.relname, c.relname) AS relname, l.mode
				FROM pg_catalog.pg_locks l
				JOIN pg_catalog.pg_class c ON c.oid = l.relation
				JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
				LEFT JOIN pg_catalog.pg_index i ON i.indexrelid = c.oid
				LEFT JOIN pg_catalog.pg_class indexed ON indexed.oid = i.indrelid
				WHERE l.pid = pg_catalog.pg_backend_pid() AND l.locktype = 'relation' AND l.granted AND c.oid <= $1
					AND c.relkind IN ('r', 'p', 'i', 'I', 'v', 'm') AND n.nspname NOT LIKE 'pg\_%' AND n.nspname <> 'information_schema')
			SELECT (SELECT pg_catalog.max(c.oid) FROM pg_catalog.pg_class c), locked.nspname, locked.relname, locked.mode
			FROM (SELECT) step LEFT JOIN locked ON true`, newestRelation)
		require.NoError(t, err)
		var schema, name, mode *string
		_, err = pgx.ForEachRow(rows, []any{&newestRelation, &schema, &name, &mode}, func() error {
			if mode == nil {
				return nil
			}

			table, actual := pgschema.QualifiedName{Schema: *schema, Name: *name}, lockModes[*mode]
			require.True(t, slices.ContainsFunc(step.Locks, func(lock pgschema.Lock) bool { return lock.Table == table && covers(lock.Mode, actual) }),
				"step %q takes %s on %s, annotated %v", step.ID, actual, table, step.Locks)
			return nil
		})
		require.NoError(t, err)
		require.NoError(t, tx.Commit(t.Context()))
	}
}

func covers(annotated, actual pgschema.LockMode) bool {
	for _, mode := range lockModes {
		if actual.ConflictsWith(mode) && !annotated.ConflictsWith(mode) {
			return false
		}
	}

	return true
}
