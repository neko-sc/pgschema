// Copyright 2026 Neko Works LLC. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Proprietary

package pgschema

import (
	"cmp"

	"github.com/jackc/pgx/v5"
)

type ObjectKind string

const (
	KindExtension        ObjectKind = "extension"
	KindType             ObjectKind = "type"
	KindDomainConstraint ObjectKind = "domain constraint"
	KindFunction         ObjectKind = "function"
	KindProcedure        ObjectKind = "procedure"
	KindSequence         ObjectKind = "sequence"
	KindTable            ObjectKind = "table"
	KindView             ObjectKind = "view"
	KindMaterializedView ObjectKind = "materialized view"
	KindConstraint       ObjectKind = "constraint"
	KindIndex            ObjectKind = "index"
	KindTrigger          ObjectKind = "trigger"
	KindPolicy           ObjectKind = "policy"
	KindStatistics       ObjectKind = "statistics"
)

// Identity identifies an object independently of its OID.
type Identity struct {
	Kind   ObjectKind `json:"kind"`
	Schema string     `json:"schema,omitempty"`
	// Table is the table, view, materialized view or domain that a constraint, index, trigger or policy belongs to.
	Table string `json:"table,omitempty"`
	Name  string `json:"name"`
	// Arguments is the identity argument list of a function or procedure.
	Arguments string `json:"arguments,omitempty"`
}

// String renders the identity for messages and step IDs, for example `constraint "public"."t"."t_pkey"` or
// `function "public"."f"(integer)`.
func (i Identity) String() string {
	parts := make(pgx.Identifier, 0, 3)
	for _, part := range []string{i.Schema, i.Table, i.Name} {
		if part != "" {
			parts = append(parts, part)
		}
	}

	text := string(i.Kind) + " " + parts.Sanitize()
	if i.Kind == KindFunction || i.Kind == KindProcedure {
		text += "(" + i.Arguments + ")"
	}

	return text
}

func compareIdentities(a, b Identity) int {
	return cmp.Or(
		cmp.Compare(a.Kind, b.Kind),
		cmp.Compare(a.Schema, b.Schema),
		cmp.Compare(a.Table, b.Table),
		cmp.Compare(a.Name, b.Name),
		cmp.Compare(a.Arguments, b.Arguments),
	)
}

func (e *Extension) Identity() Identity {
	return Identity{Kind: KindExtension, Name: e.Name}
}

func (e *Enum) Identity() Identity {
	return Identity{Kind: KindType, Schema: e.Schema, Name: e.Name}
}

func (d *Domain) Identity() Identity {
	return Identity{Kind: KindType, Schema: d.Schema, Name: d.Name}
}

func (d *Domain) ConstraintIdentity(constraint *Constraint) Identity {
	return Identity{Kind: KindDomainConstraint, Schema: d.Schema, Table: d.Name, Name: constraint.Name}
}

func (c *CompositeType) Identity() Identity {
	return Identity{Kind: KindType, Schema: c.Schema, Name: c.Name}
}

func (f *Function) Identity() Identity {
	kind := KindFunction
	if f.Procedure {
		kind = KindProcedure
	}

	return Identity{Kind: kind, Schema: f.Schema, Name: f.Name, Arguments: f.Arguments}
}

// Signature renders the function as ALTER, COMMENT and GRANT name it, for example `"public"."f"(a integer)`.
func (f *Function) Signature() string {
	return pgx.Identifier{f.Schema, f.Name}.Sanitize() + "(" + f.Arguments + ")"
}

func (s *Sequence) Identity() Identity {
	return Identity{Kind: KindSequence, Schema: s.Schema, Name: s.Name}
}

func (t *Table) Identity() Identity {
	return Identity{Kind: KindTable, Schema: t.Schema, Name: t.Name}
}

func (t *Table) ConstraintIdentity(constraint *Constraint) Identity {
	return Identity{Kind: KindConstraint, Schema: t.Schema, Table: t.Name, Name: constraint.Name}
}

func (v *View) Identity() Identity {
	return Identity{Kind: KindView, Schema: v.Schema, Name: v.Name}
}

func (m *MaterializedView) Identity() Identity {
	return Identity{Kind: KindMaterializedView, Schema: m.Schema, Name: m.Name}
}

func (s *Statistics) Identity() Identity {
	return Identity{Kind: KindStatistics, Schema: s.Schema, Name: s.Name}
}

// IndexIdentity returns the identity of an index on the table or materialized view with this name.
func (n QualifiedName) IndexIdentity(index string) Identity {
	return Identity{Kind: KindIndex, Schema: n.Schema, Table: n.Name, Name: index}
}

// TriggerIdentity returns the identity of a trigger on the table or view with this name.
func (n QualifiedName) TriggerIdentity(trigger string) Identity {
	return Identity{Kind: KindTrigger, Schema: n.Schema, Table: n.Name, Name: trigger}
}

// PolicyIdentity returns the identity of a policy on the table with this name.
func (n QualifiedName) PolicyIdentity(policy string) Identity {
	return Identity{Kind: KindPolicy, Schema: n.Schema, Table: n.Name, Name: policy}
}

// String renders the name as a quoted, schema-qualified SQL identifier.
func (n QualifiedName) String() string {
	return pgx.Identifier{n.Schema, n.Name}.Sanitize()
}
