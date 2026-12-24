// Copyright 2026 Neko Works LLC. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Proprietary

package pgschema

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// privilegeTarget addresses an ACL: a catalog object, or a column of a relation.
type privilegeTarget struct {
	catalogObject
	column int32
}

func (i *inspection) inspectPrivileges(ctx context.Context) error {
	// aclexplode lists the entries of an ACL in their order; an empty ACL yields one row without a privilege.
	rows, err := i.tx.Query(ctx, `SELECT a.class::pg_catalog.oid, a.object, a.subobject::pg_catalog.int4,
			CASE WHEN grant_.grantee <> 0 THEN pg_catalog.pg_get_userbyid(grant_.grantee)::pg_catalog.text ELSE '' END,
			COALESCE(pg_catalog.pg_get_userbyid(grant_.grantor)::pg_catalog.text, ''), grant_.privilege_type, COALESCE(grant_.is_grantable, false)
		FROM (`+userACLs+`) a
		LEFT JOIN LATERAL pg_catalog.aclexplode(a.acl) WITH ORDINALITY grant_(grantor, grantee, privilege_type, is_grantable, position) ON true
		ORDER BY a.class, a.object, a.subobject, grant_.position`)
	if err != nil {
		return err
	}

	i.privileges = make(map[privilegeTarget][]Privilege)
	var (
		target        privilegeTarget
		privilege     Privilege
		privilegeType *string
	)

	_, err = pgx.ForEachRow(rows, []any{&target.class, &target.object, &target.column, &privilege.Grantee, &privilege.Grantor, &privilegeType,
		&privilege.Grantable,
	}, func() error {
		if privilegeType == nil {
			i.privileges[target] = []Privilege{}
			return nil
		}

		privilege.Privilege = *privilegeType
		i.privileges[target] = append(i.privileges[target], privilege)
		return nil
	})
	return err
}

// acl returns the ACL of a catalog object, nil if it has its default privileges.
func (i *inspection) acl(class, object uint32) []Privilege {
	return i.privileges[privilegeTarget{catalogObject: catalogObject{class, object}}]
}

func (i *inspection) inspectDefaultPrivileges(ctx context.Context) error {
	rows, err := i.tx.Query(ctx, `SELECT d.oid, pg_catalog.pg_get_userbyid(d.defaclrole), COALESCE(n.nspname, ''),
			CASE d.defaclobjtype WHEN 'r' THEN 'tables' WHEN 'S' THEN 'sequences' WHEN 'f' THEN 'functions' WHEN 'T' THEN 'types' WHEN 'n' THEN 'schemas'
				WHEN 'L' THEN 'large objects' END
		FROM pg_catalog.pg_default_acl d
		LEFT JOIN pg_catalog.pg_namespace n ON n.oid = d.defaclnamespace
		ORDER BY pg_catalog.pg_get_userbyid(d.defaclrole) COLLATE "C", n.nspname COLLATE "C" NULLS FIRST, d.defaclobjtype`)
	if err != nil {
		return err
	}

	i.model.DefaultPrivileges, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (DefaultPrivileges, error) {
		var oid uint32
		var defaultPrivileges DefaultPrivileges
		if err := row.Scan(&oid, &defaultPrivileges.Role, &defaultPrivileges.Schema, &defaultPrivileges.ObjectType); err != nil {
			return defaultPrivileges, err
		}

		defaultPrivileges.ACL = i.acl(classDefaultACL, oid)
		if defaultPrivileges.ACL == nil {
			return defaultPrivileges, errors.New("schema changed during inspection: default privileges were added")
		}

		return defaultPrivileges, nil
	})
	return err
}
