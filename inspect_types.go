// Copyright 2026 Neko Works LLC. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Proprietary

package pgschema

import (
	"context"

	"github.com/jackc/pgx/v5"
)

func (i *inspection) registerType(oid, arrayOID uint32, identity Identity) {
	i.objects[catalogObject{classType, oid}] = identity
	i.objects[catalogObject{classType, arrayOID}] = identity
}

func (i *inspection) inspectEnums(ctx context.Context) error {
	rows, err := i.tx.Query(ctx, `SELECT t.oid, t.typarray, n.nspname, t.typname,
			ARRAY(SELECT e.enumlabel::pg_catalog.text FROM pg_catalog.pg_enum e WHERE e.enumtypid = t.oid ORDER BY e.enumsortorder),
			pg_catalog.pg_get_userbyid(t.typowner), pg_catalog.obj_description(t.oid, 'pg_type')
		FROM pg_catalog.pg_type t
		JOIN pg_catalog.pg_namespace n ON n.oid = t.typnamespace
		WHERE t.typtype = 'e' AND `+userType+`
		ORDER BY n.nspname COLLATE "C", t.typname COLLATE "C"`)
	if err != nil {
		return err
	}

	i.model.Enums, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (Enum, error) {
		var oid, arrayOID uint32
		var enum Enum
		if err := row.Scan(&oid, &arrayOID, &enum.Schema, &enum.Name, &enum.Labels, &enum.Owner, &enum.Comment); err != nil {
			return enum, err
		}

		enum.ACL = i.acl(classType, oid)
		i.registerType(oid, arrayOID, enum.Identity())
		return enum, nil
	})
	return err
}

func (i *inspection) inspectDomains(ctx context.Context) error {
	rows, err := i.tx.Query(ctx, `SELECT t.oid, t.typarray, n.nspname, t.typname, NULLIF(pg_catalog.format_type(t.typbasetype, t.typtypmod), '???'),
			collation_namespace.nspname, domain_collation.collname, COALESCE(pg_catalog.pg_get_expr(t.typdefaultbin, 0), ''),
			pg_catalog.pg_get_userbyid(t.typowner), pg_catalog.obj_description(t.oid, 'pg_type')
		FROM pg_catalog.pg_type t
		JOIN pg_catalog.pg_namespace n ON n.oid = t.typnamespace
		JOIN pg_catalog.pg_type base ON base.oid = t.typbasetype
		LEFT JOIN pg_catalog.pg_collation domain_collation ON domain_collation.oid = t.typcollation AND t.typcollation <> base.typcollation
		LEFT JOIN pg_catalog.pg_namespace collation_namespace ON collation_namespace.oid = domain_collation.collnamespace
		WHERE t.typtype = 'd' AND `+userType+`
		ORDER BY n.nspname COLLATE "C", t.typname COLLATE "C"`)
	if err != nil {
		return err
	}

	var oids []uint32
	i.model.Domains, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (Domain, error) {
		var (
			oid, arrayOID                  uint32
			domain                         Domain
			collationSchema, collationName *string
		)

		if err := row.Scan(&oid, &arrayOID, &domain.Schema, &domain.Name, (*rendering)(&domain.BaseType), &collationSchema, &collationName,
			&domain.Default, &domain.Owner, &domain.Comment); err != nil {
			return domain, err
		}

		if collationName != nil {
			domain.Collation = &QualifiedName{Schema: *collationSchema, Name: *collationName}
		}

		domain.ACL = i.acl(classType, oid)
		i.registerType(oid, arrayOID, domain.Identity())
		oids = append(oids, oid)
		return domain, nil
	})
	if err != nil {
		return err
	}

	domains := make(map[uint32]*Domain, len(oids))
	for position, oid := range oids {
		domains[oid] = &i.model.Domains[position]
	}

	rows, err = i.tx.Query(ctx, `SELECT c.oid, c.contypid, c.conname, CASE c.contype WHEN 'c' THEN 'check' WHEN 'n' THEN 'not null' END,
			pg_catalog.pg_get_constraintdef(c.oid), c.convalidated, pg_catalog.obj_description(c.oid, 'pg_constraint')
		FROM pg_catalog.pg_constraint c
		WHERE c.contypid = ANY($1::pg_catalog.oid[])
		ORDER BY c.contypid, c.conname COLLATE "C"`, oids)
	if err != nil {
		return err
	}

	var (
		oid, domainOID uint32
		constraint     Constraint
	)

	_, err = pgx.ForEachRow(rows, []any{&oid, &domainOID, &constraint.Name, &constraint.Type, (*rendering)(&constraint.Definition),
		&constraint.Validated, &constraint.Comment,
	}, func() error {
		domain := domains[domainOID]
		i.objects[catalogObject{classConstraint, oid}] = domain.ConstraintIdentity(&constraint)
		domain.Constraints = append(domain.Constraints, constraint)
		constraint = Constraint{}
		return nil
	})
	return err
}

func (i *inspection) inspectCompositeTypes(ctx context.Context) error {
	rows, err := i.tx.Query(ctx, `SELECT t.oid, t.typarray, t.typrelid, n.nspname, t.typname,
			pg_catalog.pg_get_userbyid(t.typowner), pg_catalog.obj_description(t.oid, 'pg_type')
		FROM pg_catalog.pg_type t
		JOIN pg_catalog.pg_namespace n ON n.oid = t.typnamespace
		JOIN pg_catalog.pg_class c ON c.oid = t.typrelid
		WHERE t.typtype = 'c' AND c.relkind = 'c' AND `+userType+`
		ORDER BY n.nspname COLLATE "C", t.typname COLLATE "C"`)
	if err != nil {
		return err
	}

	var relationOIDs []uint32
	i.model.CompositeTypes, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (CompositeType, error) {
		var oid, arrayOID, relationOID uint32
		compositeType := CompositeType{Attributes: []Column{}}
		if err := row.Scan(&oid, &arrayOID, &relationOID, &compositeType.Schema, &compositeType.Name, &compositeType.Owner,
			&compositeType.Comment); err != nil {
			return compositeType, err
		}

		compositeType.ACL = i.acl(classType, oid)
		i.registerType(oid, arrayOID, compositeType.Identity())
		i.objects[catalogObject{classRelation, relationOID}] = compositeType.Identity()
		relationOIDs = append(relationOIDs, relationOID)
		return compositeType, nil
	})
	if err != nil {
		return err
	}

	for position, oid := range relationOIDs {
		compositeType := &i.model.CompositeTypes[position]
		i.relations[oid] = &relation{name: compositeType.QualifiedName, columns: &compositeType.Attributes}
	}

	return nil
}
