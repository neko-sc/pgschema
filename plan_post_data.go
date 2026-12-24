// Copyright 2026 Neko Works LLC. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Proprietary

package pgschema

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

// stepPlanner plans a list of steps: PostData or Refresh.
type stepPlanner struct {
	options PlanOptions
	// parents maps every partition to its parent, and partitions every parent to its partitions.
	parents    map[QualifiedName]QualifiedName
	partitions map[QualifiedName][]QualifiedName
	// dependencies holds the dependencies of views and functions, through which materialized views read tables.
	dependencies map[Identity][]Identity
	plannedSteps
}

type plannedSteps struct {
	steps []*plannedStep
	// established maps constraints and indexes, also those behind constraints, to the step that creates them, and triggers to the step that sets their state.
	established map[Identity]string
	// inherited maps a partition's constraints, indexes and cloned triggers to their parents, whose step establishes those that no step does.
	inherited map[Identity]Identity
}

// plannedStep is a step whose dependencies are resolved to step IDs once every step is planned, so no step depends on
// the order in which steps are planned.
type plannedStep struct {
	id    string
	sql   string
	table QualifiedName
	locks []Lock
	// dependsOn lists steps by ID.
	dependsOn []string
	// after lists objects whose establishing step must finish first.
	after []Identity
	// follows returns further steps that must finish first, found among all planned steps.
	follows func(planned *plannedSteps) []string
	// index marks steps that build or attach an index, or turn one into a constraint.
	index bool
}

func (m *Model) newStepPlanner(options PlanOptions) *stepPlanner {
	planner := &stepPlanner{
		options:      options,
		parents:      make(map[QualifiedName]QualifiedName),
		partitions:   make(map[QualifiedName][]QualifiedName),
		dependencies: make(map[Identity][]Identity),
		established:  make(map[Identity]string),
		inherited:    make(map[Identity]Identity),
	}

	for position := range m.Tables {
		table := &m.Tables[position]
		if partition := table.Partition.Of; partition != nil {
			planner.parents[table.QualifiedName] = partition.Parent
			planner.partitions[partition.Parent] = append(planner.partitions[partition.Parent], table.QualifiedName)
		}
	}

	for position := range m.Tables {
		table := &m.Tables[position]
		for position := range table.Constraints {
			constraint := &table.Constraints[position]
			if constraint.Parent != nil {
				planner.inherited[table.ConstraintIdentity(constraint)] = *constraint.Parent
			}

			if constraint.Index != nil && constraint.Index.Parent != nil {
				planner.inherited[table.IndexIdentity(constraint.Name)] = *constraint.Index.Parent
			}
		}

		for _, index := range table.Indexes {
			if index.Parent != nil {
				planner.inherited[table.IndexIdentity(index.Name)] = *index.Parent
			}
		}

		for _, trigger := range table.Triggers {
			for _, partition := range planner.withPartitions(table.QualifiedName)[1:] {
				planner.inherited[partition.TriggerIdentity(trigger.Name)] = planner.parents[partition].TriggerIdentity(trigger.Name)
			}
		}
	}

	for _, view := range m.Views {
		planner.dependencies[view.Identity()] = view.Dependencies
	}

	for _, function := range m.Functions {
		planner.dependencies[function.Identity()] = function.Dependencies
	}

	return planner
}

func (m *Model) postData(options PlanOptions) ([]Step, error) {
	planner := m.newStepPlanner(options)
	for position := range m.Tables {
		table := &m.Tables[position]
		planner.planIndexes(table)
		planner.planAttachments(table)
		planner.planForeignKeys(table)
		planner.planInvalidConstraints(table)
		planner.planTableSettings(table)
		planner.planTriggers(table)
		planner.planPolicies(table)
	}

	for position := range m.Views {
		view := &m.Views[position]
		planner.planRelationTriggers(view.QualifiedName, view.Triggers, []QualifiedName{view.QualifiedName})
	}

	for position := range m.MaterializedViews {
		view := &m.MaterializedViews[position]
		planner.planRelationIndexes(view.QualifiedName, view.Indexes)
		planner.planCluster(view.Identity(), "ALTER MATERIALIZED VIEW "+view.String(), view.QualifiedName, view.ClusterIndex)
	}

	for position := range m.Statistics {
		planner.planStatistics(&m.Statistics[position])
	}

	for position := range m.Domains {
		planner.planDomainConstraints(&m.Domains[position])
	}

	return planner.resolve()
}

func (s *plannedSteps) add(identity Identity, action string, step plannedStep) string {
	step.id = identity.String() + " " + action
	s.steps = append(s.steps, &step)
	return step.id
}

// establishingStep returns the step that establishes the object, or the object it comes from.
func (s *plannedSteps) establishingStep(identity Identity) (string, bool) {
	for {
		if id, found := s.established[identity]; found {
			return id, true
		}

		parent, found := s.inherited[identity]
		if !found {
			return "", false
		}

		identity = parent
	}
}

// inheritingSteps returns the steps that establish objects which come, through any number of parents, from the object.
func (s *plannedSteps) inheritingSteps(ancestor Identity) []string {
	var steps []string
	for identity, id := range s.established {
		for parent, found := s.inherited[identity]; found; parent, found = s.inherited[parent] {
			if parent == ancestor {
				steps = append(steps, id)
				break
			}
		}
	}

	return steps
}

func (s *plannedSteps) onTable(table QualifiedName) []*plannedStep {
	var steps []*plannedStep
	for _, step := range s.steps {
		if step.table == table {
			steps = append(steps, step)
		}
	}

	return steps
}

// resolve turns the planned steps into steps that depend on step IDs, in a valid serial order.
func (p *stepPlanner) resolve() ([]Step, error) {
	steps := make(map[string]*Step, len(p.steps))
	ids := make([]string, 0, len(p.steps))
	for _, planned := range p.steps {
		dependsOn := slices.Clone(planned.dependsOn)
		for _, identity := range planned.after {
			id, found := p.establishingStep(identity)
			if !found {
				return nil, fmt.Errorf("pgschema: step %s follows %s, which no step creates", planned.id, identity)
			}

			dependsOn = append(dependsOn, id)
		}

		if planned.follows != nil {
			dependsOn = append(dependsOn, planned.follows(&p.plannedSteps)...)
		}

		slices.Sort(dependsOn)

		locks := slices.Clone(planned.locks)
		slices.SortFunc(locks, func(a, b Lock) int {
			return cmp.Or(cmp.Compare(a.Table.Schema, b.Table.Schema), cmp.Compare(a.Table.Name, b.Table.Name), cmp.Compare(a.Mode, b.Mode))
		})

		steps[planned.id] = &Step{
			ID:        planned.id,
			SQL:       planned.sql,
			DependsOn: slices.Compact(dependsOn),
			Table:     planned.table,
			Locks:     slices.Compact(locks),
		}
		ids = append(ids, planned.id)
	}

	order, err := topologicalOrder(ids, func(id string) []string { return steps[id].DependsOn }, cmp.Compare, func(id string) string { return id })
	if err != nil {
		return nil, err
	}

	ordered := make([]Step, 0, len(order))
	for _, id := range order {
		ordered = append(ordered, *steps[id])
	}

	return ordered, nil
}

// withPartitions returns the table followed by all of its partitions, recursively.
func (p *stepPlanner) withPartitions(table QualifiedName) []QualifiedName {
	tables := []QualifiedName{table}
	for _, partition := range p.partitions[table] {
		tables = append(tables, p.withPartitions(partition)...)
	}

	return tables
}

// ancestors returns the parent of a partition, that table's own parent, and so on. A query that reads a partition may
// lock them all in ACCESS SHARE mode, because the bounds of a partition include those of its ancestors.
func (p *stepPlanner) ancestors(table QualifiedName) []QualifiedName {
	var ancestors []QualifiedName
	for parent, found := p.parents[table]; found; parent, found = p.parents[parent] {
		ancestors = append(ancestors, parent)
	}

	return ancestors
}

func locksOn(tables []QualifiedName, mode LockMode) []Lock {
	locks := make([]Lock, 0, len(tables))
	for _, table := range tables {
		locks = append(locks, Lock{Table: table, Mode: mode})
	}

	return locks
}

// onlyClause limits a statement to the table itself. Partitioned tables need the statement to reach their partitions.
func onlyClause(table *Table) string {
	if table.Partitioned() {
		return ""
	}

	return "ONLY "
}

// planIndexes builds the indexes and index-backed constraints of a table, and sets its cluster index. A primary key
// or unique constraint of an ordinary table is built as a unique index first, under a SHARE lock that lets the
// table's index builds run in parallel, and then turned into the constraint, which takes an ACCESS EXCLUSIVE lock
// only for a catalog update. A build also reads the relations that functions in the index expressions read.
func (p *stepPlanner) planIndexes(table *Table) {
	name := table.QualifiedName
	indexCreations := p.planRelationIndexes(name, table.Indexes)
	var usingIndex []*Constraint

	for position := range table.Constraints {
		constraint := &table.Constraints[position]
		identity := table.ConstraintIdentity(constraint)
		switch {
		case (constraint.Type == ConstraintPrimaryKey || constraint.Type == ConstraintUnique) && !table.Partitioned() && !constraint.WithoutOverlaps:
			indexCreations = append(indexCreations, p.add(identity, "create index", plannedStep{
				sql:   constraint.Index.Definition,
				table: name,
				locks: append(p.readLocks(constraint.Dependencies), Lock{name, LockShare}),
				index: true,
			}))
			usingIndex = append(usingIndex, constraint)
		case constraint.Type == ConstraintPrimaryKey || constraint.Type == ConstraintUnique || constraint.Type == ConstraintExclusion:
			p.planIndexConstraintDetails(table, constraint, p.add(identity, "add", plannedStep{
				sql: fmt.Sprintf("ALTER TABLE ONLY %s ADD CONSTRAINT %s %s", name, pgx.Identifier{constraint.Name}.Sanitize(),
					constraint.indexedDefinition()),
				table: name,
				locks: append(p.readLocks(constraint.Dependencies), Lock{name, LockAccessExclusive}),
				index: true,
			}))
		}
	}

	for _, constraint := range usingIndex {
		p.planIndexConstraintDetails(table, constraint, p.add(table.ConstraintIdentity(constraint), "add", plannedStep{
			sql: fmt.Sprintf("ALTER TABLE ONLY %s ADD CONSTRAINT %s %s USING INDEX %s%s", name, pgx.Identifier{constraint.Name}.Sanitize(),
				strings.ToUpper(string(constraint.Type)), pgx.Identifier{constraint.Name}.Sanitize(), constraint.deferrability()),
			table:     name,
			dependsOn: slices.Clone(indexCreations),
			locks:     []Lock{{name, LockAccessExclusive}},
			index:     true,
		}))
	}

	p.planCluster(table.Identity(), "ALTER TABLE ONLY "+name.String(), name, table.ClusterIndex)
}

// planIndexConstraintDetails records the step that creates a primary key, unique or exclusion constraint as the step
// that establishes the constraint and its index, and sets the statistics targets and comments of both after it.
func (p *stepPlanner) planIndexConstraintDetails(table *Table, constraint *Constraint, created string) {
	name := table.QualifiedName
	identity := table.ConstraintIdentity(constraint)
	p.established[identity] = created
	p.established[table.IndexIdentity(constraint.Name)] = created
	p.planIndexStatistics(name, identity, constraint.Name, constraint.Index.StatisticsTargets, created)
	p.planConstraintComment(table, constraint)
	if constraint.Index.Comment != nil {
		p.add(identity, "index comment", plannedStep{
			sql:       fmt.Sprintf("COMMENT ON INDEX %s IS %s", QualifiedName{Schema: table.Schema, Name: constraint.Name}, quoteLiteral(*constraint.Index.Comment)),
			table:     name,
			dependsOn: []string{created},
			locks:     []Lock{{name, LockShareUpdateExclusive}},
		})
	}
}

// planRelationIndexes returns the IDs of the steps that build the indexes.
func (p *stepPlanner) planRelationIndexes(relation QualifiedName, indexes []Index) []string {
	creations := make([]string, 0, len(indexes))
	for position := range indexes {
		index := &indexes[position]
		identity := relation.IndexIdentity(index.Name)
		created := p.add(identity, "create index", plannedStep{
			sql:   index.Definition,
			table: relation,
			locks: append(p.readLocks(index.Dependencies), Lock{relation, LockShare}),
			index: true,
		})
		p.established[identity] = created
		p.planIndexStatistics(relation, identity, index.Name, index.StatisticsTargets, created)
		if index.Comment != nil {
			p.add(identity, "comment", plannedStep{
				sql:       fmt.Sprintf("COMMENT ON INDEX %s IS %s", QualifiedName{Schema: relation.Schema, Name: index.Name}, quoteLiteral(*index.Comment)),
				table:     relation,
				dependsOn: []string{created},
				locks:     []Lock{{relation, LockShareUpdateExclusive}},
			})
		}

		creations = append(creations, created)
	}

	return creations
}

// planIndexStatistics names its step after identity, which is the index or the constraint it backs.
func (p *stepPlanner) planIndexStatistics(relation QualifiedName, identity Identity, indexName string, targets []IndexStatisticsTarget, created string) {
	if len(targets) == 0 {
		return
	}

	actions := make([]string, 0, len(targets))
	for _, target := range targets {
		actions = append(actions, fmt.Sprintf("ALTER COLUMN %d SET STATISTICS %d", target.Column, target.Target))
	}

	p.add(identity, "statistics", plannedStep{
		sql:       fmt.Sprintf("ALTER INDEX %s %s", QualifiedName{Schema: relation.Schema, Name: indexName}, strings.Join(actions, ", ")),
		table:     relation,
		dependsOn: []string{created},
		locks:     []Lock{{relation, LockShareUpdateExclusive}},
	})
}

// planCluster sets the index that CLUSTER uses. alter is the ALTER statement prefix that names the relation.
func (p *stepPlanner) planCluster(identity Identity, alter string, relation QualifiedName, index string) {
	if index == "" {
		return
	}

	p.add(identity, "cluster", plannedStep{
		sql:   alter + " CLUSTER ON " + pgx.Identifier{index}.Sanitize(),
		table: relation,
		after: []Identity{relation.IndexIdentity(index)},
		locks: []Lock{{relation, LockShareUpdateExclusive}},
	})
}

// deferrability renders the attributes exactly as the server appends them to the definition of the constraint.
func (c *Constraint) deferrability() string {
	var attributes string
	if c.Deferrable {
		attributes = " DEFERRABLE"
	}

	if c.InitiallyDeferred {
		attributes += " INITIALLY DEFERRED"
	}

	return attributes
}

// indexedDefinition renders the definition of a primary key, unique or exclusion constraint with the storage
// parameters of its index. The server's definition of an exclusion constraint has them already; those of primary
// key and unique constraints leave them out, and they go before the deferrability attributes.
func (c *Constraint) indexedDefinition() string {
	if c.Type == ConstraintExclusion {
		return c.Definition
	}

	return strings.TrimSuffix(c.Definition, c.deferrability()) + withOptions(c.Index.Options, nil) + c.deferrability()
}

// readLocks returns ACCESS SHARE locks on the relations that evaluating expressions with the given dependencies reads.
func (p *stepPlanner) readLocks(dependencies []Identity) []Lock {
	read := make(map[QualifiedName]bool)
	p.collectReadRelations(dependencies, read, make(map[Identity]bool))
	return locksOn(slices.Collect(maps.Keys(read)), LockAccessShare)
}

func (p *stepPlanner) planAttachments(table *Table) {
	attach := func(identity Identity, indexName string, parent Identity) {
		locks := []Lock{{QualifiedName{Schema: parent.Schema, Name: parent.Table}, LockShareUpdateExclusive}, {table.QualifiedName, LockAccessExclusive}}
		// Attaching the last missing partition can recursively validate and lock every ancestor index.
		for ancestor, found := p.inherited[parent]; found; ancestor, found = p.inherited[ancestor] {
			locks = append(locks, Lock{QualifiedName{Schema: ancestor.Schema, Name: ancestor.Table}, LockAccessExclusive})
		}

		p.add(identity, "attach", plannedStep{
			sql: fmt.Sprintf("ALTER INDEX %s ATTACH PARTITION %s",
				QualifiedName{Schema: parent.Schema, Name: parent.Name}, QualifiedName{Schema: table.Schema, Name: indexName}),
			table: table.QualifiedName,
			after: []Identity{parent, identity},
			locks: locks,
			index: true,
		})
	}

	for position := range table.Constraints {
		if constraint := &table.Constraints[position]; constraint.Index != nil && constraint.Index.Parent != nil {
			attach(table.ConstraintIdentity(constraint), constraint.Name, *constraint.Index.Parent)
		}
	}

	for _, index := range table.Indexes {
		if index.Parent != nil {
			attach(table.IndexIdentity(index.Name), index.Name, *index.Parent)
		}
	}
}

// planForeignKeys adds foreign keys as NOT VALID, which needs no scan, and validates them in a separate step under a
// lock that does not block writes.
func (p *stepPlanner) planForeignKeys(table *Table) {
	name := table.QualifiedName
	for position := range table.Constraints {
		constraint := &table.Constraints[position]
		if constraint.Type != ConstraintForeignKey {
			continue
		}

		identity := table.ConstraintIdentity(constraint)
		tables := p.withPartitions(name)
		referencedTables := p.withPartitions(*constraint.References)
		definition := constraint.Definition
		if constraint.Validated {
			definition += " NOT VALID"
		}

		added := p.add(identity, "add", plannedStep{
			sql:   fmt.Sprintf("ALTER TABLE %s%s ADD CONSTRAINT %s %s", onlyClause(table), name, pgx.Identifier{constraint.Name}.Sanitize(), definition),
			table: name,
			follows: func(planned *plannedSteps) []string {
				var indexSteps []string
				for _, related := range slices.Concat(tables, referencedTables) {
					for _, step := range planned.onTable(related) {
						if step.index {
							indexSteps = append(indexSteps, step.id)
						}
					}
				}

				return indexSteps
			},
			locks: append(locksOn(tables, LockShareRowExclusive), locksOn(referencedTables, LockShareRowExclusive)...),
		})
		p.established[identity] = added
		p.planConstraintComment(table, constraint)
		if !constraint.Validated {
			continue
		}

		p.add(identity, "validate", plannedStep{
			sql:       fmt.Sprintf("ALTER TABLE %s%s VALIDATE CONSTRAINT %s", onlyClause(table), name, pgx.Identifier{constraint.Name}.Sanitize()),
			table:     name,
			dependsOn: []string{added},
			locks: slices.Concat(locksOn(tables, LockShareUpdateExclusive), locksOn(p.ancestors(name), LockAccessShare),
				[]Lock{{*constraint.References, LockRowShare}},
				locksOn(referencedTables[1:], LockAccessShare), locksOn(p.ancestors(*constraint.References), LockAccessShare)),
		})
	}
}

// planInvalidConstraints adds check and not-null constraints that are not valid. The statement on a partitioned table
// also creates the copies of its partitions, under its own name. A check or not-null constraint that a partition
// defines itself is therefore added first, and the statement on the parent then merges with it, which keeps its name.
func (p *stepPlanner) planInvalidConstraints(table *Table) {
	for position := range table.Constraints {
		constraint := &table.Constraints[position]
		if constraint.inline() || (constraint.Type != ConstraintCheck && constraint.Type != ConstraintNotNull) {
			continue
		}

		if constraint.Parent == nil || constraint.Local {
			identity := table.ConstraintIdentity(constraint)
			var follows func(*plannedSteps) []string
			if table.Partitioned() {
				follows = func(planned *plannedSteps) []string { return planned.inheritingSteps(identity) }
			}

			p.established[identity] = p.add(identity, "add", plannedStep{
				sql: fmt.Sprintf("ALTER TABLE %s%s ADD CONSTRAINT %s %s", onlyClause(table), table.QualifiedName,
					pgx.Identifier{constraint.Name}.Sanitize(), constraint.Definition),
				table:   table.QualifiedName,
				follows: follows,
				locks:   locksOn(p.withPartitions(table.QualifiedName), LockAccessExclusive),
			})
		}

		p.planConstraintComment(table, constraint)
	}
}

// planConstraintComment comments on a table constraint after the step that creates it, which for a partition's
// inherited constraint is the parent's.
func (p *stepPlanner) planConstraintComment(table *Table, constraint *Constraint) {
	if constraint.Comment == nil {
		return
	}

	identity := table.ConstraintIdentity(constraint)
	p.add(identity, "comment", plannedStep{
		sql:   constraint.commentStatement(table.String()),
		table: table.QualifiedName,
		after: []Identity{identity},
		locks: []Lock{{table.QualifiedName, LockAccessShare}},
	})
}

// planDomainConstraints adds the domain constraints that are not valid, which the loaded data may violate. From then
// on, a constraint applies to every value coerced to the domain, as index builds, validations and refreshes may do,
// so it follows every step that works on a table. Adding or commenting on a domain constraint locks no table.
func (p *stepPlanner) planDomainConstraints(domain *Domain) {
	for position := range domain.Constraints {
		constraint := &domain.Constraints[position]
		if constraint.inline() {
			continue
		}

		identity := domain.ConstraintIdentity(constraint)
		added := p.add(identity, "add", plannedStep{
			sql: fmt.Sprintf("ALTER DOMAIN %s ADD CONSTRAINT %s %s", domain.QualifiedName, pgx.Identifier{constraint.Name}.Sanitize(), constraint.Definition),
			follows: func(planned *plannedSteps) []string {
				var tableSteps []string
				for _, step := range planned.steps {
					if step.table != (QualifiedName{}) {
						tableSteps = append(tableSteps, step.id)
					}
				}

				return tableSteps
			},
		})
		if constraint.Comment != nil {
			p.add(identity, "comment", plannedStep{sql: constraint.commentStatement("DOMAIN " + domain.String()), dependsOn: []string{added}})
		}
	}
}

func (p *stepPlanner) planTableSettings(table *Table) {
	name := table.QualifiedName
	if table.ReplicaIdentity.Mode == ReplicaIdentityIndex {
		p.add(table.Identity(), "replica identity", plannedStep{
			sql:   fmt.Sprintf("ALTER TABLE ONLY %s REPLICA IDENTITY USING INDEX %s", name, pgx.Identifier{table.ReplicaIdentity.Index}.Sanitize()),
			table: name,
			after: []Identity{table.IndexIdentity(table.ReplicaIdentity.Index)},
			locks: []Lock{{name, LockAccessExclusive}},
		})
	}

	if table.RowSecurity.Enabled {
		p.add(table.Identity(), "enable row level security", plannedStep{
			sql:   fmt.Sprintf("ALTER TABLE ONLY %s ENABLE ROW LEVEL SECURITY", name),
			table: name,
			locks: []Lock{{name, LockAccessExclusive}},
		})
	}

	if table.RowSecurity.Forced {
		p.add(table.Identity(), "force row level security", plannedStep{
			sql:   fmt.Sprintf("ALTER TABLE ONLY %s FORCE ROW LEVEL SECURITY", name),
			table: name,
			locks: []Lock{{name, LockAccessExclusive}},
		})
	}
}
