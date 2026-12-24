// Copyright 2026 Neko Works LLC. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Proprietary

package pgschema

import "slices"

type LockMode string

// Table lock modes, from weakest to strongest.
const (
	LockAccessShare          LockMode = "ACCESS SHARE"
	LockRowShare             LockMode = "ROW SHARE"
	LockRowExclusive         LockMode = "ROW EXCLUSIVE"
	LockShareUpdateExclusive LockMode = "SHARE UPDATE EXCLUSIVE"
	LockShare                LockMode = "SHARE"
	LockShareRowExclusive    LockMode = "SHARE ROW EXCLUSIVE"
	LockExclusive            LockMode = "EXCLUSIVE"
	LockAccessExclusive      LockMode = "ACCESS EXCLUSIVE"
)

var lockConflicts = map[LockMode][]LockMode{
	LockAccessShare:          {LockAccessExclusive},
	LockRowShare:             {LockExclusive, LockAccessExclusive},
	LockRowExclusive:         {LockShare, LockShareRowExclusive, LockExclusive, LockAccessExclusive},
	LockShareUpdateExclusive: {LockShareUpdateExclusive, LockShare, LockShareRowExclusive, LockExclusive, LockAccessExclusive},
	LockShare:                {LockRowExclusive, LockShareUpdateExclusive, LockShareRowExclusive, LockExclusive, LockAccessExclusive},
	LockShareRowExclusive:    {LockRowExclusive, LockShareUpdateExclusive, LockShare, LockShareRowExclusive, LockExclusive, LockAccessExclusive},
	LockExclusive:            {LockRowShare, LockRowExclusive, LockShareUpdateExclusive, LockShare, LockShareRowExclusive, LockExclusive, LockAccessExclusive},
	LockAccessExclusive: {
		LockAccessShare, LockRowShare, LockRowExclusive, LockShareUpdateExclusive, LockShare, LockShareRowExclusive, LockExclusive, LockAccessExclusive,
	},
}

func (m LockMode) ConflictsWith(other LockMode) bool {
	return slices.Contains(lockConflicts[m], other)
}

// Lock is a lock a step takes on a table. Locks the step takes on an index are reported on the index's table.
type Lock struct {
	Table QualifiedName `json:"table"`
	Mode  LockMode      `json:"mode"`
}

// ConflictsWith reports whether the two steps take conflicting locks, so a consumer must not run them at the same time.
func (s *Step) ConflictsWith(other *Step) bool {
	for _, lock := range s.Locks {
		for _, otherLock := range other.Locks {
			if lock.Table == otherLock.Table && lock.Mode.ConflictsWith(otherLock.Mode) {
				return true
			}
		}
	}

	return false
}
