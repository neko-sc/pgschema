// Copyright 2026 Neko Works LLC. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Proprietary

package pgschema

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Supported server major versions.
const (
	MinimumServerVersion = 18
	MaximumServerVersion = 19
)

// Querier begins the transaction that Inspect reads in. *pgx.Conn, *pgxpool.Pool and pgx.Tx satisfy it. A connection
// or pool is inspected in a read-only REPEATABLE READ transaction of its own. A transaction is inspected inside a
// savepoint, which leaves its settings untouched; it should be REPEATABLE READ, so that every query sees one snapshot.
type Querier interface {
	Begin(ctx context.Context) (pgx.Tx, error)
}

// inspectorSettings make every server rendering independent of the caller's session. They are local to the inspection.
const inspectorSettings = `SELECT
	pg_catalog.set_config('client_encoding', 'UTF8', true),
	pg_catalog.set_config('search_path', '', true),
	pg_catalog.set_config('DateStyle', 'ISO, YMD', true),
	pg_catalog.set_config('IntervalStyle', 'postgres', true),
	pg_catalog.set_config('TimeZone', 'UTC', true),
	pg_catalog.set_config('extra_float_digits', '3', true),
	pg_catalog.set_config('bytea_output', 'hex', true),
	pg_catalog.set_config('standard_conforming_strings', 'on', true),
	pg_catalog.set_config('quote_all_identifiers', 'off', true)`

// Inspect reads the schema of the database the querier is connected to. It fails with an *UnsupportedError that lists
// every object outside the supported set instead of returning a partial model. It does not lock the schema against
// changes, so it can also fail when another session changes it meanwhile.
func Inspect(ctx context.Context, querier Querier) (*Model, error) {
	tx, err := beginInspection(ctx, querier)
	if err != nil {
		return nil, fmt.Errorf("begin inspection: %w", err)
	}

	defer func() {
		// Once the caller's context is done, only a context of its own still restores the settings of the caller's transaction.
		rollbackContext, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = tx.Rollback(rollbackContext)
	}()

	if _, err := tx.Exec(ctx, inspectorSettings); err != nil {
		return nil, fmt.Errorf("apply inspection settings: %w", err)
	}

	var versionNumber int
	if err := tx.QueryRow(ctx, "SELECT pg_catalog.current_setting('server_version_num')::pg_catalog.int4").Scan(&versionNumber); err != nil {
		return nil, fmt.Errorf("read server version: %w", err)
	}

	version := versionNumber / 10000
	if version < MinimumServerVersion || version > MaximumServerVersion {
		return nil, fmt.Errorf("pgschema: PostgreSQL %d is not supported, use %d to %d", version, MinimumServerVersion, MaximumServerVersion)
	}

	inspection := &inspection{
		tx:        tx,
		model:     &Model{FormatVersion: FormatVersion, ServerVersion: version},
		objects:   make(map[catalogObject]Identity),
		relations: make(map[uint32]*relation),
	}

	for _, step := range []struct {
		name string
		run  func(context.Context) error
	}{
		{"unsupported objects", inspection.findUnsupported},
		{"privileges", inspection.inspectPrivileges},
		{"database", inspection.inspectDatabase},
		{"schemas", inspection.inspectSchemas},
		{"extensions", inspection.inspectExtensions},
		{"enums", inspection.inspectEnums},
		{"domains", inspection.inspectDomains},
		{"composite types", inspection.inspectCompositeTypes},
		{"functions", inspection.inspectFunctions},
		{"sequences", inspection.inspectSequences},
		{"tables", inspection.inspectTables},
		{"views", inspection.inspectViews},
		{"columns", inspection.inspectColumns},
		{"constraints", inspection.inspectConstraints},
		{"indexes", inspection.inspectIndexes},
		{"triggers", inspection.inspectTriggers},
		{"policies", inspection.inspectPolicies},
		{"statistics", inspection.inspectStatistics},
		{"default privileges", inspection.inspectDefaultPrivileges},
		{"dependencies", inspection.inspectDependencies},
	} {
		if err := step.run(ctx); err != nil {
			return nil, fmt.Errorf("inspect %s: %w", step.name, err)
		}
	}

	// PreData creates validated check and not-null constraints with their table or domain, and nothing else depends on those. All other
	// constraints and all indexes follow the data load, so what PreData creates cannot depend on one, as a view that groups by a primary key does.
	graph := inspection.model.preDataGraph()
	for _, node := range graph.nodes {
		for _, dependency := range graph.dependencies[node] {
			if dependency.Kind == KindConstraint || dependency.Kind == KindIndex {
				inspection.unsupported = append(inspection.unsupported,
					UnsupportedObject{Kind: "dependency on a post-data object", Name: node.String() + " depends on " + dependency.String()})
			}
		}
	}

	if _, err := graph.order(); err != nil {
		cycle, found := errors.AsType[*dependencyCycleError](err)
		if !found {
			return nil, err
		}

		inspection.unsupported = append(inspection.unsupported, UnsupportedObject{Kind: "dependency cycle", Name: cycle.members()})
	}

	if len(inspection.unsupported) > 0 {
		slices.SortFunc(inspection.unsupported, compareUnsupportedObjects)
		return nil, &UnsupportedError{Objects: slices.Compact(inspection.unsupported)}
	}

	return inspection.model, nil
}

func beginInspection(ctx context.Context, querier Querier) (pgx.Tx, error) {
	if connection, ok := querier.(interface {
		BeginTx(ctx context.Context, options pgx.TxOptions) (pgx.Tx, error)
	}); ok {
		return connection.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	}

	return querier.Begin(ctx)
}

// catalogObject is an object as pg_depend addresses it. It never leaves the inspection.
type catalogObject struct {
	class  uint32
	object uint32
}

// OIDs of the system catalogs, fixed across server versions.
const (
	classRelation         = 1259
	classType             = 1247
	classProcedure        = 1255
	classAttributeDefault = 2604
	classConstraint       = 2606
	classNamespace        = 2615
	classRewrite          = 2618
	classTrigger          = 2620
	classDatabase         = 1262
	classExtension        = 3079
	classPolicy           = 3256
	classStatistics       = 3381
	classDefaultACL       = 826
)

type inspection struct {
	tx          pgx.Tx
	model       *Model
	unsupported []UnsupportedObject
	// objects maps catalog objects to the model object they belong to, for dependency resolution.
	objects map[catalogObject]Identity
	// privileges holds every ACL that is not NULL. An ACL without entries is empty, never nil.
	privileges map[privilegeTarget][]Privilege
	tables     map[uint32]*Table
	// relations indexes the model objects with columns by the OID of their pg_class row.
	relations map[uint32]*relation
}

// relation is a model object with columns: a table, view, materialized view or composite type.
type relation struct {
	name    QualifiedName
	columns *[]Column
	// indexes and triggers are nil for relations that cannot have them.
	indexes  *[]Index
	triggers *[]Trigger
}

// rendering scans text that a server function renders. The functions read the current catalogs instead of the
// snapshot, so NULL means that the object was dropped since. What an object does not have is selected as empty text.
type rendering string

func (r *rendering) ScanText(text pgtype.Text) error {
	if !text.Valid {
		return errors.New("schema changed during inspection: the object was dropped")
	}

	*r = rendering(text.String)
	return nil
}

// userSchema keeps namespaces, aliased n, that are neither system, toast nor temporary schemas.
const userSchema = `n.nspname <> 'information_schema' AND n.nspname NOT LIKE 'pg\_%'`

var (
	// userRelation keeps relations, aliased c in namespaces aliased n, that belong to neither the system nor an extension.
	userRelation = userSchema + ` AND ` + notExtensionMember("pg_catalog.pg_class", "c.oid")
	// userType keeps types, aliased t in namespaces aliased n, that belong to neither the system nor an extension.
	userType = userSchema + ` AND ` + notExtensionMember("pg_catalog.pg_type", "t.oid")
)

func notExtensionMember(catalog, object string) string {
	return fmt.Sprintf(`NOT EXISTS (SELECT FROM pg_catalog.pg_depend extension_member
		WHERE extension_member.classid = '%s'::pg_catalog.regclass AND extension_member.objid = %s AND extension_member.deptype = 'e')`, catalog, object)
}
