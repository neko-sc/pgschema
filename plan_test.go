// Copyright 2026 Neko Works LLC. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Proprietary

package pgschema_test

import (
	"cmp"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neko-sc/pgschema"
)

func TestPlanRejectsOtherFormatVersions(t *testing.T) {
	t.Parallel()
	_, err := (&pgschema.Model{FormatVersion: 1}).Plan(pgschema.PlanOptions{})
	require.EqualError(t, err, "pgschema: model has format version 1, this package plans version 2")
}

// TestPlanRejectsIncompleteTables checks that Plan reports what a decoded table lacks, and names the constraint or trigger.
func TestPlanRejectsIncompleteTables(t *testing.T) {
	t.Parallel()
	planError := func(t *testing.T, table string) error {
		t.Helper()
		var model pgschema.Model
		require.NoError(t, json.Unmarshal([]byte(`{"formatVersion": 2, "tables": [{"schema": "public", "name": "t", `+table+`}]}`), &model))
		_, err := model.Plan(pgschema.PlanOptions{})
		return err
	}

	for _, constraintType := range []pgschema.ConstraintType{pgschema.ConstraintPrimaryKey, pgschema.ConstraintUnique, pgschema.ConstraintExclusion} {
		for _, index := range []string{``, `, "index": null`, `, "index": {}`, `, "index": {"definition": ""}`} {
			require.EqualError(t, planError(t, fmt.Sprintf(`"constraints": [{"name": "c", "type": "%s", "definition": "..."%s}]`, constraintType, index)),
				fmt.Sprintf(`pgschema: %s constraint "public"."t"."c" has no index definition`, constraintType))
		}
	}

	require.EqualError(t, planError(t, `"constraints": [{"name": "c", "type": "foreign key", "definition": "..."}]`),
		`pgschema: foreign key constraint "public"."t"."c" has no referenced table`)
	require.EqualError(t, planError(t, `"clonedTriggers": [{"name": "c", "enabled": "always"}]`),
		`pgschema: step trigger "public"."t"."c" enabled state follows trigger "c", which no step creates`, "a trigger can only be cloned onto a partition")
}

func TestPlanRejectsParentCycles(t *testing.T) {
	t.Parallel()
	tableA := pgschema.QualifiedName{Schema: "public", Name: "a"}
	tableB := pgschema.QualifiedName{Schema: "public", Name: "b"}

	_, err := (&pgschema.Model{
		FormatVersion: pgschema.FormatVersion,
		Tables: []pgschema.Table{
			{QualifiedName: tableA, Partition: pgschema.Partition{Of: &pgschema.PartitionOf{Parent: tableB, Bound: "DEFAULT"}}},
			{QualifiedName: tableB, Partition: pgschema.Partition{Of: &pgschema.PartitionOf{Parent: tableA, Bound: "DEFAULT"}}},
		},
	}).Plan(pgschema.PlanOptions{})
	require.ErrorContains(t, err, "pgschema: partition cycle involving")

	selfIndex := tableA.IndexIdentity("idx")
	_, err = (&pgschema.Model{
		FormatVersion: pgschema.FormatVersion,
		Tables: []pgschema.Table{{
			QualifiedName: tableA,
			Indexes:       []pgschema.Index{{Name: "idx", Definition: "CREATE INDEX idx ON public.a (id)", Parent: &selfIndex}},
		}},
	}).Plan(pgschema.PlanOptions{})
	require.EqualError(t, err, `pgschema: inheritance cycle involving index "public"."a"."idx"`)

	indexA := tableA.IndexIdentity("idx_a")
	indexB := tableB.IndexIdentity("idx_b")
	_, err = (&pgschema.Model{
		FormatVersion: pgschema.FormatVersion,
		Tables: []pgschema.Table{
			{QualifiedName: tableA, Indexes: []pgschema.Index{{Name: "idx_a", Definition: "CREATE INDEX idx_a ON public.a (id)", Parent: &indexB}}},
			{QualifiedName: tableB, Indexes: []pgschema.Index{{Name: "idx_b", Definition: "CREATE INDEX idx_b ON public.b (id)", Parent: &indexA}}},
		},
	}).Plan(pgschema.PlanOptions{})
	require.ErrorContains(t, err, "pgschema: inheritance cycle involving")
}

// TestPlanOrder checks that every object follows its dependencies and that, of the objects that could come next, the
// smallest does, so equal models get equal plans.
func TestPlanOrder(t *testing.T) {
	t.Parallel()
	random := rand.New(rand.NewPCG(1, 2))
	for range 50 {
		types := make([]pgschema.CompositeType, 100)
		for position, name := range random.Perm(len(types)) {
			types[position] = pgschema.CompositeType{Schema: "public", Name: fmt.Sprintf("t%02d", name)}
			for range random.IntN(4) {
				if position > 0 {
					types[position].Dependencies = append(types[position].Dependencies, types[random.IntN(position)].Identity())
				}
			}
		}

		// The model lists its types by name, not in the order in which they were made to depend on each other.
		slices.SortFunc(types, func(a, b pgschema.CompositeType) int { return cmp.Compare(a.Name, b.Name) })
		plan, err := (&pgschema.Model{FormatVersion: pgschema.FormatVersion, CompositeTypes: types}).Plan(pgschema.PlanOptions{NoOwners: true})
		require.NoError(t, err)

		expected := []string{"DROP SCHEMA public"}
		placed := make(map[pgschema.Identity]bool)
		for len(placed) < len(types) {
			next := slices.IndexFunc(types, func(candidate pgschema.CompositeType) bool {
				return !placed[candidate.Identity()] && !slices.ContainsFunc(candidate.Dependencies, func(dependency pgschema.Identity) bool { return !placed[dependency] })
			})
			placed[types[next].Identity()] = true
			expected = append(expected, fmt.Sprintf("CREATE TYPE %s AS ()", types[next].QualifiedName))
		}

		require.Equal(t, expected, plan.PreData)
	}
}

// TestPlanEncoding checks that the parts of a plan that hold nothing are encoded as empty lists.
func TestPlanEncoding(t *testing.T) {
	t.Parallel()
	plan, err := (&pgschema.Model{FormatVersion: pgschema.FormatVersion}).Plan(pgschema.PlanOptions{NoOwners: true, NoPrivileges: true})
	require.NoError(t, err)
	encoded := requireEqualEncodings(t, *plan)
	require.NotContains(t, encoded, "null")
	for _, part := range []string{"postData", "privileges", "refresh", "final"} {
		require.Contains(t, encoded, `"`+part+`":[]`)
	}
}

// TestPlanSessionBelongsToThePlan checks that changing the session settings of a plan changes those of no other plan.
func TestPlanSessionBelongsToThePlan(t *testing.T) {
	t.Parallel()
	model := &pgschema.Model{FormatVersion: pgschema.FormatVersion}
	changed, err := model.Plan(pgschema.PlanOptions{})
	require.NoError(t, err)
	changed.Session[0] = "changed"

	plan, err := model.Plan(pgschema.PlanOptions{})
	require.NoError(t, err)
	require.NotContains(t, plan.Session, "changed")
}

// TestRefreshDoesNotWaitForItself checks the refresh of a materialized view with an index over a function that reads
// the same view. PostgreSQL cannot run such a refresh, but a plan that waits for itself would hang instead of failing.
func TestRefreshDoesNotWaitForItself(t *testing.T) {
	t.Parallel()
	view := pgschema.MaterializedView{Schema: "public", Name: "m", Populated: true}
	function := pgschema.Function{Schema: "public", Name: "f", Dependencies: []pgschema.Identity{view.Identity()}}
	view.Indexes = []pgschema.Index{{Name: "m_f", Dependencies: []pgschema.Identity{function.Identity()}}}

	plan, err := (&pgschema.Model{
		FormatVersion:     pgschema.FormatVersion,
		Functions:         []pgschema.Function{function},
		MaterializedViews: []pgschema.MaterializedView{view},
	}).Plan(pgschema.PlanOptions{})
	require.NoError(t, err)
	require.Len(t, plan.Refresh, 1)
	require.Empty(t, plan.Refresh[0].DependsOn)
	require.Equal(t, []pgschema.Lock{{Table: view.QualifiedName, Mode: pgschema.LockAccessExclusive}}, plan.Refresh[0].Locks)
}
