// Copyright 2026 Neko Works LLC. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Proprietary

package pgschema_test

import (
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/neko-sc/pgschema"
)

// TestDependenciesOnImplicitExtensionTypes checks that a column whose type comes with an extension's type or view, as
// an array type or a row type, makes its table depend on the extension.
func TestDependenciesOnImplicitExtensionTypes(t *testing.T) {
	t.Parallel()
	setup, err := os.ReadFile("testdata/extensions.sql")
	require.NoError(t, err)

	forEachCluster(t, func(t *testing.T, cluster *cluster) {
		dependencies := make(map[string][]pgschema.Identity)
		for _, table := range inspect(t, cluster.connect(t, createSourceDatabase(t, cluster, string(setup)))).Tables {
			dependencies[table.Name] = table.Dependencies
		}

		for table, extension := range map[string]string{"type_arrays": "citext", "row_types": "pg_buffercache", "row_type_arrays": "pg_buffercache"} {
			require.Equal(t, []pgschema.Identity{{Kind: pgschema.KindExtension, Name: extension}}, dependencies[table], table)
		}
	})
}
