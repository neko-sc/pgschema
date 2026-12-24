// Copyright 2026 Neko Works LLC. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Proprietary

package pgschema

import (
	"fmt"

	"github.com/jackc/pgx/v5"
)

// triggerActions are the ALTER TABLE actions that set a trigger's enabled state.
var triggerActions = map[TriggerState]string{
	TriggerEnabled:  "ENABLE",
	TriggerDisabled: "DISABLE",
	TriggerReplica:  "ENABLE REPLICA",
	TriggerAlways:   "ENABLE ALWAYS",
}

// planTriggers creates the triggers of a table and adjusts those it inherits. A trigger on a partitioned table is
// cloned onto every partition.
func (p *stepPlanner) planTriggers(table *Table) {
	p.planRelationTriggers(table.QualifiedName, table.Triggers, p.withPartitions(table.QualifiedName))
	p.planClonedTriggers(table)
}

// planRelationTriggers creates the triggers of a table or view and sets their enabled state, which applies to the
// relations in locked: the relation and its partitions.
func (p *stepPlanner) planRelationTriggers(relation QualifiedName, triggers []Trigger, locked []QualifiedName) {
	for _, trigger := range triggers {
		identity := relation.TriggerIdentity(trigger.Name)
		locks := locksOn(locked, LockShareRowExclusive)
		if trigger.References != nil {
			locks = append(locks, Lock{*trigger.References, LockAccessShare})
		}

		created := p.add(identity, "create", plannedStep{
			sql:   trigger.Definition,
			table: relation,
			locks: locks,
		})
		p.established[identity] = created
		if trigger.Enabled != TriggerEnabled {
			p.established[identity] = p.add(identity, "enabled state", plannedStep{
				sql:       fmt.Sprintf("ALTER TABLE %s %s TRIGGER %s", relation, triggerActions[trigger.Enabled], pgx.Identifier{trigger.Name}.Sanitize()),
				table:     relation,
				dependsOn: []string{created},
				locks:     locksOn(locked, LockShareRowExclusive),
			})
		}

		if trigger.Comment != nil {
			p.add(identity, "comment", plannedStep{
				sql:       fmt.Sprintf("COMMENT ON TRIGGER %s ON %s IS %s", pgx.Identifier{trigger.Name}.Sanitize(), relation, quoteLiteral(*trigger.Comment)),
				table:     relation,
				dependsOn: []string{created},
				locks:     []Lock{{relation, LockAccessShare}},
			})
		}

		if trigger.Constraint == nil {
			continue
		}

		named := created
		if trigger.Constraint.Name != trigger.Name {
			named = p.planTriggerConstraintName(relation, trigger.Name, trigger.Constraint.Name)
		}

		if trigger.Constraint.Comment != nil {
			p.add(identity, "constraint comment", plannedStep{
				sql: fmt.Sprintf("COMMENT ON CONSTRAINT %s ON %s IS %s", pgx.Identifier{trigger.Constraint.Name}.Sanitize(), relation,
					quoteLiteral(*trigger.Constraint.Comment)),
				table:     relation,
				dependsOn: []string{named},
				locks:     []Lock{{relation, LockAccessShare}},
			})
		}
	}
}

// planClonedTriggers sets what a partition's cloned triggers do not take from the parent's. Setting the enabled state
// also sets that of the partition's own partitions, so it must follow the statement that set the parent's state.
func (p *stepPlanner) planClonedTriggers(table *Table) {
	for _, clone := range table.ClonedTriggers {
		identity := table.TriggerIdentity(clone.Name)
		if clone.Constraint != "" {
			p.planTriggerConstraintName(table.QualifiedName, clone.Name, clone.Constraint)
		}

		if clone.Enabled != "" {
			p.established[identity] = p.add(identity, "enabled state", plannedStep{
				sql:   fmt.Sprintf("ALTER TABLE %s %s TRIGGER %s", table.QualifiedName, triggerActions[clone.Enabled], pgx.Identifier{clone.Name}.Sanitize()),
				table: table.QualifiedName,
				after: []Identity{p.parents[table.QualifiedName].TriggerIdentity(clone.Name)},
				locks: locksOn(p.withPartitions(table.QualifiedName), LockShareRowExclusive),
			})
		}
	}
}

// planTriggerConstraintName renames the constraint behind a constraint trigger, which gets the name of the trigger
// when the trigger is created. Each clone on a partition has a constraint of its own.
func (p *stepPlanner) planTriggerConstraintName(relation QualifiedName, trigger, constraint string) string {
	identity := relation.TriggerIdentity(trigger)
	return p.add(identity, "constraint name", plannedStep{
		sql: fmt.Sprintf("ALTER TABLE ONLY %s RENAME CONSTRAINT %s TO %s", relation, pgx.Identifier{trigger}.Sanitize(),
			pgx.Identifier{constraint}.Sanitize()),
		table: relation,
		after: []Identity{identity},
		locks: []Lock{{relation, LockAccessExclusive}},
	})
}
