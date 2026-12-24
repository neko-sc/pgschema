// Copyright 2026 Neko Works LLC. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Proprietary

package pgschema

import (
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
)

// aclOwner is the role that owns an object, or the role of default privileges, which grants every entry of the ACL.
type aclOwner struct {
	name string
	// role names the owner in GRANT and REVOKE: its quoted name, or CURRENT_USER for the role that runs the plan.
	role string
}

// aclOwner returns the owner of an object as its ACL names it. Without owners, the role that runs the plan owns every
// object and takes the source owner's place in its ACL.
func (o PlanOptions) aclOwner(name string) aclOwner {
	if o.NoOwners {
		return aclOwner{name: name, role: "CURRENT_USER"}
	}

	return aclOwner{name: name, role: pgx.Identifier{name}.Sanitize()}
}

// privileges renders the ACLs of objects and default privileges. They follow the data load, as in pg_dump: until then
// every object keeps the privileges it is created with, so no grant can stand in the restore's way, and default
// privileges would otherwise apply to the objects the plan creates.
func (m *Model) privileges(options PlanOptions) []string {
	statements := []string{}
	if options.NoPrivileges {
		return statements
	}

	for _, object := range m.namedObjects() {
		// GRANT and REVOKE name views and materialized views as tables.
		keyword := object.keyword
		if keyword == "VIEW" || keyword == "MATERIALIZED VIEW" {
			keyword = "TABLE"
		}

		target := keyword + " " + object.name
		if object.acl != nil {
			statements = append(statements, aclStatements("", target, options.aclOwner(object.owner), object.acl)...)
		}

		for _, column := range object.columns {
			statements = append(statements, grantStatements("", target, " ("+pgx.Identifier{column.Name}.Sanitize()+")", options.aclOwner(object.owner), column.ACL)...)
		}
	}

	for _, defaults := range m.DefaultPrivileges {
		prefix := "ALTER DEFAULT PRIVILEGES FOR ROLE " + pgx.Identifier{defaults.Role}.Sanitize() + " "
		if defaults.Schema != "" {
			prefix += "IN SCHEMA " + pgx.Identifier{defaults.Schema}.Sanitize() + " "
		}

		statements = append(statements, aclStatements(prefix, strings.ToUpper(string(defaults.ObjectType)),
			aclOwner{name: defaults.Role, role: pgx.Identifier{defaults.Role}.Sanitize()}, defaults.ACL)...)
	}

	return statements
}

// aclStatements recreate an ACL exactly. prefix is empty, or the ALTER DEFAULT PRIVILEGES clause for default
// privileges. Revoking everything from PUBLIC and the owner turns the ACL a new object starts with into an empty
// one, and every GRANT then appends its entry, so the entries end up in their original order.
func aclStatements(prefix, object string, owner aclOwner, acl []Privilege) []string {
	return append([]string{
		prefix + "REVOKE ALL ON " + object + " FROM PUBLIC",
		prefix + "REVOKE ALL ON " + object + " FROM " + owner.role,
	}, grantStatements(prefix, object, "", owner, acl)...)
}

// grantStatements grant the entries of an ACL in their order, one statement for the privileges of an entry and one
// for those with grant option. column is the column list of a column ACL, empty otherwise.
func grantStatements(prefix, object, column string, owner aclOwner, acl []Privilege) []string {
	var statements []string
	for start := 0; start < len(acl); {
		end := start + 1
		for end < len(acl) && acl[end].Grantee == acl[start].Grantee {
			end++
		}

		grantee := pgx.Identifier{acl[start].Grantee}.Sanitize()
		switch acl[start].Grantee {
		case "":
			grantee = "PUBLIC"
		case owner.name:
			grantee = owner.role
		}

		var plain, grantable []string
		for _, privilege := range acl[start:end] {
			if privilege.Grantable {
				grantable = append(grantable, privilege.Privilege+column)
			} else {
				plain = append(plain, privilege.Privilege+column)
			}
		}

		if len(plain) > 0 {
			statements = append(statements, fmt.Sprintf("%sGRANT %s ON %s TO %s", prefix, strings.Join(plain, ", "), object, grantee))
		}

		if len(grantable) > 0 {
			statements = append(statements, fmt.Sprintf("%sGRANT %s ON %s TO %s WITH GRANT OPTION", prefix, strings.Join(grantable, ", "), object, grantee))
		}

		start = end
	}

	return statements
}
