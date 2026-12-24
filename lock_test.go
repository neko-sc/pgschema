// Copyright 2026 Neko Works LLC. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Proprietary

package pgschema_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/neko-sc/pgschema"
)

func TestLockModeConflicts(t *testing.T) {
	t.Parallel()
	modes := []pgschema.LockMode{
		pgschema.LockAccessShare, pgschema.LockRowShare, pgschema.LockRowExclusive, pgschema.LockShareUpdateExclusive,
		pgschema.LockShare, pgschema.LockShareRowExclusive, pgschema.LockExclusive, pgschema.LockAccessExclusive,
	}

	// PostgreSQL's conflict matrix, row by row in the order of modes.
	expected := [][]bool{
		{false, false, false, false, false, false, false, true},
		{false, false, false, false, false, false, true, true},
		{false, false, false, false, true, true, true, true},
		{false, false, false, true, true, true, true, true},
		{false, false, true, true, false, true, true, true},
		{false, false, true, true, true, true, true, true},
		{false, true, true, true, true, true, true, true},
		{true, true, true, true, true, true, true, true},
	}

	for row, mode := range modes {
		for column, other := range modes {
			assert.Equal(t, expected[row][column], mode.ConflictsWith(other), "%s with %s", mode, other)
		}
	}
}

func TestStepConflicts(t *testing.T) {
	t.Parallel()
	table := pgschema.QualifiedName{Schema: "public", Name: "t"}
	other := pgschema.QualifiedName{Schema: "public", Name: "u"}
	build := func(table pgschema.QualifiedName, mode pgschema.LockMode) *pgschema.Step {
		return &pgschema.Step{Locks: []pgschema.Lock{{Table: table, Mode: mode}}}
	}

	assert.False(t, build(table, pgschema.LockShare).ConflictsWith(build(table, pgschema.LockShare)), "index builds on one table")
	assert.True(t, build(table, pgschema.LockShare).ConflictsWith(build(table, pgschema.LockAccessExclusive)))
	assert.False(t, build(table, pgschema.LockAccessExclusive).ConflictsWith(build(other, pgschema.LockAccessExclusive)), "different tables")
}
