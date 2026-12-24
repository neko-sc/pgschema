// Copyright 2026 Neko Works LLC. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Proprietary

package pgschema

import (
	"maps"
	"slices"
)

// refresh plans the steps that populate the materialized views that hold data. A refresh follows those of the
// materialized views it reads, whether its query reads them or the expressions of its indexes do, and refreshes that
// read nothing of each other may run in parallel.
func (p *stepPlanner) refresh(views []MaterializedView) ([]Step, error) {
	for position := range views {
		view := &views[position]
		if !view.Populated {
			continue
		}

		name := view.QualifiedName
		read := make(map[QualifiedName]bool)
		visited := make(map[Identity]bool)
		p.collectReadRelations(view.Dependencies, read, visited)
		for _, index := range view.Indexes {
			p.collectReadRelations(index.Dependencies, read, visited)
		}

		// A function in an index expression can read the view itself.
		delete(read, name)
		relations := slices.Collect(maps.Keys(read))
		refreshed := p.add(view.Identity(), "refresh", plannedStep{
			sql:   "REFRESH MATERIALIZED VIEW " + name.String(),
			table: name,
			follows: func(planned *plannedSteps) []string {
				var readSteps []string
				for _, relation := range relations {
					for _, step := range planned.onTable(relation) {
						readSteps = append(readSteps, step.id)
					}
				}

				return readSteps
			},
			locks: append(locksOn(relations, LockAccessShare), Lock{name, LockAccessExclusive}),
		})
		if view.ownerAfterRefresh(p.options) {
			p.add(view.Identity(), "owner", plannedStep{
				sql:       alterOwner("MATERIALIZED VIEW", name.String(), view.Owner),
				table:     name,
				dependsOn: []string{refreshed},
				locks:     []Lock{{name, LockAccessExclusive}},
			})
		}
	}

	return p.resolve()
}

// ownerAfterRefresh reports whether the view gets its owner after its refresh instead of at its creation. Without
// privileges, the plan never grants what the view's owner may need to read the relations, which the source's owner
// may read only through grants, so the role that runs the plan refreshes the view before handing it over.
func (v *MaterializedView) ownerAfterRefresh(options PlanOptions) bool {
	return v.Populated && options.NoPrivileges && !options.NoOwners
}

// collectReadRelations adds the relations that reading the given dependencies reads: tables with their partitions and
// ancestors, materialized views, and what views and functions read in turn.
func (p *stepPlanner) collectReadRelations(dependencies []Identity, read map[QualifiedName]bool, visited map[Identity]bool) {
	for _, dependency := range dependencies {
		if visited[dependency] {
			continue
		}

		visited[dependency] = true
		name := QualifiedName{Schema: dependency.Schema, Name: dependency.Name}
		switch dependency.Kind {
		case KindTable:
			for _, table := range slices.Concat(p.withPartitions(name), p.ancestors(name)) {
				read[table] = true
			}
		case KindMaterializedView:
			read[name] = true
		case KindView:
			read[name] = true
			p.collectReadRelations(p.dependencies[dependency], read, visited)
		case KindFunction, KindProcedure:
			p.collectReadRelations(p.dependencies[dependency], read, visited)
		default:
			// Other objects read no relations.
		}
	}
}
