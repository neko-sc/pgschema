// Copyright 2026 Neko Works LLC. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Proprietary

package pgschema_test

import (
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"reflect"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/require"

	"github.com/neko-sc/pgschema"
)

// requireEqualEncodings returns the JSON form of the value, having checked that encoding/json and encoding/json/v2 produce
// the same bytes and that both decode them to an equal value.
func requireEqualEncodings[T any](t *testing.T, value T) string {
	t.Helper()
	encoded, err := json.Marshal(value)
	require.NoError(t, err)
	// Whether to escape characters that are special in HTML and JavaScript is a default of the codec, not up to the value.
	encodedV2, err := jsonv2.Marshal(value, jsontext.EscapeForHTML(true), jsontext.EscapeForJS(true))
	require.NoError(t, err)
	require.Equal(t, string(encoded), string(encodedV2))

	var decoded, decodedV2 T
	require.NoError(t, json.Unmarshal(encoded, &decoded))
	require.Empty(t, cmp.Diff(value, decoded), "encoding/json")
	require.NoError(t, jsonv2.Unmarshal(encoded, &decodedV2))
	require.Empty(t, cmp.Diff(value, decodedV2), "encoding/json/v2")
	return string(encoded)
}

// TestACLEncoding checks that the JSON form tells the default privileges of an object, a nil ACL, from an empty ACL, and
// that the entry of a privilege for PUBLIC without grant option lists neither.
func TestACLEncoding(t *testing.T) {
	t.Parallel()
	require.JSONEq(t, `{"name": "defaults", "owner": ""}`, requireEqualEncodings(t, pgschema.Schema{Name: "defaults"}))
	require.JSONEq(t, `{"name": "none", "owner": "", "acl": []}`, requireEqualEncodings(t, pgschema.Schema{Name: "none", ACL: []pgschema.Privilege{}}))
	require.JSONEq(t, `{"name": "shared", "owner": "o", "acl": [{"grantor": "o", "privilege": "USAGE"}]}`,
		requireEqualEncodings(t, pgschema.Schema{Name: "shared", Owner: "o", ACL: []pgschema.Privilege{{Grantor: "o", Privilege: "USAGE"}}}))
}

// TestModelEncoding pins the shape of the JSON form where it differs from a flat list of fields. A change to it needs
// a new FormatVersion.
func TestModelEncoding(t *testing.T) {
	t.Parallel()
	require.JSONEq(t, `{
		"name": "application", "encoding": "UTF8", "owner": "", "settings": [],
		"locale": {"provider": "icu", "name": "en", "collate": "C", "ctype": "C", "icuRules": "&a < g"}
	}`, requireEqualEncodings(t, pgschema.Database{
		Name:     "application",
		Encoding: "UTF8",
		Locale:   pgschema.Locale{Provider: pgschema.LocaleProviderICU, Name: "en", Collate: "C", CType: "C", ICURules: "&a < g"},
		Settings: []pgschema.DatabaseSetting{},
	}))

	require.JSONEq(t, `{
		"schema": "public", "name": "days", "owner": "", "columns": [], "acl": [], "comment": "",
		"partition": {"key": "HASH (id)", "of": {"parent": {"schema": "public", "name": "years"}, "bound": "DEFAULT"}},
		"toast": {"options": ["autovacuum_enabled=false"]},
		"replicaIdentity": {"mode": "index", "index": "days_pkey"},
		"rowSecurity": {"enabled": true, "forced": true, "policies": [{"name": "all", "command": "ALL"}]},
		"constraints": [{
			"name": "days_pkey", "type": "primary key", "definition": "PRIMARY KEY (id)", "validated": true,
			"index": {"definition": "CREATE UNIQUE INDEX ...", "options": ["fillfactor=80"]}
		}, {
			"name": "days_id", "type": "not null", "definition": "NOT NULL id NOT VALID", "validated": false, "local": true,
			"parent": {"kind": "constraint", "schema": "public", "table": "years", "name": "years_id"}
		}],
		"triggers": [{"name": "renamed", "definition": "CREATE ...", "enabled": "enabled", "constraint": {"name": "original"}}],
		"clonedTriggers": [{"name": "cloned", "constraint": "original"}]
	}`, requireEqualEncodings(t, pgschema.Table{
		Schema:          "public",
		Name:            "days",
		Partition:       pgschema.Partition{Key: "HASH (id)", Of: &pgschema.PartitionOf{Parent: pgschema.QualifiedName{Schema: "public", Name: "years"}, Bound: "DEFAULT"}},
		Toast:           pgschema.Toast{Options: []string{"autovacuum_enabled=false"}},
		ReplicaIdentity: pgschema.ReplicaIdentity{Mode: pgschema.ReplicaIdentityIndex, Index: "days_pkey"},
		RowSecurity:     pgschema.RowSecurity{Enabled: true, Forced: true, Policies: []pgschema.Policy{{Name: "all", Command: pgschema.PolicyAll}}},
		Columns:         []pgschema.Column{},
		Constraints: []pgschema.Constraint{{
			Name:       "days_pkey",
			Type:       pgschema.ConstraintPrimaryKey,
			Definition: "PRIMARY KEY (id)",
			Index:      &pgschema.ConstraintIndex{Definition: "CREATE UNIQUE INDEX ...", Options: []string{"fillfactor=80"}},
			Validated:  true,
		}, {
			Name:       "days_id",
			Type:       pgschema.ConstraintNotNull,
			Definition: "NOT NULL id NOT VALID",
			Parent:     &pgschema.Identity{Kind: pgschema.KindConstraint, Schema: "public", Table: "years", Name: "years_id"},
			Local:      true,
		}},
		Triggers:       []pgschema.Trigger{{Name: "renamed", Definition: "CREATE ...", Enabled: pgschema.TriggerEnabled, Constraint: &pgschema.TriggerConstraint{Name: "original"}}},
		ClonedTriggers: []pgschema.ClonedTrigger{{Name: "cloned", Constraint: "original"}},
		ACL:            []pgschema.Privilege{},
		Comment:        new(""),
	}))
}

// TestEncodingKeepsEmptyValues checks that no value anywhere in a model gets lost for being empty, such as a comment
// without text or an ACL without entries.
func TestEncodingKeepsEmptyValues(t *testing.T) {
	t.Parallel()
	var model pgschema.Model
	fillWithEmptyValues(reflect.ValueOf(&model).Elem())
	requireEqualEncodings(t, model)
}

// fillWithEmptyValues points every pointer to an empty value and puts one into every list but ACLs, which it leaves without entries.
func fillWithEmptyValues(value reflect.Value) {
	switch value.Kind() {
	case reflect.Pointer:
		value.Set(reflect.New(value.Type().Elem()))
		fillWithEmptyValues(value.Elem())
	case reflect.Slice:
		value.Set(reflect.MakeSlice(value.Type(), 0, 1))
		if value.Type().Elem() != reflect.TypeFor[pgschema.Privilege]() {
			value.SetLen(1)
			fillWithEmptyValues(value.Index(0))
		}
	case reflect.Struct:
		for _, field := range value.Fields() {
			fillWithEmptyValues(field)
		}
	}
}
