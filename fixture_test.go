// Copyright 2026 Neko Works LLC. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Proprietary

package pgschema_test

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// fixture is a SQL script in testdata that builds a source database. Leading comment lines configure it:
//
//	-- requires: 19                          skip servers older than 19
//	-- database: LOCALE_PROVIDER = icu ...   append options to CREATE DATABASE
type fixture struct {
	name            string
	minimumVersion  int
	databaseOptions string
	sql             string
}

func loadFixtures(t *testing.T) []fixture {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join("testdata", "*.sql"))
	require.NoError(t, err)
	require.NotEmpty(t, paths)

	fixtures := make([]fixture, 0, len(paths))
	for _, path := range paths {
		content, err := os.ReadFile(path)
		require.NoError(t, err)

		loaded := fixture{name: strings.TrimSuffix(filepath.Base(path), ".sql"), sql: string(content)}
		for line := range strings.Lines(loaded.sql) {
			directive, found := strings.CutPrefix(strings.TrimSpace(line), "-- ")
			if !found {
				break
			}

			if version, found := strings.CutPrefix(directive, "requires: "); found {
				loaded.minimumVersion, err = strconv.Atoi(version)
				require.NoError(t, err, path)
			}

			if options, found := strings.CutPrefix(directive, "database: "); found {
				loaded.databaseOptions = options
			}
		}

		fixtures = append(fixtures, loaded)
	}

	return fixtures
}
