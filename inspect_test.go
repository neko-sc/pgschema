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

// TestInspectRestoresSettingsWhenCanceled checks that an inspection canceled halfway leaves the settings of the
// caller's transaction as they were.
func TestInspectRestoresSettingsWhenCanceled(t *testing.T) {
	t.Parallel()
	forEachCluster(t, func(t *testing.T, cluster *cluster) {
		tx, err := cluster.connect(t, cluster.config.Database).Begin(t.Context())
		require.NoError(t, err)

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		_, err = pgschema.Inspect(ctx, &hookedTx{Tx: tx, afterExec: cancel})
		require.ErrorIs(t, err, context.Canceled)

		var searchPath string
		require.NoError(t, tx.QueryRow(t.Context(), "SHOW search_path").Scan(&searchPath))
		require.Equal(t, `"$user", public`, searchPath)
	})
}

// TestInspectReportsConcurrentChanges checks that Inspect fails, rather than panics or loses a definition, when another
// session has changed the schema since the snapshot of the caller's transaction.
func TestInspectReportsConcurrentChanges(t *testing.T) {
	t.Parallel()
	tests := []struct{ name, setup, change string }{
		{"partition bound", `CREATE TABLE p (a int) PARTITION BY LIST (a); CREATE TABLE p1 PARTITION OF p FOR VALUES IN (1)`, `DROP TABLE p1`},
		{"generated column", `CREATE TABLE t (a int, b int GENERATED ALWAYS AS (a * 2) STORED)`, `DROP TABLE t`},
		{"column default", `CREATE TABLE t (a int DEFAULT 1)`, `DROP TABLE t`},
		{"column type", `CREATE TYPE color AS ENUM ('red'); CREATE TABLE t (a color)`, `DROP TYPE color CASCADE`},
		{"policy", `CREATE TABLE t (a int); CREATE POLICY positive ON t USING (a > 0)`, `DROP TABLE t`},
	}

	forEachCluster(t, func(t *testing.T, cluster *cluster) {
		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				t.Parallel()
				database := createSourceDatabase(t, cluster, test.setup)
				tx, err := cluster.connect(t, database).BeginTx(t.Context(), pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
				require.NoError(t, err)
				_, err = tx.Exec(t.Context(), "SELECT 1")
				require.NoError(t, err)
				_, err = cluster.connect(t, database).Exec(t.Context(), test.change)
				require.NoError(t, err)

				_, err = pgschema.Inspect(t.Context(), tx)
				require.ErrorContains(t, err, "schema changed during inspection")
			})
		}

		// A READ COMMITTED transaction sees default privileges that did not exist when the inspection read the ACLs.
		t.Run("default privileges", func(t *testing.T) {
			t.Parallel()
			database := createSourceDatabase(t, cluster, "")
			tx, err := cluster.connect(t, database).Begin(t.Context())
			require.NoError(t, err)

			other := cluster.connect(t, database)
			schemas := 0
			_, err = pgschema.Inspect(t.Context(), &hookedTx{Tx: tx, beforeQuery: func() {
				schemas++
				_, err := other.Exec(t.Context(), fmt.Sprintf(`CREATE SCHEMA s%[1]d; ALTER DEFAULT PRIVILEGES IN SCHEMA s%[1]d GRANT SELECT ON TABLES TO PUBLIC`, schemas))
				require.NoError(t, err)
			}})
			require.ErrorContains(t, err, "schema changed during inspection")
		})
	})
}

// hookedTx calls its hooks, if set, around the statements of the savepoints begun in it.
type hookedTx struct {
	pgx.Tx
	afterExec   func()
	beforeQuery func()
}

func (h *hookedTx) Begin(ctx context.Context) (pgx.Tx, error) {
	savepoint, err := h.Tx.Begin(ctx)
	return &hookedTx{Tx: savepoint, afterExec: h.afterExec, beforeQuery: h.beforeQuery}, err
}

func (h *hookedTx) Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error) {
	if h.afterExec != nil {
		defer h.afterExec()
	}

	return h.Tx.Exec(ctx, sql, arguments...)
}

func (h *hookedTx) Query(ctx context.Context, sql string, arguments ...any) (pgx.Rows, error) {
	if h.beforeQuery != nil {
		h.beforeQuery()
	}

	return h.Tx.Query(ctx, sql, arguments...)
}
