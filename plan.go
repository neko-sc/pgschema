// Copyright 2026 Neko Works LLC. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Proprietary

package pgschema

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

// PlanOptions configure Model.Plan. The zero value emits everything.
type PlanOptions struct {
	// DatabaseName names the target database in database-level statements. It defaults to the inspected database.
	DatabaseName string
	// NoOwners omits ownership changes, so every object belongs to the role that executes the plan.
	NoOwners bool
	// NoPrivileges omits GRANT, REVOKE and default privileges, so every object keeps the privileges it is created with.
	NoPrivileges bool
}

// Plan is the DDL that recreates a model in an empty database.
type Plan struct {
	// CreateDatabase creates the target database. It runs before everything else, on a connection to another database of the cluster.
	CreateDatabase string `json:"createDatabase"`
	// Session holds the settings every connection that executes the plan must apply first.
	Session []string `json:"session"`
	// PreData holds serial statements that create everything the data load needs.
	PreData []string `json:"preData"`
	// PostData holds the steps to run after the data load, listed in a valid serial order.
	PostData []Step `json:"postData"`
	// Privileges holds serial statements that run after PostData: the ACLs of objects and default privileges.
	Privileges []string `json:"privileges"`
	// Refresh holds the steps that populate materialized views, listed in a valid serial order. They follow Privileges, because each runs as the view's owner.
	Refresh []Step `json:"refresh"`
	// Final holds serial statements that run last: the database's owner, comment, ACL, connection limit, template flag and settings.
	Final []string `json:"final"`
}

// Step is one statement of PostData or Refresh. A step may run once every step of its list in DependsOn has finished
// and no running step takes a conflicting lock.
type Step struct {
	ID        string   `json:"id"`
	SQL       string   `json:"sql"`
	DependsOn []string `json:"dependsOn,omitempty"`
	// Table is the table the step works on, for weighing the step by the table's size. It is empty for steps that work on no table.
	Table QualifiedName `json:"table,omitzero"`
	// Locks are the table locks the step takes. A step without locks conflicts with no other step.
	Locks []Lock `json:"locks,omitempty"`
}

var sessionSettings = []string{
	"SET client_encoding = 'UTF8'",
	"SELECT pg_catalog.set_config('search_path', '', false)",
	"SET check_function_bodies = false",
	"SET client_min_messages = warning",
	"SET standard_conforming_strings = on",
	"SET row_security = off",
}

// Plan turns the model into DDL. It embeds the model's definitions verbatim, so a decoded model must come from a
// source trusted to run SQL.
func (m *Model) Plan(options PlanOptions) (*Plan, error) {
	if m.FormatVersion != FormatVersion {
		return nil, fmt.Errorf("pgschema: model has format version %d, this package plans version %d", m.FormatVersion, FormatVersion)
	}

	if err := m.validate(); err != nil {
		return nil, err
	}

	preDataOrder, err := m.preDataGraph().order()
	if err != nil {
		return nil, err
	}

	preData, err := m.preData(preDataOrder, options)
	if err != nil {
		return nil, err
	}

	postData, err := m.postData(options)
	if err != nil {
		return nil, err
	}

	refresh, err := m.newStepPlanner(options).refresh(m.MaterializedViews)
	if err != nil {
		return nil, err
	}

	databaseName := cmp.Or(options.DatabaseName, m.Database.Name)
	return &Plan{
		CreateDatabase: m.createDatabase(databaseName),
		Session:        slices.Clone(sessionSettings),
		PreData:        preData,
		PostData:       postData,
		Privileges:     m.privileges(options),
		Refresh:        refresh,
		Final:          m.final(databaseName, options),
	}, nil
}

// validate checks that a decoded model has required constraint fields and acyclic partition/inheritance links.
func (m *Model) validate() error {
	tableParents := make(map[QualifiedName]QualifiedName)
	objectParents := make(map[Identity]Identity)
	for position := range m.Tables {
		table := &m.Tables[position]
		if partition := table.Partition.Of; partition != nil {
			tableParents[table.QualifiedName] = partition.Parent
		}

		for position := range table.Constraints {
			constraint := &table.Constraints[position]
			switch constraint.Type {
			case ConstraintPrimaryKey, ConstraintUnique, ConstraintExclusion:
				if constraint.Index == nil || constraint.Index.Definition == "" {
					return fmt.Errorf("pgschema: %s %s has no index definition", constraint.Type, table.ConstraintIdentity(constraint))
				}
			case ConstraintForeignKey:
				if constraint.References == nil {
					return fmt.Errorf("pgschema: %s %s has no referenced table", constraint.Type, table.ConstraintIdentity(constraint))
				}
			case ConstraintCheck, ConstraintNotNull:
				// Their definition is all they need.
			}

			if constraint.Parent != nil {
				objectParents[table.ConstraintIdentity(constraint)] = *constraint.Parent
			}

			if constraint.Index != nil && constraint.Index.Parent != nil {
				objectParents[table.IndexIdentity(constraint.Name)] = *constraint.Index.Parent
			}
		}

		for _, index := range table.Indexes {
			if index.Parent != nil {
				objectParents[table.IndexIdentity(index.Name)] = *index.Parent
			}
		}
	}

	if cycle, found := findParentCycle(tableParents); found {
		return fmt.Errorf("pgschema: partition cycle involving %s", cycle)
	}

	if cycle, found := findParentCycle(objectParents); found {
		return fmt.Errorf("pgschema: inheritance cycle involving %s", cycle)
	}

	return nil
}

func findParentCycle[K comparable](parents map[K]K) (K, bool) {
	state := make(map[K]uint8, len(parents))
	for start := range parents {
		if state[start] != 0 {
			continue
		}

		var path []K
		for node := start; ; {
			if state[node] == 1 {
				return node, true
			}

			if state[node] == 2 {
				break
			}

			state[node] = 1
			path = append(path, node)
			parent, found := parents[node]
			if !found {
				break
			}

			node = parent
		}

		for _, seen := range path {
			state[seen] = 2
		}
	}

	var zero K
	return zero, false
}

func (m *Model) createDatabase(name string) string {
	locale := m.Database.Locale
	options := []string{
		"TEMPLATE = template0",
		"ENCODING = " + quoteLiteral(m.Database.Encoding),
		"LOCALE_PROVIDER = " + string(locale.Provider),
		"LC_COLLATE = " + quoteLiteral(locale.Collate),
		"LC_CTYPE = " + quoteLiteral(locale.CType),
	}

	switch locale.Provider {
	case LocaleProviderICU:
		options = append(options, "ICU_LOCALE = "+quoteLiteral(locale.Name))
	case LocaleProviderBuiltin:
		options = append(options, "BUILTIN_LOCALE = "+quoteLiteral(locale.Name))
	case LocaleProviderLibc:
		// LC_COLLATE and LC_CTYPE are the whole locale.
	}

	if locale.ICURules != "" {
		options = append(options, "ICU_RULES = "+quoteLiteral(locale.ICURules))
	}

	return fmt.Sprintf("CREATE DATABASE %s WITH %s", pgx.Identifier{name}.Sanitize(), strings.Join(options, " "))
}

// namedObject is an object with an owner, as COMMENT and GRANT name it. Owners are set where objects are created.
type namedObject struct {
	// keyword names the kind of object in COMMENT and GRANT.
	keyword string
	name    string
	owner   string
	acl     []Privilege
	comment *string
	columns []Column
}

func (m *Model) namedObjects() []namedObject {
	var objects []namedObject
	for _, schema := range m.Schemas {
		objects = append(objects, namedObject{
			keyword: "SCHEMA",
			name:    pgx.Identifier{schema.Name}.Sanitize(),
			owner:   schema.Owner,
			acl:     schema.ACL,
			comment: schema.Comment,
		})
	}

	for _, enum := range m.Enums {
		objects = append(objects, namedObject{
			keyword: "TYPE",
			name:    enum.String(),
			owner:   enum.Owner,
			acl:     enum.ACL,
			comment: enum.Comment,
		})
	}

	for _, domain := range m.Domains {
		objects = append(objects, namedObject{
			keyword: "DOMAIN",
			name:    domain.String(),
			owner:   domain.Owner,
			acl:     domain.ACL,
			comment: domain.Comment,
		})
	}

	for _, compositeType := range m.CompositeTypes {
		objects = append(objects, namedObject{
			keyword: "TYPE",
			name:    compositeType.String(),
			owner:   compositeType.Owner,
			acl:     compositeType.ACL,
			comment: compositeType.Comment,
			columns: compositeType.Attributes,
		})
	}

	for _, function := range m.Functions {
		objects = append(objects, namedObject{
			keyword: function.keyword(),
			name:    function.Signature(),
			owner:   function.Owner,
			acl:     function.ACL,
			comment: function.Comment,
		})
	}

	for _, table := range m.Tables {
		objects = append(objects, namedObject{
			keyword: "TABLE",
			name:    table.String(),
			owner:   table.Owner,
			acl:     table.ACL,
			comment: table.Comment,
			columns: table.Columns,
		})

		for _, column := range table.Columns {
			if column.Identity != nil && column.Identity.Sequence != nil {
				sequence := column.Identity.Sequence
				objects = append(objects, namedObject{
					keyword: "SEQUENCE",
					name:    sequence.String(),
					owner:   table.Owner,
					acl:     sequence.ACL,
					comment: sequence.Comment,
				})
			}
		}
	}

	for _, sequence := range m.Sequences {
		objects = append(objects, namedObject{
			keyword: "SEQUENCE",
			name:    sequence.String(),
			owner:   sequence.Owner,
			acl:     sequence.ACL,
			comment: sequence.Comment,
		})
	}

	for _, view := range m.Views {
		objects = append(objects, namedObject{
			keyword: "VIEW",
			name:    view.String(),
			owner:   view.Owner,
			acl:     view.ACL,
			comment: view.Comment,
			columns: view.Columns,
		})
	}

	for _, view := range m.MaterializedViews {
		objects = append(objects, namedObject{
			keyword: "MATERIALIZED VIEW",
			name:    view.String(),
			owner:   view.Owner,
			acl:     view.ACL,
			comment: view.Comment,
			columns: view.Columns,
		})
	}

	return objects
}

func (f *Function) keyword() string {
	if f.Procedure {
		return "PROCEDURE"
	}

	return "FUNCTION"
}

// alterOwner takes the keyword and name by which ALTER names the object.
func alterOwner(keyword, name, owner string) string {
	return fmt.Sprintf("ALTER %s %s OWNER TO %s", keyword, name, pgx.Identifier{owner}.Sanitize())
}

// SQL renders the plan as one serial script for psql. It omits CreateDatabase: the script runs in the created database.
func (p *Plan) SQL() string {
	var script strings.Builder
	section := func(title string, statements []string) {
		script.WriteString("\n-- " + title + "\n\n")
		for _, statement := range statements {
			script.WriteString(statement + ";\n")
		}
	}

	steps := func(steps []Step) []string {
		statements := make([]string, 0, len(steps))
		for _, step := range steps {
			statements = append(statements, step.SQL)
		}

		return statements
	}

	section("Session", p.Session)
	section("PreData", p.PreData)
	section("PostData", steps(p.PostData))
	section("Privileges", p.Privileges)
	section("Refresh", steps(p.Refresh))
	section("Final", p.Final)

	return strings.TrimPrefix(script.String(), "\n")
}
