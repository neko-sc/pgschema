// Copyright 2026 Neko Works LLC. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Proprietary

package pgschema

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

// preDataKinds breaks ties between independent PreData objects.
var preDataKinds = []ObjectKind{KindType, KindFunction, KindProcedure, KindSequence, KindTable, KindView, KindMaterializedView}

// preDataGraph holds the objects PreData creates, with what each must follow.
type preDataGraph struct {
	nodes        []Identity
	dependencies map[Identity][]Identity
}

func (m *Model) preDataGraph() *preDataGraph {
	graph := &preDataGraph{dependencies: make(map[Identity][]Identity)}
	add := func(identity Identity, dependsOn []Identity) {
		graph.nodes = append(graph.nodes, identity)
		graph.dependencies[identity] = append(graph.dependencies[identity], dependsOn...)
	}

	inlineDependencies := func(constraints []Constraint) []Identity {
		var dependsOn []Identity
		for _, constraint := range constraints {
			if constraint.inline() {
				dependsOn = append(dependsOn, constraint.Dependencies...)
			}
		}

		return dependsOn
	}

	for position := range m.Enums {
		add(m.Enums[position].Identity(), nil)
	}

	for position := range m.Domains {
		domain := &m.Domains[position]
		add(domain.Identity(), slices.Concat(domain.Dependencies, inlineDependencies(domain.Constraints)))
	}

	for position := range m.CompositeTypes {
		add(m.CompositeTypes[position].Identity(), m.CompositeTypes[position].Dependencies)
	}

	for position := range m.Functions {
		add(m.Functions[position].Identity(), m.Functions[position].Dependencies)
	}

	for position := range m.Sequences {
		add(m.Sequences[position].Identity(), m.Sequences[position].Dependencies)
	}

	for position := range m.Tables {
		table := &m.Tables[position]
		add(table.Identity(), slices.Concat(table.Dependencies, inlineDependencies(table.Constraints)))
	}

	for position := range m.Views {
		add(m.Views[position].Identity(), m.Views[position].Dependencies)
	}

	for position := range m.MaterializedViews {
		add(m.MaterializedViews[position].Identity(), m.MaterializedViews[position].Dependencies)
	}

	return graph
}

func (g *preDataGraph) order() ([]Identity, error) {
	return topologicalOrder(g.nodes, func(node Identity) []Identity { return g.dependencies[node] }, func(a, b Identity) int {
		return cmp.Or(cmp.Compare(slices.Index(preDataKinds, a.Kind), slices.Index(preDataKinds, b.Kind)), compareIdentities(a, b))
	}, Identity.String)
}

// inline reports whether the constraint is part of CREATE TABLE or CREATE DOMAIN. Constraints that are not valid are
// added after the data load, because the loaded rows may violate them.
func (c *Constraint) inline() bool {
	return (c.Type == ConstraintCheck || c.Type == ConstraintNotNull) && c.Validated
}

// preData renders the PreData statements, creating objects in the given order. Unless owners are omitted, every object
// gets its owner right after the statement that creates it, as pg_dump does, while it is still empty: an ownership
// change takes an ACCESS EXCLUSIVE lock, which after the data load would wait for autovacuum to give way.
func (m *Model) preData(objectOrder []Identity, options PlanOptions) ([]string, error) {
	statements := []string{}

	hasPublic := false
	for _, schema := range m.Schemas {
		name := pgx.Identifier{schema.Name}.Sanitize()
		if schema.Name == "public" {
			hasPublic = true
		} else {
			statements = append(statements, "CREATE SCHEMA "+name)
		}

		if !options.NoOwners {
			statements = append(statements, alterOwner("SCHEMA", name, schema.Owner))
		}
	}

	if !hasPublic {
		statements = append(statements, "DROP SCHEMA public")
	}

	extensions := make(map[Identity]*Extension, len(m.Extensions))
	extensionOrder := make([]Identity, 0, len(m.Extensions))
	for position := range m.Extensions {
		extension := &m.Extensions[position]
		extensions[extension.Identity()] = extension
		extensionOrder = append(extensionOrder, extension.Identity())
	}

	extensionOrder, err := topologicalOrder(extensionOrder, func(node Identity) []Identity { return extensions[node].Dependencies }, compareIdentities, Identity.String)
	if err != nil {
		return nil, err
	}

	for _, identity := range extensionOrder {
		extension := extensions[identity]
		statements = append(statements, fmt.Sprintf("CREATE EXTENSION IF NOT EXISTS %s WITH SCHEMA %s VERSION %s",
			pgx.Identifier{extension.Name}.Sanitize(), pgx.Identifier{extension.Schema}.Sanitize(), quoteLiteral(extension.Version)))
	}

	// create records the statements that create an object, with its owner set right after the first of them.
	creations := make(map[Identity][]string, len(objectOrder))
	create := func(identity Identity, keyword, name, owner string, creation []string) {
		if !options.NoOwners {
			creation = slices.Insert(creation, 1, alterOwner(keyword, name, owner))
		}

		creations[identity] = creation
	}

	for _, enum := range m.Enums {
		labels := make([]string, 0, len(enum.Labels))
		for _, label := range enum.Labels {
			labels = append(labels, quoteLiteral(label))
		}

		create(enum.Identity(), "TYPE", enum.String(), enum.Owner,
			[]string{fmt.Sprintf("CREATE TYPE %s AS ENUM (%s)", enum.QualifiedName, strings.Join(labels, ", "))})
	}

	for position := range m.Domains {
		domain := &m.Domains[position]
		create(domain.Identity(), "DOMAIN", domain.String(), domain.Owner, domain.createStatements())
	}

	for _, compositeType := range m.CompositeTypes {
		attributes := make([]string, 0, len(compositeType.Attributes))
		for _, attribute := range compositeType.Attributes {
			attributes = append(attributes, pgx.Identifier{attribute.Name}.Sanitize()+" "+attribute.Type+collateClause(attribute.Collation))
		}

		create(compositeType.Identity(), "TYPE", compositeType.String(), compositeType.Owner,
			[]string{fmt.Sprintf("CREATE TYPE %s AS (%s)", compositeType.QualifiedName, strings.Join(attributes, ", "))})
	}

	for position := range m.Functions {
		function := &m.Functions[position]
		create(function.Identity(), function.keyword(), function.Signature(), function.Owner, []string{function.Definition})
	}

	for position := range m.Sequences {
		sequence := &m.Sequences[position]
		create(sequence.Identity(), "SEQUENCE", sequence.String(), sequence.Owner,
			[]string{fmt.Sprintf("CREATE %sSEQUENCE %s AS %s %s", unloggedPrefix(sequence.Unlogged), sequence.QualifiedName, sequence.DataType, sequence.clause())})
	}

	// A table's identity sequences take its owner with it.
	for position := range m.Tables {
		table := &m.Tables[position]
		create(table.Identity(), "TABLE", table.String(), table.Owner, table.createStatements())
	}

	for _, view := range m.Views {
		create(view.Identity(), "VIEW", view.String(), view.Owner,
			[]string{fmt.Sprintf("CREATE VIEW %s%s AS\n%s", view.QualifiedName, withOptions(view.Options, nil), view.Definition)})
	}

	for position := range m.MaterializedViews {
		view := &m.MaterializedViews[position]
		creation := []string{fmt.Sprintf("CREATE MATERIALIZED VIEW %s USING %s%s AS\n%s\nWITH NO DATA", view.QualifiedName,
			pgx.Identifier{view.AccessMethod}.Sanitize(), withOptions(view.Options, view.Toast.Options), view.Definition)}
		if view.ownerAfterRefresh(options) {
			creations[view.Identity()] = creation
		} else {
			create(view.Identity(), "MATERIALIZED VIEW", view.String(), view.Owner, creation)
		}
	}

	for _, identity := range objectOrder {
		statements = append(statements, creations[identity]...)
	}

	for _, table := range m.Tables {
		if partition := table.Partition.Of; partition != nil {
			statements = append(statements, fmt.Sprintf("ALTER TABLE ONLY %s ATTACH PARTITION %s %s", partition.Parent, table.QualifiedName, partition.Bound))
		}
	}

	for _, table := range m.Tables {
		statements = append(statements, table.overrideStatements()...)
	}

	for _, view := range m.Views {
		for _, column := range view.Columns {
			if column.Default != "" {
				statements = append(statements, fmt.Sprintf("ALTER VIEW %s ALTER COLUMN %s SET DEFAULT %s", view.QualifiedName,
					pgx.Identifier{column.Name}.Sanitize(), column.Default))
			}
		}
	}

	for _, view := range m.MaterializedViews {
		statements = append(statements, columnOverrides("ALTER MATERIALIZED VIEW "+view.String(), view.Columns)...)
	}

	for _, sequence := range m.Sequences {
		if sequence.OwnedBy != nil {
			statements = append(statements, fmt.Sprintf("ALTER SEQUENCE %s OWNED BY %s", sequence.QualifiedName,
				pgx.Identifier{sequence.Schema, sequence.OwnedBy.Table, sequence.OwnedBy.Column}.Sanitize()))
		}
	}

	return append(statements, m.preDataComments()...), nil
}

// createStatements render CREATE DOMAIN with the inline constraints, followed by the comments on those constraints.
func (d *Domain) createStatements() []string {
	var statement strings.Builder
	fmt.Fprintf(&statement, "CREATE DOMAIN %s AS %s%s", d.QualifiedName, d.BaseType, collateClause(d.Collation))
	if d.Default != "" {
		statement.WriteString(" DEFAULT " + d.Default)
	}

	var comments []string
	for _, constraint := range d.Constraints {
		if constraint.inline() {
			statement.WriteString(" CONSTRAINT " + pgx.Identifier{constraint.Name}.Sanitize() + " " + constraint.Definition)
			if constraint.Comment != nil {
				comments = append(comments, constraint.commentStatement("DOMAIN "+d.String()))
			}
		}
	}

	return append([]string{statement.String()}, comments...)
}

func collateClause(collation *QualifiedName) string {
	if collation == nil {
		return ""
	}

	return " COLLATE " + collation.String()
}

// clause renders the options in the form CREATE SEQUENCE and identity columns accept.
func (o SequenceOptions) clause() string {
	cycle := "NO CYCLE"
	if o.Cycle {
		cycle = "CYCLE"
	}

	return fmt.Sprintf("START WITH %d INCREMENT BY %d MINVALUE %d MAXVALUE %d CACHE %d %s", o.Start, o.Increment, o.Minimum, o.Maximum, o.Cache, cycle)
}

func unloggedPrefix(unlogged bool) string {
	if unlogged {
		return "UNLOGGED "
	}

	return ""
}

// createStatements render CREATE TABLE with the inline constraints, followed by the comments on those constraints.
func (t *Table) createStatements() []string {
	elements := make([]string, 0, len(t.Columns))
	for _, column := range t.Columns {
		elements = append(elements, column.definition())
	}

	var comments []string
	for _, constraint := range t.Constraints {
		if constraint.inline() {
			elements = append(elements, "CONSTRAINT "+pgx.Identifier{constraint.Name}.Sanitize()+" "+constraint.Definition)
			if constraint.Comment != nil {
				comments = append(comments, constraint.commentStatement(t.String()))
			}
		}
	}

	var statement strings.Builder
	fmt.Fprintf(&statement, "CREATE %sTABLE %s (", unloggedPrefix(t.Unlogged), t.QualifiedName)
	if len(elements) > 0 {
		statement.WriteString("\n    " + strings.Join(elements, ",\n    ") + "\n")
	}

	statement.WriteString(")")
	if t.Partitioned() {
		statement.WriteString(" PARTITION BY " + t.Partition.Key)
	}

	if t.AccessMethod != "" {
		statement.WriteString(" USING " + pgx.Identifier{t.AccessMethod}.Sanitize())
	}

	statement.WriteString(withOptions(t.Options, t.Toast.Options))
	return append([]string{statement.String()}, comments...)
}

// commentStatement renders the comment of a constraint that has one. relation names the table or domain as COMMENT ON
// CONSTRAINT ... ON names it.
func (c *Constraint) commentStatement(relation string) string {
	return fmt.Sprintf("COMMENT ON CONSTRAINT %s ON %s IS %s", pgx.Identifier{c.Name}.Sanitize(), relation, quoteLiteral(*c.Comment))
}

func withOptions(options, toastOptions []string) string {
	parameters := make([]string, 0, len(options)+len(toastOptions))
	for _, option := range options {
		parameters = append(parameters, storageParameter("", option))
	}

	for _, option := range toastOptions {
		parameters = append(parameters, storageParameter("toast.", option))
	}

	if len(parameters) == 0 {
		return ""
	}

	return " WITH (" + strings.Join(parameters, ", ") + ")"
}

// storageParameter renders a "name=value" entry of a reloptions array with its value quoted, as pg_dump does.
func storageParameter(prefix, option string) string {
	name, value, _ := strings.Cut(option, "=")
	return prefix + name + "=" + quoteLiteral(value)
}

func (c *Column) definition() string {
	var definition strings.Builder
	definition.WriteString(pgx.Identifier{c.Name}.Sanitize() + " " + c.Type + collateClause(c.Collation))
	if c.Generated != nil {
		definition.WriteString(" GENERATED ALWAYS AS (" + c.Generated.Expression + ") " + strings.ToUpper(string(c.Generated.Kind)))
	}

	if c.Default != "" {
		definition.WriteString(" DEFAULT " + c.Default)
	}

	if c.Identity != nil && c.Identity.Sequence != nil {
		sequence := c.Identity.Sequence
		fmt.Fprintf(&definition, " GENERATED %s AS IDENTITY (SEQUENCE NAME %s %s)", strings.ToUpper(string(c.Identity.Generation)),
			sequence.QualifiedName, sequence.clause())
	}

	return definition.String()
}

// overrideStatements set what CREATE TABLE leaves at its default: column storage, compression, statistics and
// options, the persistence of identity sequences, and a replica identity that needs no index.
func (t *Table) overrideStatements() []string {
	statements := columnOverrides("ALTER TABLE ONLY "+t.String(), t.Columns)
	for _, column := range t.Columns {
		// An identity sequence takes the persistence of its table when it is created.
		if identity := column.Identity; identity != nil && identity.Sequence != nil && identity.Sequence.Unlogged != t.Unlogged {
			persistence := "LOGGED"
			if identity.Sequence.Unlogged {
				persistence = "UNLOGGED"
			}

			statements = append(statements, fmt.Sprintf("ALTER SEQUENCE %s SET %s", identity.Sequence.QualifiedName, persistence))
		}
	}

	if mode := t.ReplicaIdentity.Mode; mode == ReplicaIdentityNothing || mode == ReplicaIdentityFull {
		statements = append(statements, fmt.Sprintf("ALTER TABLE ONLY %s REPLICA IDENTITY %s", t.QualifiedName, strings.ToUpper(string(mode))))
	}

	return statements
}

// columnOverrides set what differs from the defaults of the columns. alter is the ALTER statement prefix that names the relation.
func columnOverrides(alter string, columns []Column) []string {
	var statements []string
	alterColumn := func(column *Column, action string) {
		statements = append(statements, fmt.Sprintf("%s ALTER COLUMN %s %s", alter, pgx.Identifier{column.Name}.Sanitize(), action))
	}

	for position := range columns {
		column := &columns[position]
		if column.Storage != "" {
			alterColumn(column, "SET STORAGE "+strings.ToUpper(string(column.Storage)))
		}

		if column.Compression != "" {
			alterColumn(column, "SET COMPRESSION "+string(column.Compression))
		}

		if column.StatisticsTarget != nil {
			alterColumn(column, "SET STATISTICS "+strconv.Itoa(*column.StatisticsTarget))
		}

		if len(column.Options) > 0 {
			options := make([]string, 0, len(column.Options))
			for _, option := range column.Options {
				options = append(options, storageParameter("", option))
			}

			alterColumn(column, "SET ("+strings.Join(options, ", ")+")")
		}
	}

	return statements
}

func (m *Model) preDataComments() []string {
	var statements []string
	comment := func(object string, text *string) {
		if text != nil {
			statements = append(statements, fmt.Sprintf("COMMENT ON %s IS %s", object, quoteLiteral(*text)))
		}
	}

	// A new database's public schema and every new extension come with a comment, which must be replaced or removed.
	for _, schema := range m.Schemas {
		if schema.Name == "public" && schema.Comment == nil {
			statements = append(statements, "COMMENT ON SCHEMA public IS NULL")
		}
	}

	for _, extension := range m.Extensions {
		text := "NULL"
		if extension.Comment != nil {
			text = quoteLiteral(*extension.Comment)
		}

		statements = append(statements, fmt.Sprintf("COMMENT ON EXTENSION %s IS %s", pgx.Identifier{extension.Name}.Sanitize(), text))
	}

	for _, object := range m.namedObjects() {
		comment(object.keyword+" "+object.name, object.comment)
		for _, column := range object.columns {
			comment(fmt.Sprintf("COLUMN %s.%s", object.name, pgx.Identifier{column.Name}.Sanitize()), column.Comment)
		}
	}

	return statements
}
