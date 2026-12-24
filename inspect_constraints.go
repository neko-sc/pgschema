// Copyright 2026 Neko Works LLC. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Proprietary

package pgschema

import (
	"context"
	"maps"
	"slices"

	"github.com/jackc/pgx/v5"
)

func (i *inspection) inspectConstraints(ctx context.Context) error {
	// A partition's constraint records the parent's constraint it is attached to in conparentid, except check and not-null constraints.
	// Those are inherited (coninhcount > 0) from the check constraint of the same name or the not-null constraint of the same column.
	rows, err := i.tx.Query(ctx, `SELECT constraint_.oid, constraint_.conrelid, constraint_.conname,
			CASE constraint_.contype WHEN 'p' THEN 'primary key' WHEN 'u' THEN 'unique' WHEN 'c' THEN 'check'
				WHEN 'f' THEN 'foreign key' WHEN 'x' THEN 'exclusion' WHEN 'n' THEN 'not null' END,
			pg_catalog.pg_get_constraintdef(constraint_.oid),
			constraint_.condeferrable, constraint_.condeferred, constraint_.convalidated, constraint_.conperiod,
			parent_namespace.nspname, parent_table.relname, parent.conname,
			inherited.oid IS NOT NULL AND constraint_.conislocal AND NOT constraint_.convalidated,
			referenced_namespace.nspname, referenced.relname,
			pg_catalog.obj_description(constraint_.oid, 'pg_constraint'),
			COALESCE(index_class.oid, 0), CASE WHEN index_class.oid IS NULL THEN '' ELSE pg_catalog.pg_get_indexdef(index_class.oid) END,
			index_class.reloptions, `+indexStatisticsTargets+`, parent_index_namespace.nspname, parent_index_table.relname, parent_index_class.relname,
			pg_catalog.obj_description(index_class.oid, 'pg_class')
		FROM pg_catalog.pg_constraint constraint_
		LEFT JOIN LATERAL (SELECT inherited.oid FROM pg_catalog.pg_inherits inherits
			JOIN pg_catalog.pg_class partition ON partition.oid = inherits.inhrelid AND partition.relispartition
			JOIN pg_catalog.pg_constraint inherited ON inherited.conrelid = inherits.inhparent AND inherited.contype = constraint_.contype
			WHERE inherits.inhrelid = constraint_.conrelid AND constraint_.coninhcount > 0 AND constraint_.contype IN ('c', 'n')
				AND CASE constraint_.contype WHEN 'c' THEN inherited.conname = constraint_.conname
					ELSE (SELECT a.attname FROM pg_catalog.pg_attribute a WHERE a.attrelid = inherited.conrelid AND a.attnum = inherited.conkey[1])
						= (SELECT a.attname FROM pg_catalog.pg_attribute a WHERE a.attrelid = constraint_.conrelid AND a.attnum = constraint_.conkey[1])
				END) inherited ON true
		LEFT JOIN pg_catalog.pg_constraint parent ON parent.oid = COALESCE(NULLIF(constraint_.conparentid, 0), inherited.oid)
		LEFT JOIN pg_catalog.pg_class parent_table ON parent_table.oid = parent.conrelid
		LEFT JOIN pg_catalog.pg_namespace parent_namespace ON parent_namespace.oid = parent_table.relnamespace
		LEFT JOIN pg_catalog.pg_class referenced ON referenced.oid = constraint_.confrelid AND constraint_.contype = 'f'
		LEFT JOIN pg_catalog.pg_namespace referenced_namespace ON referenced_namespace.oid = referenced.relnamespace
		LEFT JOIN pg_catalog.pg_class index_class ON index_class.oid = constraint_.conindid AND constraint_.contype IN ('p', 'u', 'x')
		`+parentIndex+`
		WHERE constraint_.conrelid = ANY($1::pg_catalog.oid[]) AND constraint_.contype IN ('p', 'u', 'c', 'f', 'x', 'n')
			AND NOT (constraint_.contype = 'f' AND constraint_.conparentid <> 0)
		ORDER BY constraint_.conrelid, constraint_.conname COLLATE "C"`, slices.Collect(maps.Keys(i.tables)))
	if err != nil {
		return err
	}

	var (
		oid, tableOID, indexOID                              uint32
		constraint                                           Constraint
		parentSchema, parentTable, parentName                *string
		referencedSchema, referencedName                     *string
		index                                                ConstraintIndex
		statisticsColumns, statisticsTargets                 []int
		parentIndexSchema, parentIndexTable, parentIndexName *string
	)

	_, err = pgx.ForEachRow(rows, []any{&oid, &tableOID, &constraint.Name, &constraint.Type, (*rendering)(&constraint.Definition),
		&constraint.Deferrable, &constraint.InitiallyDeferred, &constraint.Validated, &constraint.WithoutOverlaps,
		&parentSchema, &parentTable, &parentName, &constraint.Local, &referencedSchema, &referencedName, &constraint.Comment,
		&indexOID, (*rendering)(&index.Definition), &index.Options, &statisticsColumns, &statisticsTargets,
		&parentIndexSchema, &parentIndexTable, &parentIndexName, &index.Comment,
	}, func() error {
		if parentName != nil {
			constraint.Parent = &Identity{Kind: KindConstraint, Schema: *parentSchema, Table: *parentTable, Name: *parentName}
		}

		if referencedName != nil {
			constraint.References = &QualifiedName{Schema: *referencedSchema, Name: *referencedName}
		}

		table := i.tables[tableOID]
		identity := table.ConstraintIdentity(&constraint)
		i.objects[catalogObject{classConstraint, oid}] = identity
		if indexOID != 0 {
			i.objects[catalogObject{classRelation, indexOID}] = identity
			index.StatisticsTargets = newIndexStatisticsTargets(statisticsColumns, statisticsTargets)
			if parentIndexName != nil {
				index.Parent = new(QualifiedName{Schema: *parentIndexSchema, Name: *parentIndexTable}.IndexIdentity(*parentIndexName))
			}

			constraint.Index = new(index)
		}

		table.Constraints = append(table.Constraints, constraint)
		constraint, index = Constraint{}, ConstraintIndex{}
		return nil
	})
	return err
}
