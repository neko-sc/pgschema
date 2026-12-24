// Copyright 2026 Neko Works LLC. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Proprietary

package pgschema

import (
	"context"

	"github.com/jackc/pgx/v5"
)

func (i *inspection) inspectSchemas(ctx context.Context) error {
	rows, err := i.tx.Query(ctx, `SELECT n.oid, n.nspname, pg_catalog.pg_get_userbyid(n.nspowner), pg_catalog.obj_description(n.oid, 'pg_namespace')
		FROM pg_catalog.pg_namespace n
		WHERE `+userSchema+` AND `+notExtensionMember("pg_catalog.pg_namespace", "n.oid")+`
		ORDER BY n.nspname COLLATE "C"`)
	if err != nil {
		return err
	}

	i.model.Schemas, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (Schema, error) {
		var oid uint32
		var schema Schema
		if err := row.Scan(&oid, &schema.Name, &schema.Owner, &schema.Comment); err != nil {
			return schema, err
		}

		schema.ACL = i.acl(classNamespace, oid)
		return schema, nil
	})
	return err
}
