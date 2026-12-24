// Copyright 2026 Neko Works LLC. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Proprietary

package pgschema

import (
	"context"
	"maps"
	"slices"

	"github.com/jackc/pgx/v5"
)

// indexStatisticsTargets selects, for the index aliased index_class, the positions of the columns with a statistics
// target and the targets, in two arrays.
const indexStatisticsTargets = `ARRAY(SELECT a.attnum::pg_catalog.int4 FROM pg_catalog.pg_attribute a
		WHERE a.attrelid = index_class.oid AND a.attstattarget IS NOT NULL ORDER BY a.attnum),
	ARRAY(SELECT a.attstattarget::pg_catalog.int4 FROM pg_catalog.pg_attribute a
		WHERE a.attrelid = index_class.oid AND a.attstattarget IS NOT NULL ORDER BY a.attnum)`

// newIndexStatisticsTargets pairs the arrays indexStatisticsTargets selects.
func newIndexStatisticsTargets(columns, targets []int) []IndexStatisticsTarget {
	var statisticsTargets []IndexStatisticsTarget
	for position, column := range columns {
		statisticsTargets = append(statisticsTargets, IndexStatisticsTarget{Column: column, Target: targets[position]})
	}

	return statisticsTargets
}

// parentIndex joins, for the index aliased index_class, the index of the partitioned parent it is attached to as
// parent_index_class, with its table as parent_index_table and its schema as parent_index_namespace.
const parentIndex = `LEFT JOIN pg_catalog.pg_inherits index_inherits ON index_inherits.inhrelid = index_class.oid
		LEFT JOIN pg_catalog.pg_class parent_index_class ON parent_index_class.oid = index_inherits.inhparent
		LEFT JOIN pg_catalog.pg_namespace parent_index_namespace ON parent_index_namespace.oid = parent_index_class.relnamespace
		LEFT JOIN pg_catalog.pg_index parent_index ON parent_index.indexrelid = parent_index_class.oid
		LEFT JOIN pg_catalog.pg_class parent_index_table ON parent_index_table.oid = parent_index.indrelid`

// inspectIndexes reads the indexes of tables and materialized views that do not back a constraint.
func (i *inspection) inspectIndexes(ctx context.Context) error {
	// An invalid index is left over from a failed concurrent build, except on a partitioned table that still lacks one on a partition.
	rows, err := i.tx.Query(ctx, `SELECT index_class.oid, index.indrelid, index_class.relname, pg_catalog.pg_get_indexdef(index.indexrelid),
			parent_index_namespace.nspname, parent_index_table.relname, parent_index_class.relname,
			`+indexStatisticsTargets+`, pg_catalog.obj_description(index_class.oid, 'pg_class')
		FROM pg_catalog.pg_index index
		JOIN pg_catalog.pg_class index_class ON index_class.oid = index.indexrelid
		`+parentIndex+`
		WHERE index.indrelid = ANY($1::pg_catalog.oid[]) AND (index.indisvalid OR index_class.relkind = 'I')
			AND NOT EXISTS (SELECT FROM pg_catalog.pg_constraint constraint_
				WHERE constraint_.conrelid = index.indrelid AND constraint_.conindid = index.indexrelid AND constraint_.contype IN ('p', 'u', 'x'))
		ORDER BY index.indrelid, index_class.relname COLLATE "C"`, slices.Collect(maps.Keys(i.relations)))
	if err != nil {
		return err
	}

	var (
		oid, relationOID                      uint32
		index                                 Index
		parentSchema, parentTable, parentName *string
		statisticsColumns, statisticsTargets  []int
	)

	_, err = pgx.ForEachRow(rows, []any{&oid, &relationOID, &index.Name, (*rendering)(&index.Definition), &parentSchema, &parentTable, &parentName,
		&statisticsColumns, &statisticsTargets, &index.Comment,
	}, func() error {
		if parentName != nil {
			index.Parent = new(QualifiedName{Schema: *parentSchema, Name: *parentTable}.IndexIdentity(*parentName))
		}

		index.StatisticsTargets = newIndexStatisticsTargets(statisticsColumns, statisticsTargets)
		relation := i.relations[relationOID]
		i.objects[catalogObject{classRelation, oid}] = relation.name.IndexIdentity(index.Name)
		*relation.indexes = append(*relation.indexes, index)
		index = Index{}
		return nil
	})
	return err
}
