// Copyright 2026 Neko Works LLC. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Proprietary

// Package pgschema reads the schema of a PostgreSQL database into a canonical, JSON-serializable model and plans the
// DDL that recreates it.
package pgschema

// FormatVersion is the version of the JSON form of Model. It changes whenever a field changes meaning or a decoder of
// an older version could no longer read the model.
const FormatVersion = 2

// Model is the canonical schema of one database. Collections are sorted by object identity, and every definition is
// the server's own rendering, so inspecting an unchanged database always yields an equal model.
type Model struct {
	FormatVersion int `json:"formatVersion"`
	// ServerVersion is the major version of the server the model was inspected from.
	ServerVersion int `json:"serverVersion"`

	Database          Database            `json:"database"`
	Schemas           []Schema            `json:"schemas"`
	Extensions        []Extension         `json:"extensions"`
	Enums             []Enum              `json:"enums"`
	Domains           []Domain            `json:"domains"`
	CompositeTypes    []CompositeType     `json:"compositeTypes"`
	Functions         []Function          `json:"functions"`
	Sequences         []Sequence          `json:"sequences"`
	Tables            []Table             `json:"tables"`
	Views             []View              `json:"views"`
	MaterializedViews []MaterializedView  `json:"materializedViews"`
	Statistics        []Statistics        `json:"statistics"`
	DefaultPrivileges []DefaultPrivileges `json:"defaultPrivileges"`
}

type Database struct {
	Name     string `json:"name"`
	Encoding string `json:"encoding"`
	Locale   Locale `json:"locale"`
	// ConnectionLimit is nil when the database allows any number of connections.
	ConnectionLimit *int `json:"connectionLimit,omitzero"`
	// Template marks a database that every role with CREATEDB may copy.
	Template bool `json:"template,omitzero"`

	Owner    string            `json:"owner"`
	ACL      []Privilege       `json:"acl,omitzero"`
	Comment  *string           `json:"comment,omitzero"`
	Settings []DatabaseSetting `json:"settings"`
}

type LocaleProvider string

const (
	LocaleProviderLibc    LocaleProvider = "libc"
	LocaleProviderICU     LocaleProvider = "icu"
	LocaleProviderBuiltin LocaleProvider = "builtin"
)

type Locale struct {
	Provider LocaleProvider `json:"provider"`
	// Name is the ICU or builtin locale, empty for libc.
	Name     string `json:"name,omitempty"`
	Collate  string `json:"collate"`
	CType    string `json:"ctype"`
	ICURules string `json:"icuRules,omitempty"`
}

// DatabaseSetting is a configuration parameter set for the database (ALTER DATABASE ... SET) or for one role in the
// database (ALTER ROLE ... IN DATABASE ... SET). Settings are listed by role, the database-wide ones first, and in the
// server's order within a role.
type DatabaseSetting struct {
	// Role is empty for settings that apply to every role.
	Role  string `json:"role,omitempty"`
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Privilege is one privilege of an ACL entry, as aclexplode reports it.
//
// An ACL is nil when the object has its default privileges, which differs from an empty ACL, where even the owner
// holds nothing. ACL entries keep the server's order, which pg_dump preserves too.
type Privilege struct {
	// Grantee is empty for PUBLIC.
	Grantee   string `json:"grantee,omitempty"`
	Grantor   string `json:"grantor"`
	Privilege string `json:"privilege"`
	Grantable bool   `json:"grantable,omitzero"`
}

// Schema is a namespace. The public schema is listed only if the database still has it.
type Schema struct {
	Name    string      `json:"name"`
	Owner   string      `json:"owner"`
	ACL     []Privilege `json:"acl,omitzero"`
	Comment *string     `json:"comment,omitzero"`
}

// Extension is an installed extension. Objects that belong to it are not part of any other collection.
type Extension struct {
	Name         string     `json:"name"`
	Schema       string     `json:"schema"`
	Version      string     `json:"version"`
	Comment      *string    `json:"comment,omitzero"`
	Dependencies []Identity `json:"dependencies,omitempty"`
}

type Enum struct {
	QualifiedName
	// Labels are listed in their sort order.
	Labels  []string    `json:"labels"`
	Owner   string      `json:"owner"`
	ACL     []Privilege `json:"acl,omitzero"`
	Comment *string     `json:"comment,omitzero"`
}

type Domain struct {
	QualifiedName
	BaseType string `json:"baseType"`
	// Collation is set only when it differs from the collation of the base type.
	Collation *QualifiedName `json:"collation,omitzero"`
	Default   string         `json:"default,omitempty"`
	// Constraints are check and not-null constraints. Only Name, Type, Definition, Validated, Comment and Dependencies apply.
	Constraints []Constraint `json:"constraints,omitempty"`

	Owner        string      `json:"owner"`
	ACL          []Privilege `json:"acl,omitzero"`
	Comment      *string     `json:"comment,omitzero"`
	Dependencies []Identity  `json:"dependencies,omitempty"`
}

// CompositeType is a standalone composite type. The row types of relations are not listed.
type CompositeType struct {
	QualifiedName
	// Attributes are listed in order. Only Name, Type, Collation and Comment apply.
	Attributes []Column `json:"attributes"`

	Owner        string      `json:"owner"`
	ACL          []Privilege `json:"acl,omitzero"`
	Comment      *string     `json:"comment,omitzero"`
	Dependencies []Identity  `json:"dependencies,omitempty"`
}

// Function is a function or a procedure.
type Function struct {
	Schema string `json:"schema"`
	Name   string `json:"name"`
	// Arguments is the identity argument list, as pg_get_function_identity_arguments renders it.
	Arguments string `json:"arguments"`
	Procedure bool   `json:"procedure,omitzero"`
	// Definition is the CREATE OR REPLACE statement pg_get_functiondef renders.
	Definition string `json:"definition"`

	Owner        string      `json:"owner"`
	ACL          []Privilege `json:"acl,omitzero"`
	Comment      *string     `json:"comment,omitzero"`
	Dependencies []Identity  `json:"dependencies,omitempty"`
}

type SequenceOptions struct {
	Start     int64 `json:"start"`
	Increment int64 `json:"increment"`
	Minimum   int64 `json:"minimum"`
	Maximum   int64 `json:"maximum"`
	Cache     int64 `json:"cache"`
	Cycle     bool  `json:"cycle,omitzero"`
}

// Sequence is a standalone sequence. Identity sequences belong to their column instead.
type Sequence struct {
	QualifiedName
	DataType string `json:"dataType"`
	SequenceOptions
	Unlogged bool             `json:"unlogged,omitzero"`
	OwnedBy  *ColumnReference `json:"ownedBy,omitzero"`

	Owner        string      `json:"owner"`
	ACL          []Privilege `json:"acl,omitzero"`
	Comment      *string     `json:"comment,omitzero"`
	Dependencies []Identity  `json:"dependencies,omitempty"`
}

// ColumnReference names a column of a table in the schema of the referring object.
type ColumnReference struct {
	Table  string `json:"table"`
	Column string `json:"column"`
}

type QualifiedName struct {
	Schema string `json:"schema"`
	Name   string `json:"name"`
}

// Table is an ordinary or partitioned table, including partitions.
type Table struct {
	QualifiedName
	Partition Partition `json:"partition,omitzero"`
	Unlogged  bool      `json:"unlogged,omitzero"`
	// AccessMethod is empty for partitioned tables that do not set one.
	AccessMethod    string          `json:"accessMethod,omitempty"`
	Options         []string        `json:"options,omitempty"`
	Toast           Toast           `json:"toast,omitzero"`
	ReplicaIdentity ReplicaIdentity `json:"replicaIdentity"`
	RowSecurity     RowSecurity     `json:"rowSecurity,omitzero"`
	ClusterIndex    string          `json:"clusterIndex,omitempty"`

	Columns     []Column     `json:"columns"`
	Constraints []Constraint `json:"constraints,omitempty"`
	Indexes     []Index      `json:"indexes,omitempty"`
	Triggers    []Trigger    `json:"triggers,omitempty"`
	// ClonedTriggers lists the triggers a partition inherits that differ from what the parent's trigger gives them.
	ClonedTriggers []ClonedTrigger `json:"clonedTriggers,omitempty"`

	Owner        string      `json:"owner"`
	ACL          []Privilege `json:"acl,omitzero"`
	Comment      *string     `json:"comment,omitzero"`
	Dependencies []Identity  `json:"dependencies,omitempty"`
}

func (t *Table) Partitioned() bool {
	return t.Partition.Key != ""
}

// Partition is a table's part in partitioning. A partition that is itself partitioned has both Key and Of.
type Partition struct {
	// Key is the partition key definition of a partitioned table, for example "RANGE (day)".
	Key string       `json:"key,omitempty"`
	Of  *PartitionOf `json:"of,omitzero"`
}

type PartitionOf struct {
	Parent QualifiedName `json:"parent"`
	// Bound is the partition bound, for example "FOR VALUES FROM (1) TO (10)" or "DEFAULT".
	Bound string `json:"bound"`
}

type Toast struct {
	Options []string `json:"options,omitempty"`
}

type ReplicaIdentityMode string

const (
	ReplicaIdentityDefault ReplicaIdentityMode = "default"
	ReplicaIdentityNothing ReplicaIdentityMode = "nothing"
	ReplicaIdentityFull    ReplicaIdentityMode = "full"
	ReplicaIdentityIndex   ReplicaIdentityMode = "index"
)

type ReplicaIdentity struct {
	Mode ReplicaIdentityMode `json:"mode"`
	// Index is set only for ReplicaIdentityIndex.
	Index string `json:"index,omitempty"`
}

// RowSecurity is the row-level security of a table. Policies take effect only once it is enabled.
type RowSecurity struct {
	Enabled  bool     `json:"enabled,omitzero"`
	Forced   bool     `json:"forced,omitzero"`
	Policies []Policy `json:"policies,omitempty"`
}

// Column is a column of a table, view, materialized view or composite type, listed in order without dropped columns.
// NOT NULL is not part of it but a constraint of the table.
type Column struct {
	Name string `json:"name"`
	Type string `json:"type"`
	// Collation is set only when it differs from the default collation of the type.
	Collation *QualifiedName  `json:"collation,omitzero"`
	Default   string          `json:"default,omitempty"`
	Generated *Generated      `json:"generated,omitzero"`
	Identity  *ColumnIdentity `json:"identity,omitzero"`
	// Storage is set only when it differs from the default storage of the type.
	Storage          ColumnStorage     `json:"storage,omitempty"`
	Compression      ColumnCompression `json:"compression,omitempty"`
	StatisticsTarget *int              `json:"statisticsTarget,omitzero"`
	Options          []string          `json:"options,omitempty"`

	ACL     []Privilege `json:"acl,omitzero"`
	Comment *string     `json:"comment,omitzero"`
}

type GeneratedKind string

const (
	GeneratedStored  GeneratedKind = "stored"
	GeneratedVirtual GeneratedKind = "virtual"
)

type Generated struct {
	Kind       GeneratedKind `json:"kind"`
	Expression string        `json:"expression"`
}

type IdentityGeneration string

const (
	IdentityAlways    IdentityGeneration = "always"
	IdentityByDefault IdentityGeneration = "by default"
)

type ColumnIdentity struct {
	Generation IdentityGeneration `json:"generation"`
	// Sequence is nil on partitions, which share the identity sequence of their partitioned parent.
	Sequence *IdentitySequence `json:"sequence,omitzero"`
}

// IdentitySequence is the sequence behind an identity column. Its owner is the owner of the table.
type IdentitySequence struct {
	QualifiedName
	SequenceOptions
	Unlogged bool        `json:"unlogged,omitzero"`
	ACL      []Privilege `json:"acl,omitzero"`
	Comment  *string     `json:"comment,omitzero"`
}

type ColumnStorage string

const (
	ColumnStoragePlain    ColumnStorage = "plain"
	ColumnStorageExternal ColumnStorage = "external"
	ColumnStorageMain     ColumnStorage = "main"
	ColumnStorageExtended ColumnStorage = "extended"
)

type ColumnCompression string

const (
	ColumnCompressionPGLZ ColumnCompression = "pglz"
	ColumnCompressionLZ4  ColumnCompression = "lz4"
)

type ConstraintType string

const (
	ConstraintPrimaryKey ConstraintType = "primary key"
	ConstraintUnique     ConstraintType = "unique"
	ConstraintCheck      ConstraintType = "check"
	ConstraintForeignKey ConstraintType = "foreign key"
	ConstraintExclusion  ConstraintType = "exclusion"
	ConstraintNotNull    ConstraintType = "not null"
)

// Constraint is a table or domain constraint. Foreign keys that partitions inherit from their parent are not listed;
// the other constraints of partitions are listed with the parent constraint they come from.
type Constraint struct {
	Name       string         `json:"name"`
	Type       ConstraintType `json:"type"`
	Definition string         `json:"definition"`
	// Index is set for primary key, unique and exclusion constraints.
	Index             *ConstraintIndex `json:"index,omitzero"`
	Deferrable        bool             `json:"deferrable,omitzero"`
	InitiallyDeferred bool             `json:"initiallyDeferred,omitzero"`
	Validated         bool             `json:"validated"`
	WithoutOverlaps   bool             `json:"withoutOverlaps,omitzero"`
	// Parent is the parent's constraint that a partition's constraint is attached to or, if check or not-null, inherited from.
	Parent *Identity `json:"parent,omitzero"`
	// Local marks an inherited check or not-null constraint that the partition also defines itself, so it outlives the
	// parent's. It is set only for constraints that are not valid. For validated ones a plan does not preserve the
	// difference, as pg_dump does not.
	Local      bool           `json:"local,omitzero"`
	References *QualifiedName `json:"references,omitzero"`

	Comment      *string    `json:"comment,omitzero"`
	Dependencies []Identity `json:"dependencies,omitempty"`
}

// ConstraintIndex is the index behind a constraint. The server keeps its name equal to the constraint's.
type ConstraintIndex struct {
	Definition string `json:"definition"`
	// Options are the storage parameters, which the definition of a primary key or unique constraint leaves out.
	Options           []string                `json:"options,omitempty"`
	StatisticsTargets []IndexStatisticsTarget `json:"statisticsTargets,omitempty"`
	// Parent is the index of the partitioned parent this index is attached to. It need not back a constraint.
	Parent  *Identity `json:"parent,omitzero"`
	Comment *string   `json:"comment,omitzero"`
}

// Index is an index that does not back a constraint.
type Index struct {
	Name       string `json:"name"`
	Definition string `json:"definition"`
	// Parent is the index of the partitioned parent this index is attached to.
	Parent            *Identity               `json:"parent,omitzero"`
	StatisticsTargets []IndexStatisticsTarget `json:"statisticsTargets,omitempty"`
	Comment           *string                 `json:"comment,omitzero"`
	Dependencies      []Identity              `json:"dependencies,omitempty"`
}

type IndexStatisticsTarget struct {
	// Column is the 1-based position of the column in the index.
	Column int `json:"column"`
	Target int `json:"target"`
}

// TriggerState is when a trigger fires, depending on session_replication_role.
type TriggerState string

const (
	// TriggerEnabled is the default state: the trigger fires unless the session is a replica.
	TriggerEnabled  TriggerState = "enabled"
	TriggerDisabled TriggerState = "disabled"
	TriggerReplica  TriggerState = "replica"
	TriggerAlways   TriggerState = "always"
)

// Trigger is a trigger on a table or view. Triggers that partitions inherit from their parent are not listed.
type Trigger struct {
	Name string `json:"name"`
	// Definition is the CREATE TRIGGER statement pg_get_triggerdef renders.
	Definition string       `json:"definition"`
	Enabled    TriggerState `json:"enabled"`
	// References is the table a constraint trigger names in its FROM clause.
	References *QualifiedName `json:"references,omitzero"`
	// Constraint is set for constraint triggers.
	Constraint *TriggerConstraint `json:"constraint,omitzero"`

	Comment      *string    `json:"comment,omitzero"`
	Dependencies []Identity `json:"dependencies,omitempty"`
}

// TriggerConstraint is the constraint behind a constraint trigger, which SET CONSTRAINTS names.
type TriggerConstraint struct {
	// Name differs from the trigger's name once either of them is renamed.
	Name    string  `json:"name"`
	Comment *string `json:"comment,omitzero"`
}

type ClonedTrigger struct {
	Name string `json:"name"`
	// Enabled is empty when the state is that of the parent's trigger.
	Enabled TriggerState `json:"enabled,omitempty"`
	// Constraint is the name of the constraint behind a constraint trigger. It is empty when that is the trigger's name.
	Constraint string `json:"constraint,omitempty"`
}

type PolicyCommand string

const (
	PolicyAll    PolicyCommand = "ALL"
	PolicySelect PolicyCommand = "SELECT"
	PolicyInsert PolicyCommand = "INSERT"
	PolicyUpdate PolicyCommand = "UPDATE"
	PolicyDelete PolicyCommand = "DELETE"
)

type Policy struct {
	Name        string        `json:"name"`
	Restrictive bool          `json:"restrictive,omitzero"`
	Command     PolicyCommand `json:"command"`
	// Roles are sorted, and empty for PUBLIC.
	Roles     []string `json:"roles,omitempty"`
	Using     string   `json:"using,omitempty"`
	WithCheck string   `json:"withCheck,omitempty"`

	Comment      *string    `json:"comment,omitzero"`
	Dependencies []Identity `json:"dependencies,omitempty"`
}

type View struct {
	QualifiedName
	// Definition is the query pg_get_viewdef renders.
	Definition string `json:"definition"`
	// Options holds security_barrier, security_invoker and check_option.
	Options []string `json:"options,omitempty"`
	// Columns are the columns of the query. Only Default, ACL and Comment can be set on them.
	Columns  []Column  `json:"columns"`
	Triggers []Trigger `json:"triggers,omitempty"`

	Owner        string      `json:"owner"`
	ACL          []Privilege `json:"acl,omitzero"`
	Comment      *string     `json:"comment,omitzero"`
	Dependencies []Identity  `json:"dependencies,omitempty"`
}

// MaterializedView is a materialized view. Its rows are data; Populated records whether it holds any.
type MaterializedView struct {
	QualifiedName
	// Definition is the query pg_get_viewdef renders.
	Definition   string   `json:"definition"`
	Populated    bool     `json:"populated,omitzero"`
	AccessMethod string   `json:"accessMethod"`
	Options      []string `json:"options,omitempty"`
	Toast        Toast    `json:"toast,omitzero"`
	ClusterIndex string   `json:"clusterIndex,omitempty"`
	// Columns are the columns of the query. Only Storage, Compression, StatisticsTarget, Options, ACL and Comment can be set on them.
	Columns []Column `json:"columns"`
	Indexes []Index  `json:"indexes,omitempty"`

	Owner        string      `json:"owner"`
	ACL          []Privilege `json:"acl,omitzero"`
	Comment      *string     `json:"comment,omitzero"`
	Dependencies []Identity  `json:"dependencies,omitempty"`
}

// Statistics is an extended statistics object.
type Statistics struct {
	QualifiedName
	// Table is the table or materialized view the statistics are about.
	Table QualifiedName `json:"table"`
	// Definition is the CREATE STATISTICS statement pg_get_statisticsobjdef renders.
	Definition       string `json:"definition"`
	StatisticsTarget *int   `json:"statisticsTarget,omitzero"`

	Owner        string     `json:"owner"`
	Comment      *string    `json:"comment,omitzero"`
	Dependencies []Identity `json:"dependencies,omitempty"`
}

type DefaultPrivilegeObjectType string

const (
	DefaultPrivilegeTables       DefaultPrivilegeObjectType = "tables"
	DefaultPrivilegeSequences    DefaultPrivilegeObjectType = "sequences"
	DefaultPrivilegeFunctions    DefaultPrivilegeObjectType = "functions"
	DefaultPrivilegeTypes        DefaultPrivilegeObjectType = "types"
	DefaultPrivilegeSchemas      DefaultPrivilegeObjectType = "schemas"
	DefaultPrivilegeLargeObjects DefaultPrivilegeObjectType = "large objects"
)

// DefaultPrivileges is the ACL that objects of one type get when Role creates them.
type DefaultPrivileges struct {
	Role string `json:"role"`
	// Schema is empty for default privileges that apply in every schema.
	Schema     string                     `json:"schema,omitempty"`
	ObjectType DefaultPrivilegeObjectType `json:"objectType"`
	ACL        []Privilege                `json:"acl"`
}
