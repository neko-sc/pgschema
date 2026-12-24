// Copyright 2026 Neko Works LLC. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Proprietary

package pgschema

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// inspectSequences reads standalone sequences. Identity sequences are read with their column.
func (i *inspection) inspectSequences(ctx context.Context) error {
	rows, err := i.tx.Query(ctx, `SELECT c.oid, n.nspname, c.relname, pg_catalog.format_type(s.seqtypid, NULL),
			s.seqstart, s.seqincrement, s.seqmin, s.seqmax, s.seqcache, s.seqcycle, c.relpersistence = 'u',
			owner.relname, owner_column.attname, pg_catalog.pg_get_userbyid(c.relowner), pg_catalog.obj_description(c.oid, 'pg_class')
		FROM pg_catalog.pg_class c
		JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
		JOIN pg_catalog.pg_sequence s ON s.seqrelid = c.oid
		LEFT JOIN pg_catalog.pg_depend owned_by ON owned_by.classid = 'pg_catalog.pg_class'::pg_catalog.regclass AND owned_by.objid = c.oid
			AND owned_by.refclassid = 'pg_catalog.pg_class'::pg_catalog.regclass AND owned_by.refobjsubid > 0 AND owned_by.deptype = 'a'
		LEFT JOIN pg_catalog.pg_class owner ON owner.oid = owned_by.refobjid
		LEFT JOIN pg_catalog.pg_attribute owner_column ON owner_column.attrelid = owned_by.refobjid AND owner_column.attnum = owned_by.refobjsubid
		WHERE c.relkind = 'S' AND `+userRelation+`
			AND NOT EXISTS (SELECT FROM pg_catalog.pg_depend identity
				WHERE identity.classid = 'pg_catalog.pg_class'::pg_catalog.regclass AND identity.objid = c.oid AND identity.deptype = 'i')
		ORDER BY n.nspname COLLATE "C", c.relname COLLATE "C"`)
	if err != nil {
		return err
	}

	i.model.Sequences, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (Sequence, error) {
		var (
			oid                     uint32
			sequence                Sequence
			ownerTable, ownerColumn *string
		)

		if err := row.Scan(&oid, &sequence.Schema, &sequence.Name, &sequence.DataType, &sequence.Start, &sequence.Increment, &sequence.Minimum,
			&sequence.Maximum, &sequence.Cache, &sequence.Cycle, &sequence.Unlogged, &ownerTable, &ownerColumn, &sequence.Owner, &sequence.Comment); err != nil {
			return sequence, err
		}

		if ownerTable != nil {
			sequence.OwnedBy = &ColumnReference{Table: *ownerTable, Column: *ownerColumn}
		}

		sequence.ACL = i.acl(classRelation, oid)
		i.objects[catalogObject{classRelation, oid}] = sequence.Identity()
		return sequence, nil
	})
	return err
}
