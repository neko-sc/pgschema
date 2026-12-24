// Copyright 2026 Neko Works LLC. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Proprietary

package pgschema

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// inspectFunctions reads functions and procedures. Aggregates are unsupported.
func (i *inspection) inspectFunctions(ctx context.Context) error {
	rows, err := i.tx.Query(ctx, `SELECT p.oid, n.nspname, p.proname, pg_catalog.pg_get_function_identity_arguments(p.oid), p.prokind = 'p',
			pg_catalog.pg_get_functiondef(p.oid), pg_catalog.pg_get_userbyid(p.proowner), pg_catalog.obj_description(p.oid, 'pg_proc')
		FROM pg_catalog.pg_proc p
		JOIN pg_catalog.pg_namespace n ON n.oid = p.pronamespace
		WHERE p.prokind <> 'a' AND `+userSchema+` AND `+notExtensionMember("pg_catalog.pg_proc", "p.oid")+`
		ORDER BY n.nspname COLLATE "C", p.proname COLLATE "C", pg_catalog.pg_get_function_identity_arguments(p.oid) COLLATE "C"`)
	if err != nil {
		return err
	}

	i.model.Functions, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (Function, error) {
		var oid uint32
		var function Function
		if err := row.Scan(&oid, &function.Schema, &function.Name, (*rendering)(&function.Arguments), &function.Procedure,
			(*rendering)(&function.Definition), &function.Owner, &function.Comment); err != nil {
			return function, err
		}

		function.ACL = i.acl(classProcedure, oid)
		i.objects[catalogObject{classProcedure, oid}] = function.Identity()
		return function, nil
	})
	return err
}
