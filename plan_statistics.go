// Copyright 2026 Neko Works LLC. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Proprietary

package pgschema

import "fmt"

// planStatistics creates an extended statistics object. Altering or commenting on it locks no table.
func (p *stepPlanner) planStatistics(statistics *Statistics) {
	identity := statistics.Identity()
	created := p.add(identity, "create", plannedStep{
		sql:   statistics.Definition,
		table: statistics.Table,
		locks: []Lock{{statistics.Table, LockShareUpdateExclusive}},
	})
	if !p.options.NoOwners {
		p.add(identity, "owner", plannedStep{
			sql:       alterOwner("STATISTICS", statistics.String(), statistics.Owner),
			table:     statistics.Table,
			dependsOn: []string{created},
		})
	}

	if statistics.StatisticsTarget != nil {
		p.add(identity, "statistics target", plannedStep{
			sql:       fmt.Sprintf("ALTER STATISTICS %s SET STATISTICS %d", statistics.QualifiedName, *statistics.StatisticsTarget),
			table:     statistics.Table,
			dependsOn: []string{created},
		})
	}

	if statistics.Comment != nil {
		p.add(identity, "comment", plannedStep{
			sql:       fmt.Sprintf("COMMENT ON STATISTICS %s IS %s", statistics.QualifiedName, quoteLiteral(*statistics.Comment)),
			table:     statistics.Table,
			dependsOn: []string{created},
		})
	}
}
