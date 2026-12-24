// Copyright 2026 Neko Works LLC. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Proprietary

package pgschema

import (
	"context"
	"maps"
	"slices"

	"github.com/jackc/pgx/v5"
)

// triggerState renders pg_trigger.tgenabled, aliased t, as a TriggerState.
const triggerState = `CASE t.tgenabled WHEN 'O' THEN 'enabled' WHEN 'D' THEN 'disabled' WHEN 'R' THEN 'replica' WHEN 'A' THEN 'always' END`

// inspectTriggers reads the triggers of tables and views. Internal triggers, such as those behind foreign keys, are part of their constraint.
func (i *inspection) inspectTriggers(ctx context.Context) error {
	rows, err := i.tx.Query(ctx, `SELECT t.oid, t.tgrelid, t.tgname, pg_catalog.pg_get_triggerdef(t.oid), `+triggerState+`,
			referenced_namespace.nspname, referenced.relname, pg_catalog.obj_description(t.oid, 'pg_trigger'),
			constraint_.conname, pg_catalog.obj_description(constraint_.oid, 'pg_constraint')
		FROM pg_catalog.pg_trigger t
		LEFT JOIN pg_catalog.pg_class referenced ON referenced.oid = t.tgconstrrelid
		LEFT JOIN pg_catalog.pg_namespace referenced_namespace ON referenced_namespace.oid = referenced.relnamespace
		LEFT JOIN pg_catalog.pg_constraint constraint_ ON constraint_.oid = t.tgconstraint
		WHERE t.tgrelid = ANY($1::pg_catalog.oid[]) AND NOT t.tgisinternal AND t.tgparentid = 0
		ORDER BY t.tgrelid, t.tgname COLLATE "C"`, slices.Collect(maps.Keys(i.relations)))
	if err != nil {
		return err
	}

	var (
		oid, relationOID                  uint32
		trigger                           Trigger
		referencedSchema, referencedName  *string
		constraintName, constraintComment *string
	)

	_, err = pgx.ForEachRow(rows, []any{&oid, &relationOID, &trigger.Name, (*rendering)(&trigger.Definition), &trigger.Enabled, &referencedSchema,
		&referencedName, &trigger.Comment, &constraintName, &constraintComment,
	}, func() error {
		if referencedName != nil {
			trigger.References = &QualifiedName{Schema: *referencedSchema, Name: *referencedName}
		}

		if constraintName != nil {
			trigger.Constraint = &TriggerConstraint{Name: *constraintName, Comment: constraintComment}
		}

		relation := i.relations[relationOID]
		i.objects[catalogObject{classTrigger, oid}] = relation.name.TriggerIdentity(trigger.Name)
		*relation.triggers = append(*relation.triggers, trigger)
		trigger = Trigger{}
		return nil
	})
	if err != nil {
		return err
	}

	rows, err = i.tx.Query(ctx, `SELECT t.tgrelid, t.tgname, CASE WHEN t.tgenabled = parent.tgenabled THEN '' ELSE `+triggerState+` END,
			COALESCE(NULLIF(constraint_.conname, t.tgname), '')
		FROM pg_catalog.pg_trigger t
		JOIN pg_catalog.pg_trigger parent ON parent.oid = t.tgparentid
		LEFT JOIN pg_catalog.pg_constraint constraint_ ON constraint_.oid = t.tgconstraint
		WHERE t.tgrelid = ANY($1::pg_catalog.oid[]) AND NOT t.tgisinternal AND (t.tgenabled <> parent.tgenabled OR constraint_.conname <> t.tgname)
		ORDER BY t.tgrelid, t.tgname COLLATE "C"`, slices.Collect(maps.Keys(i.tables)))
	if err != nil {
		return err
	}

	var clone ClonedTrigger
	_, err = pgx.ForEachRow(rows, []any{&relationOID, &clone.Name, &clone.Enabled, &clone.Constraint}, func() error {
		table := i.tables[relationOID]
		table.ClonedTriggers = append(table.ClonedTriggers, clone)
		clone = ClonedTrigger{}
		return nil
	})
	return err
}
