// Copyright 2026 Neko Works LLC. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Proprietary

package pgschema

import (
	"context"

	"github.com/jackc/pgx/v5"
)

func (i *inspection) inspectExtensions(ctx context.Context) error {
	// Extensions created by initdb, such as plpgsql, are part of every database and never listed.
	rows, err := i.tx.Query(ctx, `SELECT e.oid, e.extname, n.nspname, e.extversion, pg_catalog.obj_description(e.oid, 'pg_extension')
		FROM pg_catalog.pg_extension e
		JOIN pg_catalog.pg_namespace n ON n.oid = e.extnamespace
		WHERE e.oid >= 16384
		ORDER BY e.extname COLLATE "C"`)
	if err != nil {
		return err
	}

	i.model.Extensions, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (Extension, error) {
		var oid uint32
		var extension Extension
		if err := row.Scan(&oid, &extension.Name, &extension.Schema, &extension.Version, &extension.Comment); err != nil {
			return extension, err
		}

		i.objects[catalogObject{classExtension, oid}] = extension.Identity()
		return extension, nil
	})
	return err
}
