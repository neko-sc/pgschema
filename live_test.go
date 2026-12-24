// Copyright 2026 Neko Works LLC. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Proprietary

package pgschema_test

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
)

// TestLiveDatabase checks the invariants of TestFixtures against the existing database that PGSCHEMA_LIVE_DSN connects
// to, which it only reads. See the README for the variables that configure it.
func TestLiveDatabase(t *testing.T) {
	t.Parallel()
	dsn := os.Getenv("PGSCHEMA_LIVE_DSN")
	if dsn == "" {
		t.Skip("PGSCHEMA_LIVE_DSN is not set")
	}

	config, err := pgx.ParseConfig(dsn)
	require.NoError(t, err)
	maintenance, err := pgxpool.New(t.Context(), dsn)
	require.NoError(t, err)
	t.Cleanup(maintenance.Close)

	live := &cluster{
		config:           config,
		maintenance:      maintenance,
		readOnlyDatabase: config.Database,
	}
	if container := os.Getenv("PGSCHEMA_LIVE_CONTAINER"); container != "" {
		live.run = func(ctx context.Context, command ...string) (string, error) {
			arguments := []string{"exec"}
			if config.Password != "" {
				arguments = append(arguments, "--env", "PGPASSWORD="+config.Password)
			}

			var stdout, stderr bytes.Buffer
			docker := exec.CommandContext(ctx, "docker", append(append(arguments, container), command...)...)
			docker.Stdout, docker.Stderr = &stdout, &stderr

			if err := docker.Run(); err != nil {
				return "", fmt.Errorf("%v: %w: %s", command, err, stderr.String())
			}

			return stdout.String(), nil
		}
	}

	requireInvariants(t, live, config.Database)
}
