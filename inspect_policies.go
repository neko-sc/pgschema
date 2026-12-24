// Copyright 2026 Neko Works LLC. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Proprietary

package pgschema

import (
	"context"
	"maps"
	"slices"

	"github.com/jackc/pgx/v5"
)

func (i *inspection) inspectPolicies(ctx context.Context) error {
	rows, err := i.tx.Query(ctx, `SELECT p.oid, p.polrelid, p.polname, NOT p.polpermissive,
			CASE p.polcmd WHEN '*' THEN 'ALL' WHEN 'r' THEN 'SELECT' WHEN 'a' THEN 'INSERT' WHEN 'w' THEN 'UPDATE' WHEN 'd' THEN 'DELETE' END,
			ARRAY(SELECT pg_catalog.pg_get_userbyid(role.oid)::pg_catalog.text FROM pg_catalog.unnest(p.polroles) role(oid)
				WHERE role.oid <> 0 ORDER BY pg_catalog.pg_get_userbyid(role.oid) COLLATE "C"),
			CASE WHEN p.polqual IS NULL THEN '' ELSE pg_catalog.pg_get_expr(p.polqual, p.polrelid) END,
			CASE WHEN p.polwithcheck IS NULL THEN '' ELSE pg_catalog.pg_get_expr(p.polwithcheck, p.polrelid) END,
			pg_catalog.obj_description(p.oid, 'pg_policy')
		FROM pg_catalog.pg_policy p
		WHERE p.polrelid = ANY($1::pg_catalog.oid[])
		ORDER BY p.polrelid, p.polname COLLATE "C"`, slices.Collect(maps.Keys(i.tables)))
	if err != nil {
		return err
	}

	var (
		oid, tableOID uint32
		policy        Policy
	)

	_, err = pgx.ForEachRow(rows, []any{&oid, &tableOID, &policy.Name, &policy.Restrictive, &policy.Command, &policy.Roles,
		(*rendering)(&policy.Using), (*rendering)(&policy.WithCheck), &policy.Comment,
	}, func() error {
		// The JSON form omits an empty list, so PUBLIC must be nil for a decoded model to equal an inspected one.
		if len(policy.Roles) == 0 {
			policy.Roles = nil
		}

		table := i.tables[tableOID]
		i.objects[catalogObject{classPolicy, oid}] = table.PolicyIdentity(policy.Name)
		table.RowSecurity.Policies = append(table.RowSecurity.Policies, policy)
		policy = Policy{}
		return nil
	})
	return err
}
