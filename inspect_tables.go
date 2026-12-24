// Copyright 2026 Neko Works LLC. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Proprietary

package pgschema

import (
	"context"

	"github.com/jackc/pgx/v5"
)

func (i *inspection) inspectTables(ctx context.Context) error {
	rows, err := i.tx.Query(ctx, `SELECT c.oid, c.reltype, rowtype.typarray, n.nspname, c.relname,
			CASE WHEN c.relkind = 'p' THEN pg_catalog.pg_get_partkeydef(c.oid) ELSE '' END,
			parent_namespace.nspname, parent.relname, CASE WHEN c.relispartition THEN pg_catalog.pg_get_expr(c.relpartbound, c.oid) ELSE '' END,
			c.relpersistence = 'u', COALESCE(am.amname, ''), c.reloptions, toast.reloptions,
			CASE c.relreplident WHEN 'd' THEN 'default' WHEN 'n' THEN 'nothing' WHEN 'f' THEN 'full' WHEN 'i' THEN 'index' END,
			COALESCE((SELECT index_class.relname FROM pg_catalog.pg_index index
				JOIN pg_catalog.pg_class index_class ON index_class.oid = index.indexrelid
				WHERE index.indrelid = c.oid AND index.indisreplident), ''),
			c.relrowsecurity, c.relforcerowsecurity,
			COALESCE((SELECT index_class.relname FROM pg_catalog.pg_index index
				JOIN pg_catalog.pg_class index_class ON index_class.oid = index.indexrelid
				WHERE index.indrelid = c.oid AND index.indisclustered), ''),
			pg_catalog.pg_get_userbyid(c.relowner), pg_catalog.obj_description(c.oid, 'pg_class')
		FROM pg_catalog.pg_class c
		JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
		JOIN pg_catalog.pg_type rowtype ON rowtype.oid = c.reltype
		LEFT JOIN pg_catalog.pg_am am ON am.oid = c.relam
		LEFT JOIN pg_catalog.pg_class toast ON toast.oid = c.reltoastrelid
		LEFT JOIN pg_catalog.pg_inherits inherits ON inherits.inhrelid = c.oid AND c.relispartition
		LEFT JOIN pg_catalog.pg_class parent ON parent.oid = inherits.inhparent
		LEFT JOIN pg_catalog.pg_namespace parent_namespace ON parent_namespace.oid = parent.relnamespace
		WHERE c.relkind IN ('r', 'p') AND `+userRelation+`
		ORDER BY n.nspname COLLATE "C", c.relname COLLATE "C"`)
	if err != nil {
		return err
	}

	var oids []uint32
	i.model.Tables, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (Table, error) {
		var (
			oid, rowType, arrayType  uint32
			parentSchema, parentName *string
			partitionBound           string
		)

		table := Table{Columns: []Column{}}
		if err := row.Scan(&oid, &rowType, &arrayType, &table.Schema, &table.Name, (*rendering)(&table.Partition.Key), &parentSchema, &parentName,
			(*rendering)(&partitionBound), &table.Unlogged, &table.AccessMethod, &table.Options, &table.Toast.Options, &table.ReplicaIdentity.Mode,
			&table.ReplicaIdentity.Index, &table.RowSecurity.Enabled, &table.RowSecurity.Forced, &table.ClusterIndex, &table.Owner,
			&table.Comment); err != nil {
			return table, err
		}

		if parentName != nil {
			table.Partition.Of = &PartitionOf{Parent: QualifiedName{Schema: *parentSchema, Name: *parentName}, Bound: partitionBound}
		}

		table.ACL = i.acl(classRelation, oid)
		oids = append(oids, oid)
		i.objects[catalogObject{classRelation, oid}] = table.Identity()
		i.registerType(rowType, arrayType, table.Identity())
		return table, nil
	})
	if err != nil {
		return err
	}

	i.tables = make(map[uint32]*Table, len(oids))
	for position, oid := range oids {
		table := &i.model.Tables[position]
		i.tables[oid] = table
		i.relations[oid] = &relation{name: table.QualifiedName, columns: &table.Columns, indexes: &table.Indexes, triggers: &table.Triggers}
	}

	return nil
}
