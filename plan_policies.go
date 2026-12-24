// Copyright 2026 Neko Works LLC. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Proprietary

package pgschema

import (
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
)

// planPolicies creates the row-level security policies of a table. Creating a policy locks the tables its
// expressions read, and follows the constraints they rely on, such as a primary key that a GROUP BY needs.
func (p *stepPlanner) planPolicies(table *Table) {
	name := table.QualifiedName
	for _, policy := range table.RowSecurity.Policies {
		identity := table.PolicyIdentity(policy.Name)
		locks := []Lock{{name, LockAccessExclusive}}
		for _, dependency := range policy.Dependencies {
			if dependency.Kind == KindTable || dependency.Kind == KindView || dependency.Kind == KindMaterializedView {
				locks = append(locks, Lock{QualifiedName{Schema: dependency.Schema, Name: dependency.Name}, LockAccessShare})
			}
		}

		created := p.add(identity, "create", plannedStep{
			sql:   policy.createStatement(name),
			table: name,
			follows: func(planned *plannedSteps) []string {
				var establishing []string
				for _, dependency := range policy.Dependencies {
					if id, found := planned.establishingStep(dependency); found {
						establishing = append(establishing, id)
					}
				}

				return establishing
			},
			locks: locks,
		})
		if policy.Comment != nil {
			p.add(identity, "comment", plannedStep{
				sql:       fmt.Sprintf("COMMENT ON POLICY %s ON %s IS %s", pgx.Identifier{policy.Name}.Sanitize(), name, quoteLiteral(*policy.Comment)),
				table:     name,
				dependsOn: []string{created},
				locks:     []Lock{{name, LockAccessShare}},
			})
		}
	}
}

func (p *Policy) createStatement(table QualifiedName) string {
	kind := "PERMISSIVE"
	if p.Restrictive {
		kind = "RESTRICTIVE"
	}

	roles := "PUBLIC"
	if len(p.Roles) > 0 {
		quoted := make([]string, 0, len(p.Roles))
		for _, role := range p.Roles {
			quoted = append(quoted, pgx.Identifier{role}.Sanitize())
		}

		roles = strings.Join(quoted, ", ")
	}

	var statement strings.Builder
	fmt.Fprintf(&statement, "CREATE POLICY %s ON %s AS %s FOR %s TO %s", pgx.Identifier{p.Name}.Sanitize(), table, kind, p.Command, roles)
	if p.Using != "" {
		statement.WriteString(" USING (" + p.Using + ")")
	}

	if p.WithCheck != "" {
		statement.WriteString(" WITH CHECK (" + p.WithCheck + ")")
	}

	return statement.String()
}
