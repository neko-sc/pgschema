// Copyright 2026 Neko Works LLC. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Proprietary

package pgschema_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"

	"github.com/neko-sc/pgschema"
)

// TestInspectRejectsUnsupportedVersions uses a fake server, because the tests have none of an unsupported version.
func TestInspectRejectsUnsupportedVersions(t *testing.T) {
	t.Parallel()
	for _, versionNumber := range []int{170000, 200000} {
		_, err := pgschema.Inspect(t.Context(), &versionServer{versionNumber: versionNumber})
		require.EqualError(t, err, fmt.Sprintf("pgschema: PostgreSQL %d is not supported, use 18 to 19", versionNumber/10000))
	}
}

// versionServer accepts every statement and answers every single-row query with its server_version_num.
type versionServer struct {
	pgx.Tx
	versionNumber int
}

func (s *versionServer) Begin(context.Context) (pgx.Tx, error) { return s, nil }

func (s *versionServer) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, nil
}

func (s *versionServer) QueryRow(context.Context, string, ...any) pgx.Row {
	return versionRow(s.versionNumber)
}

func (s *versionServer) Rollback(context.Context) error { return nil }

type versionRow int

func (r versionRow) Scan(destinations ...any) error {
	*destinations[0].(*int) = int(r)
	return nil
}
