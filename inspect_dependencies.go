// Copyright 2026 Neko Works LLC. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Proprietary

package pgschema

import (
	"context"
	"slices"

	"github.com/jackc/pgx/v5"
)

// inspectDependencies records, for every model object, the model objects it depends on according to the normal
// dependencies in pg_depend. Dependencies on objects of an extension are recorded as dependencies on the extension.
func (i *inspection) inspectDependencies(ctx context.Context) error {
	// The array types and row types of an extension's types and relations are members of it too.
	rows, err := i.tx.Query(ctx, `SELECT member.classid, member.objid, member.refobjid FROM pg_catalog.pg_depend member
		WHERE member.deptype = 'e' AND member.refclassid = 'pg_catalog.pg_extension'::pg_catalog.regclass`)
	if err != nil {
		return err
	}

	var classID, objectID, extensionOID uint32
	if _, err := pgx.ForEachRow(rows, []any{&classID, &objectID, &extensionOID}, func() error {
		extension, found := i.objects[catalogObject{classExtension, extensionOID}]
		if _, mapped := i.objects[catalogObject{classID, objectID}]; found && !mapped {
			i.objects[catalogObject{classID, objectID}] = extension
		}

		return nil
	}); err != nil {
		return err
	}

	rows, err = i.tx.Query(ctx, `SELECT DISTINCT dependency.classid, dependency.objid, dependency.refclassid, dependency.refobjid
		FROM pg_catalog.pg_depend dependency
		WHERE dependency.deptype = 'n' AND dependency.objid >= 16384`)
	if err != nil {
		return err
	}

	dependencies := make(map[Identity][]Identity)
	var referencedClassID, referencedObjectID uint32
	if _, err := pgx.ForEachRow(rows, []any{&classID, &objectID, &referencedClassID, &referencedObjectID}, func() error {
		owner, ownerFound := i.objects[catalogObject{classID, objectID}]
		referenced, referencedFound := i.objects[catalogObject{referencedClassID, referencedObjectID}]
		if ownerFound && referencedFound && referenced != owner && !referenced.contains(owner) {
			dependencies[owner] = append(dependencies[owner], referenced)
		}

		return nil
	}); err != nil {
		return err
	}

	assign := func(target *[]Identity, owner Identity) {
		*target = dependencies[owner]
		slices.SortFunc(*target, compareIdentities)
		*target = slices.Compact(*target)
	}

	model := i.model
	for position := range model.Extensions {
		extension := &model.Extensions[position]
		assign(&extension.Dependencies, extension.Identity())
	}

	for position := range model.Domains {
		domain := &model.Domains[position]
		assign(&domain.Dependencies, domain.Identity())
		for constraintPosition := range domain.Constraints {
			constraint := &domain.Constraints[constraintPosition]
			assign(&constraint.Dependencies, domain.ConstraintIdentity(constraint))
		}
	}

	for position := range model.CompositeTypes {
		compositeType := &model.CompositeTypes[position]
		assign(&compositeType.Dependencies, compositeType.Identity())
	}

	for position := range model.Functions {
		function := &model.Functions[position]
		assign(&function.Dependencies, function.Identity())
	}

	for position := range model.Sequences {
		sequence := &model.Sequences[position]
		assign(&sequence.Dependencies, sequence.Identity())
	}

	for _, table := range i.tables {
		assign(&table.Dependencies, table.Identity())
		for position := range table.Constraints {
			constraint := &table.Constraints[position]
			assign(&constraint.Dependencies, table.ConstraintIdentity(constraint))
		}

		for position := range table.RowSecurity.Policies {
			policy := &table.RowSecurity.Policies[position]
			assign(&policy.Dependencies, table.PolicyIdentity(policy.Name))
		}
	}

	for position := range model.Views {
		view := &model.Views[position]
		assign(&view.Dependencies, view.Identity())
	}

	for position := range model.MaterializedViews {
		view := &model.MaterializedViews[position]
		assign(&view.Dependencies, view.Identity())
	}

	for _, relation := range i.relations {
		if relation.indexes != nil {
			for position := range *relation.indexes {
				index := &(*relation.indexes)[position]
				assign(&index.Dependencies, relation.name.IndexIdentity(index.Name))
			}
		}

		if relation.triggers != nil {
			for position := range *relation.triggers {
				trigger := &(*relation.triggers)[position]
				assign(&trigger.Dependencies, relation.name.TriggerIdentity(trigger.Name))
			}
		}
	}

	for position := range model.Statistics {
		statistics := &model.Statistics[position]
		assign(&statistics.Dependencies, statistics.Identity())
	}

	return nil
}

// contains reports whether the object is the table, view, materialized view or domain that the other object belongs
// to, such as the table of a constraint. Such dependencies are implied by the identity and not recorded.
func (i Identity) contains(other Identity) bool {
	switch i.Kind {
	case KindTable, KindView, KindMaterializedView, KindType:
		return i.Schema == other.Schema && i.Name == other.Table
	default:
		return false
	}
}
