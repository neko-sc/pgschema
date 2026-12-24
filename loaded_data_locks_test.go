// Copyright 2026 Neko Works LLC. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Proprietary

package pgschema_test

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neko-sc/pgschema"
)

// TestLocksOnLoadedData checks the lock annotations of PostData and Refresh steps that evaluate expressions over loaded
// rows: building an index or exclusion constraint over a function that reads another table, and refreshing a
// materialized view with such an index, lock that table too.
func TestLocksOnLoadedData(t *testing.T) {
	t.Parallel()
	forEachCluster(t, func(t *testing.T, cluster *cluster) {
		model := inspect(t, cluster.connect(t, createSourceDatabase(t, cluster, `
			CREATE TABLE public.z (id int);
			CREATE TABLE public.a (id int);
			CREATE FUNCTION public.f(int) RETURNS int IMMUTABLE LANGUAGE sql BEGIN ATOMIC SELECT id FROM public.z WHERE id = $1; END;
			CREATE INDEX a_index ON public.a (public.f(id));
			ALTER TABLE public.a ADD CONSTRAINT a_exclusion EXCLUDE USING btree (public.f(id) WITH =);
			CREATE MATERIALIZED VIEW public.m AS SELECT 1 AS id;
			CREATE INDEX m_index ON public.m (public.f(id));
			ALTER TABLE public.z ENABLE ROW LEVEL SECURITY;`)))

		target := newDatabaseName()
		plan, err := model.Plan(pgschema.PlanOptions{DatabaseName: target})
		require.NoError(t, err)
		require.NoError(t, cluster.createDatabase(t, target, plan.CreateDatabase))
		connection := cluster.connect(t, target)
		runStatements(t, connection, slices.Concat(plan.Session, plan.PreData, []string{"INSERT INTO public.a VALUES (1)"}))
		runStepsCheckingLocks(t, connection, plan.PostData)
		runStatements(t, connection, plan.Privileges)
		runStepsCheckingLocks(t, connection, plan.Refresh)
	})
}

// TestLocksOnAncestorsOfPartitions checks the lock annotations of steps that read a partition: validating a foreign key
// that references it, building an index or exclusion constraint over a function that reads it, and refreshing a
// materialized view over it lock the tables above it too.
func TestLocksOnAncestorsOfPartitions(t *testing.T) {
	t.Parallel()
	forEachCluster(t, func(t *testing.T, cluster *cluster) {
		model := inspect(t, cluster.connect(t, createSourceDatabase(t, cluster, `
			CREATE TABLE public.root (id int, part int, PRIMARY KEY (id, part)) PARTITION BY LIST (id);
			CREATE TABLE public.middle PARTITION OF public.root FOR VALUES IN (1) PARTITION BY LIST (part);
			CREATE TABLE public.leaf PARTITION OF public.middle FOR VALUES IN (1);
			CREATE TABLE public.target (id int PRIMARY KEY);
			ALTER TABLE public.leaf ADD CONSTRAINT leaf_target FOREIGN KEY (id) REFERENCES public.target;
			CREATE TABLE public.a (id int, part int);
			ALTER TABLE public.a ADD CONSTRAINT a_middle FOREIGN KEY (id, part) REFERENCES public.middle;
			ALTER TABLE public.a ADD CONSTRAINT a_leaf FOREIGN KEY (id, part) REFERENCES public.leaf;
			CREATE FUNCTION public.f(int) RETURNS int IMMUTABLE LANGUAGE sql BEGIN ATOMIC SELECT id FROM public.middle WHERE part = $1; END;
			CREATE INDEX a_index ON public.a (public.f(id));
			ALTER TABLE public.a ADD CONSTRAINT a_exclusion EXCLUDE USING btree (public.f(id) WITH =);
			CREATE VIEW public.v AS SELECT id FROM public.middle;
			CREATE MATERIALIZED VIEW public.m_view AS SELECT id FROM public.v;
			CREATE MATERIALIZED VIEW public.m_leaf AS SELECT id FROM public.leaf WHERE id = 1;`)))

		target := newDatabaseName()
		plan, err := model.Plan(pgschema.PlanOptions{DatabaseName: target})
		require.NoError(t, err)
		require.NoError(t, cluster.createDatabase(t, target, plan.CreateDatabase))
		connection := cluster.connect(t, target)
		runStatements(t, connection, slices.Concat(plan.Session, plan.PreData, []string{
			"INSERT INTO public.target VALUES (1)",
			"INSERT INTO public.root VALUES (1, 1)",
			"INSERT INTO public.a VALUES (1, 1)",
		}))

		// A session locks the ancestors only until it has cached the bounds of the partition, so every step gets a session of
		// its own. With constraint_exclusion on, a query needs the bounds of partitions that are not partitioned themselves too.
		for _, step := range slices.Concat(plan.PostData, plan.Refresh) {
			session := cluster.connect(t, target)
			runStatements(t, session, append(plan.Session, "SET constraint_exclusion = on"))
			runStepsCheckingLocks(t, session, []pgschema.Step{step})
		}
	})
}
