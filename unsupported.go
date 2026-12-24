// Copyright 2026 Neko Works LLC. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Proprietary

package pgschema

import (
	"cmp"
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
)

type UnsupportedObject struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
}

func compareUnsupportedObjects(a, b UnsupportedObject) int {
	return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Name, b.Name))
}

// UnsupportedError lists every object that prevented Inspect from returning a complete model.
type UnsupportedError struct {
	Objects []UnsupportedObject
}

func (e *UnsupportedError) Error() string {
	names := make([]string, 0, len(e.Objects))
	for _, object := range e.Objects {
		names = append(names, object.Kind+" "+object.Name)
	}

	return "pgschema: unsupported objects: " + strings.Join(names, "; ")
}

// unsupportedCheck finds objects of one kind. Its query returns one text column naming each object.
type unsupportedCheck struct {
	kind  string
	query string
}

var unsupportedChecks = []unsupportedCheck{
	{"rule", `SELECT pg_catalog.format('%I on %I.%I', r.rulename, n.nspname, c.relname) FROM pg_catalog.pg_rewrite r
		JOIN pg_catalog.pg_class c ON c.oid = r.ev_class JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
		WHERE r.rulename <> '_RETURN' AND ` + userRelation},
	{"event trigger", `SELECT pg_catalog.format('%I', e.evtname) FROM pg_catalog.pg_event_trigger e
		WHERE ` + notExtensionMember("pg_catalog.pg_event_trigger", "e.oid")},
	{"publication", `SELECT pg_catalog.format('%I', p.pubname) FROM pg_catalog.pg_publication p`},
	{"subscription", `SELECT pg_catalog.format('%I', s.subname) FROM pg_catalog.pg_subscription s
		JOIN pg_catalog.pg_database d ON d.oid = s.subdbid WHERE d.datname = pg_catalog.current_database()`},
	{"foreign-data wrapper", `SELECT pg_catalog.format('%I', w.fdwname) FROM pg_catalog.pg_foreign_data_wrapper w
		WHERE ` + notExtensionMember("pg_catalog.pg_foreign_data_wrapper", "w.oid")},
	{"foreign server", `SELECT pg_catalog.format('%I', s.srvname) FROM pg_catalog.pg_foreign_server s
		WHERE ` + notExtensionMember("pg_catalog.pg_foreign_server", "s.oid")},
	{"user mapping", `SELECT pg_catalog.format('for %I on server %I', m.usename, m.srvname) FROM pg_catalog.pg_user_mappings m`},
	{"foreign table", `SELECT pg_catalog.format('%I.%I', n.nspname, c.relname) FROM pg_catalog.pg_class c
		JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
		WHERE c.relkind = 'f' AND ` + userRelation},
	{"unknown relation kind", `SELECT pg_catalog.format('%I.%I (relkind %L)', n.nspname, c.relname, c.relkind) FROM pg_catalog.pg_class c
		JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
		WHERE c.relkind NOT IN ('r', 'p', 'v', 'm', 'S', 'c', 'f', 'i', 'I', 't') AND ` + userRelation},
	{"table inheritance", `SELECT pg_catalog.format('%I.%I inherits %I.%I', n.nspname, c.relname, parent_namespace.nspname, parent.relname)
		FROM pg_catalog.pg_inherits i
		JOIN pg_catalog.pg_class c ON c.oid = i.inhrelid JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
		JOIN pg_catalog.pg_class parent ON parent.oid = i.inhparent JOIN pg_catalog.pg_namespace parent_namespace ON parent_namespace.oid = parent.relnamespace
		WHERE c.relkind IN ('r', 'p', 'f') AND NOT c.relispartition AND ` + userRelation},
	{"typed table", `SELECT pg_catalog.format('%I.%I', n.nspname, c.relname) FROM pg_catalog.pg_class c
		JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
		WHERE c.relkind IN ('r', 'p') AND c.reloftype <> 0 AND ` + userRelation},
	{"operator", `SELECT pg_catalog.format('%I.%s(%s, %s)', n.nspname, o.oprname,
			COALESCE(pg_catalog.format_type(NULLIF(o.oprleft, 0), NULL), 'NONE'), COALESCE(pg_catalog.format_type(NULLIF(o.oprright, 0), NULL), 'NONE'))
		FROM pg_catalog.pg_operator o JOIN pg_catalog.pg_namespace n ON n.oid = o.oprnamespace
		WHERE ` + userSchema + ` AND ` + notExtensionMember("pg_catalog.pg_operator", "o.oid")},
	{"operator class", `SELECT pg_catalog.format('%I.%I using %I', n.nspname, o.opcname, a.amname) FROM pg_catalog.pg_opclass o
		JOIN pg_catalog.pg_namespace n ON n.oid = o.opcnamespace JOIN pg_catalog.pg_am a ON a.oid = o.opcmethod
		WHERE ` + userSchema + ` AND ` + notExtensionMember("pg_catalog.pg_opclass", "o.oid")},
	{"operator family", `SELECT pg_catalog.format('%I.%I using %I', n.nspname, o.opfname, a.amname) FROM pg_catalog.pg_opfamily o
		JOIN pg_catalog.pg_namespace n ON n.oid = o.opfnamespace JOIN pg_catalog.pg_am a ON a.oid = o.opfmethod
		WHERE ` + userSchema + ` AND ` + notExtensionMember("pg_catalog.pg_opfamily", "o.oid")},
	{"cast", `SELECT pg_catalog.format('(%s AS %s)', pg_catalog.format_type(c.castsource, NULL), pg_catalog.format_type(c.casttarget, NULL))
		FROM pg_catalog.pg_cast c WHERE c.oid >= 16384 AND ` + notExtensionMember("pg_catalog.pg_cast", "c.oid")},
	{"conversion", `SELECT pg_catalog.format('%I.%I', n.nspname, c.conname) FROM pg_catalog.pg_conversion c
		JOIN pg_catalog.pg_namespace n ON n.oid = c.connamespace
		WHERE ` + userSchema + ` AND ` + notExtensionMember("pg_catalog.pg_conversion", "c.oid")},
	{"aggregate", `SELECT pg_catalog.format('%I.%I(%s)', n.nspname, p.proname, pg_catalog.pg_get_function_identity_arguments(p.oid))
		FROM pg_catalog.pg_proc p JOIN pg_catalog.pg_namespace n ON n.oid = p.pronamespace
		WHERE p.prokind = 'a' AND ` + userSchema + ` AND ` + notExtensionMember("pg_catalog.pg_proc", "p.oid")},
	{"range type", userTypes("t.typtype = 'r'")},
	{"multirange type", userTypes("t.typtype = 'm'")},
	// Array types depend internally on their element type and come and go with it.
	{"base type", userTypes(`t.typtype IN ('b', 'p') AND NOT EXISTS (SELECT FROM pg_catalog.pg_depend array_element
		WHERE array_element.classid = 'pg_catalog.pg_type'::pg_catalog.regclass AND array_element.objid = t.oid AND array_element.deptype = 'i')`)},
	{"collation", `SELECT pg_catalog.format('%I.%I', n.nspname, c.collname) FROM pg_catalog.pg_collation c
		JOIN pg_catalog.pg_namespace n ON n.oid = c.collnamespace
		WHERE ` + userSchema + ` AND ` + notExtensionMember("pg_catalog.pg_collation", "c.oid")},
	{"text search configuration", textSearchObjects("pg_ts_config", "cfgname", "cfgnamespace")},
	{"text search dictionary", textSearchObjects("pg_ts_dict", "dictname", "dictnamespace")},
	{"text search parser", textSearchObjects("pg_ts_parser", "prsname", "prsnamespace")},
	{"text search template", textSearchObjects("pg_ts_template", "tmplname", "tmplnamespace")},
	{"transform", `SELECT pg_catalog.format('for %s language %I', pg_catalog.format_type(t.trftype, NULL), l.lanname)
		FROM pg_catalog.pg_transform t JOIN pg_catalog.pg_language l ON l.oid = t.trflang
		WHERE t.oid >= 16384 AND ` + notExtensionMember("pg_catalog.pg_transform", "t.oid")},
	{"access method", `SELECT pg_catalog.format('%I', a.amname) FROM pg_catalog.pg_am a
		WHERE a.oid >= 16384 AND ` + notExtensionMember("pg_catalog.pg_am", "a.oid")},
	{"procedural language", `SELECT pg_catalog.format('%I', l.lanname) FROM pg_catalog.pg_language l
		WHERE l.oid >= 16384 AND ` + notExtensionMember("pg_catalog.pg_language", "l.oid")},
	{"large object", `SELECT l.oid::pg_catalog.text FROM pg_catalog.pg_largeobject_metadata l`},
	{"non-default tablespace", `SELECT pg_catalog.format('%I.%I in %I', n.nspname, c.relname, s.spcname) FROM pg_catalog.pg_class c
		JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace JOIN pg_catalog.pg_tablespace s ON s.oid = c.reltablespace
		WHERE ` + userRelation + `
		UNION ALL
		SELECT pg_catalog.format('database %I in %I', d.datname, s.spcname) FROM pg_catalog.pg_database d
		JOIN pg_catalog.pg_tablespace s ON s.oid = d.dattablespace
		WHERE d.datname = pg_catalog.current_database() AND s.spcname <> 'pg_default'`},
	// Only ATTACH PARTITION leaves a partition's not-null constraint both purely inherited and under a name of its own. The plan
	// attaches partitions before the data load, and constraints that are not valid must follow it.
	{"NOT VALID not-null constraint attached under its own name", `SELECT pg_catalog.format('%I on %I.%I', k.conname, n.nspname, c.relname)
		FROM pg_catalog.pg_constraint k
		JOIN pg_catalog.pg_class c ON c.oid = k.conrelid JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
		JOIN pg_catalog.pg_attribute a ON a.attrelid = k.conrelid AND a.attnum = k.conkey[1]
		JOIN pg_catalog.pg_inherits i ON i.inhrelid = k.conrelid
		JOIN pg_catalog.pg_attribute parent_column ON parent_column.attrelid = i.inhparent AND parent_column.attname = a.attname
		JOIN pg_catalog.pg_constraint parent ON parent.conrelid = i.inhparent AND parent.contype = 'n' AND parent.conkey[1] = parent_column.attnum
		WHERE k.contype = 'n' AND NOT k.convalidated AND NOT k.conislocal AND k.conname <> parent.conname AND c.relispartition AND ` + userRelation},
	// ALTER TABLE ... DISABLE TRIGGER ALL also changes the triggers that implement foreign keys and deferrable unique constraints.
	{"internal trigger in a changed state", `SELECT pg_catalog.format('of constraint %I on %I.%I', k.conname, n.nspname, c.relname)
		FROM pg_catalog.pg_trigger t
		JOIN pg_catalog.pg_constraint k ON k.oid = t.tgconstraint
		JOIN pg_catalog.pg_class c ON c.oid = t.tgrelid JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
		WHERE k.contype <> 't' AND t.tgenabled <> 'O' AND ` + userSchema},
	// Creating the trigger creates a constraint with the trigger's name, before the plan can give it its own.
	{"constraint trigger renamed to the name of another constraint", `SELECT pg_catalog.format('%I on %I.%I', t.tgname, n.nspname, c.relname)
		FROM pg_catalog.pg_trigger t
		JOIN pg_catalog.pg_constraint k ON k.oid = t.tgconstraint AND k.contype = 't' AND k.conname <> t.tgname
		JOIN pg_catalog.pg_constraint other ON other.conrelid = t.tgrelid AND other.conname = t.tgname
		JOIN pg_catalog.pg_class c ON c.oid = t.tgrelid JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
		WHERE ` + userRelation},
	{"security label", `SELECT pg_catalog.format('%s on %s', l.provider, pg_catalog.pg_describe_object(l.classoid, l.objoid, l.objsubid))
		FROM pg_catalog.pg_seclabel l
		UNION ALL
		SELECT pg_catalog.format('%s on database %I', l.provider, d.datname) FROM pg_catalog.pg_shseclabel l
		JOIN pg_catalog.pg_database d ON d.oid = l.objoid
		WHERE l.classoid = 'pg_catalog.pg_database'::pg_catalog.regclass AND d.datname = pg_catalog.current_database()`},
	// Dropping the index leaves a state that only creating and dropping such an index again reproduces.
	{"replica identity index that was dropped", `SELECT pg_catalog.format('%I.%I', n.nspname, c.relname) FROM pg_catalog.pg_class c
		JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
		WHERE c.relreplident = 'i' AND NOT EXISTS (SELECT FROM pg_catalog.pg_index i WHERE i.indrelid = c.oid AND i.indisreplident) AND ` + userRelation},
	// ALTER ... DEPENDS ON EXTENSION makes dropping the extension drop the object.
	{"explicit dependency on an extension", `SELECT pg_catalog.format('%s on extension %I', pg_catalog.pg_describe_object(d.classid, d.objid, d.objsubid), e.extname)
		FROM pg_catalog.pg_depend d JOIN pg_catalog.pg_extension e ON e.oid = d.refobjid
		WHERE d.deptype = 'x' AND d.refclassid = 'pg_catalog.pg_extension'::pg_catalog.regclass`},
	{"comment on a row or array type", `SELECT pg_catalog.format('%I.%I', n.nspname, t.typname) FROM pg_catalog.pg_description d
		JOIN pg_catalog.pg_type t ON t.oid = d.objoid JOIN pg_catalog.pg_namespace n ON n.oid = t.typnamespace
		WHERE d.classoid = 'pg_catalog.pg_type'::pg_catalog.regclass
			AND (EXISTS (SELECT FROM pg_catalog.pg_class c WHERE c.oid = t.typrelid AND c.relkind <> 'c')
				OR EXISTS (SELECT FROM pg_catalog.pg_type element WHERE element.typarray = t.oid))
			AND ` + userType},
	{"comment on the constraint of an inherited foreign key or trigger", `SELECT pg_catalog.format('%I on %I.%I', k.conname, n.nspname, c.relname)
		FROM pg_catalog.pg_description d
		JOIN pg_catalog.pg_constraint k ON k.oid = d.objoid
		JOIN pg_catalog.pg_class c ON c.oid = k.conrelid JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
		WHERE d.classoid = 'pg_catalog.pg_constraint'::pg_catalog.regclass AND (k.contype = 'f' AND k.conparentid <> 0
				OR EXISTS (SELECT FROM pg_catalog.pg_trigger t WHERE t.tgconstraint = k.oid AND NOT t.tgisinternal AND t.tgparentid <> 0))
			AND ` + userRelation},
	{"comment on an inherited or internal trigger", `SELECT pg_catalog.format('%I on %I.%I', t.tgname, n.nspname, c.relname)
		FROM pg_catalog.pg_description d
		JOIN pg_catalog.pg_trigger t ON t.oid = d.objoid
		JOIN pg_catalog.pg_class c ON c.oid = t.tgrelid JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
		WHERE d.classoid = 'pg_catalog.pg_trigger'::pg_catalog.regclass AND (t.tgisinternal OR t.tgparentid <> 0) AND ` + userRelation},
	{"privilege granted by a role other than the owner", `SELECT pg_catalog.format('%s to %s by %s', pg_catalog.pg_describe_object(a.class, a.object, a.subobject),
			CASE WHEN grant_.grantee = 0 THEN 'PUBLIC' ELSE pg_catalog.quote_ident(pg_catalog.pg_get_userbyid(grant_.grantee)) END,
			pg_catalog.quote_ident(pg_catalog.pg_get_userbyid(grant_.grantor)))
		FROM (` + userACLs + `) a, pg_catalog.aclexplode(a.acl) grant_
		WHERE grant_.grantor <> a.owner`},
	{"privilege on a configuration parameter", `SELECT p.parname FROM pg_catalog.pg_parameter_acl p`},
	{"changed privileges on a row type", `SELECT pg_catalog.format('%I.%I', n.nspname, t.typname) FROM pg_catalog.pg_type t
		JOIN pg_catalog.pg_namespace n ON n.oid = t.typnamespace JOIN pg_catalog.pg_class c ON c.oid = t.typrelid
		WHERE c.relkind <> 'c' AND t.typacl IS NOT NULL AND ` + userType},
	// Like pg_dump, the check skips information_schema, which has no initial privileges recorded. The public schema is part of the model.
	{"changed privileges on a system or extension object", `SELECT pg_catalog.pg_describe_object(a.class, a.object, a.subobject)
		FROM (` + allACLs + `) a
		LEFT JOIN pg_catalog.pg_init_privs initial ON initial.classoid = a.class AND initial.objoid = a.object AND initial.objsubid = a.subobject
		WHERE (a.object < 16384 OR EXISTS (SELECT FROM pg_catalog.pg_depend extension_member
				WHERE extension_member.classid = a.class AND extension_member.objid = a.object AND extension_member.deptype = 'e'))
			AND a.acl IS DISTINCT FROM initial.initprivs
			AND a.namespace <> 'information_schema'::pg_catalog.regnamespace
			AND NOT (a.class = 'pg_catalog.pg_namespace'::pg_catalog.regclass AND a.object IS NOT DISTINCT FROM pg_catalog.to_regnamespace('public'))`},
}

func userTypes(condition string) string {
	return `SELECT pg_catalog.format('%I.%I', n.nspname, t.typname) FROM pg_catalog.pg_type t
		JOIN pg_catalog.pg_namespace n ON n.oid = t.typnamespace
		WHERE ` + condition + ` AND ` + userType
}

func textSearchObjects(catalog, nameColumn, namespaceColumn string) string {
	return fmt.Sprintf(`SELECT pg_catalog.format('%%I.%%I', n.nspname, o.%[2]s) FROM pg_catalog.%[1]s o
		JOIN pg_catalog.pg_namespace n ON n.oid = o.%[3]s
		WHERE %[4]s AND %[5]s`, catalog, nameColumn, namespaceColumn, userSchema, notExtensionMember("pg_catalog."+catalog, "o.oid"))
}

// userACLs lists every ACL that is not NULL of the objects the model can hold, including default privileges, with the
// role that owns them, which grants every entry.
var userACLs = `SELECT 'pg_catalog.pg_namespace'::pg_catalog.regclass AS class, n.oid AS object, 0 AS subobject, n.nspacl AS acl, n.nspowner AS owner
	FROM pg_catalog.pg_namespace n
	WHERE n.nspacl IS NOT NULL AND ` + userSchema + ` AND ` + notExtensionMember("pg_catalog.pg_namespace", "n.oid") + `
	UNION ALL
	SELECT 'pg_catalog.pg_class'::pg_catalog.regclass, c.oid, 0, c.relacl, c.relowner FROM pg_catalog.pg_class c
	JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
	WHERE c.relacl IS NOT NULL AND ` + userRelation + `
	UNION ALL
	SELECT 'pg_catalog.pg_class'::pg_catalog.regclass, c.oid, a.attnum, a.attacl, c.relowner FROM pg_catalog.pg_attribute a
	JOIN pg_catalog.pg_class c ON c.oid = a.attrelid JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
	WHERE pg_catalog.cardinality(a.attacl) > 0 AND ` + userRelation + `
	UNION ALL
	SELECT 'pg_catalog.pg_proc'::pg_catalog.regclass, p.oid, 0, p.proacl, p.proowner FROM pg_catalog.pg_proc p
	JOIN pg_catalog.pg_namespace n ON n.oid = p.pronamespace
	WHERE p.proacl IS NOT NULL AND ` + userSchema + ` AND ` + notExtensionMember("pg_catalog.pg_proc", "p.oid") + `
	UNION ALL
	SELECT 'pg_catalog.pg_type'::pg_catalog.regclass, t.oid, 0, t.typacl, t.typowner FROM pg_catalog.pg_type t
	JOIN pg_catalog.pg_namespace n ON n.oid = t.typnamespace
	WHERE t.typacl IS NOT NULL AND ` + userType + `
	UNION ALL
	SELECT 'pg_catalog.pg_database'::pg_catalog.regclass, d.oid, 0, d.datacl, d.datdba FROM pg_catalog.pg_database d
	WHERE d.datacl IS NOT NULL AND d.datname = pg_catalog.current_database()
	UNION ALL
	SELECT 'pg_catalog.pg_default_acl'::pg_catalog.regclass, d.oid, 0, d.defaclacl, d.defaclrole FROM pg_catalog.pg_default_acl d`

// allACLs lists every ACL of the database, including NULL ones, with the namespace of the object, for comparison with
// pg_init_privs.
const allACLs = `SELECT 'pg_catalog.pg_namespace'::pg_catalog.regclass AS class, n.oid AS object, 0 AS subobject, n.nspacl AS acl, n.oid AS namespace
	FROM pg_catalog.pg_namespace n
	UNION ALL
	SELECT 'pg_catalog.pg_class'::pg_catalog.regclass, c.oid, 0, c.relacl, c.relnamespace FROM pg_catalog.pg_class c
	UNION ALL
	SELECT 'pg_catalog.pg_class'::pg_catalog.regclass, a.attrelid, a.attnum, a.attacl, c.relnamespace FROM pg_catalog.pg_attribute a
	JOIN pg_catalog.pg_class c ON c.oid = a.attrelid WHERE a.attnum > 0
	UNION ALL
	SELECT 'pg_catalog.pg_proc'::pg_catalog.regclass, p.oid, 0, p.proacl, p.pronamespace FROM pg_catalog.pg_proc p
	UNION ALL
	SELECT 'pg_catalog.pg_type'::pg_catalog.regclass, t.oid, 0, t.typacl, t.typnamespace FROM pg_catalog.pg_type t
	UNION ALL
	SELECT 'pg_catalog.pg_language'::pg_catalog.regclass, l.oid, 0, l.lanacl, 0 FROM pg_catalog.pg_language l
	UNION ALL
	SELECT 'pg_catalog.pg_foreign_data_wrapper'::pg_catalog.regclass, w.oid, 0, w.fdwacl, 0 FROM pg_catalog.pg_foreign_data_wrapper w
	UNION ALL
	SELECT 'pg_catalog.pg_foreign_server'::pg_catalog.regclass, s.oid, 0, s.srvacl, 0 FROM pg_catalog.pg_foreign_server s`

func (i *inspection) findUnsupported(ctx context.Context) error {
	queries := make([]string, 0, len(unsupportedChecks))
	for _, check := range unsupportedChecks {
		queries = append(queries, fmt.Sprintf("SELECT %s::pg_catalog.text, found.name FROM (%s) found(name)", quoteLiteral(check.kind), check.query))
	}

	rows, err := i.tx.Query(ctx, strings.Join(queries, "\nUNION ALL\n"))
	if err != nil {
		return err
	}

	i.unsupported, err = pgx.CollectRows(rows, pgx.RowToStructByPos[UnsupportedObject])
	return err
}
