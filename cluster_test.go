// Copyright 2026 Neko Works LLC. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Proprietary

package pgschema_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
)

var serverVersions = []int{18, 19}

// cluster is a PostgreSQL server the tests create databases on.
type cluster struct {
	version int
	// config and maintenance connect to the maintenance database, on which databases are created and dropped.
	config      *pgx.ConnConfig
	maintenance *pgxpool.Pool
	// run runs a command inside the server's container and returns its standard output. It is nil if there is no container.
	run func(ctx context.Context, command ...string) (string, error)
	// readOnlyDatabase names a database that connections must not change, not even with temporary tables.
	readOnlyDatabase string
}

var (
	// clusters starts each server version once, on first use.
	clusters = func() map[int]func() (*cluster, error) {
		byVersion := make(map[int]func() (*cluster, error), len(serverVersions))
		for _, version := range serverVersions {
			byVersion[version] = sync.OnceValues(func() (*cluster, error) { return startCluster(version) })
		}

		return byVersion
	}()

	// stops release what startCluster started. TestMain runs them newest first.
	stops      []func()
	stopsMutex sync.Mutex
)

func TestMain(m *testing.M) {
	code := m.Run()
	for _, stop := range slices.Backward(stops) {
		stop()
	}

	os.Exit(code)
}

func startCluster(version int) (*cluster, error) {
	ctx := context.Background()
	container, err := postgres.Run(ctx, fmt.Sprintf("postgres:%d", version),
		postgres.BasicWaitStrategies(),
		testcontainers.WithCmd("postgres", "-c", "fsync=off", "-c", "full_page_writes=off", "-c", "synchronous_commit=off", "-c", "max_connections=300"),
	)
	if container != nil {
		stopsMutex.Lock()
		stops = append(stops, func() { _ = container.Terminate(context.Background()) })
		stopsMutex.Unlock()
	}

	if err != nil {
		return nil, err
	}

	dsn, err := container.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		return nil, err
	}

	config, err := pgx.ParseConfig(dsn)
	if err != nil {
		return nil, err
	}

	maintenance, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, err
	}

	stopsMutex.Lock()
	stops = append(stops, maintenance.Close)
	stopsMutex.Unlock()

	return &cluster{
		version:     version,
		config:      config,
		maintenance: maintenance,
		run: func(ctx context.Context, command ...string) (string, error) {
			exitCode, output, err := container.Exec(ctx, command)
			if err != nil {
				return "", err
			}

			var stdout, stderr bytes.Buffer
			if _, err := stdcopy.StdCopy(&stdout, &stderr, output); err != nil {
				return "", err
			}

			if exitCode != 0 {
				return "", fmt.Errorf("%v exited with %d: %s", command, exitCode, stderr.String())
			}

			return stdout.String(), nil
		},
	}, nil
}

// forEachCluster runs the test on every supported server version, or on the newest one with -short.
func forEachCluster(t *testing.T, test func(t *testing.T, cluster *cluster)) {
	t.Helper()
	versions := serverVersions
	if testing.Short() {
		versions = serverVersions[len(serverVersions)-1:]
	}

	for _, version := range versions {
		t.Run(fmt.Sprintf("postgres-%d", version), func(t *testing.T) {
			t.Parallel()
			cluster, err := clusters[version]()
			require.NoError(t, err)
			test(t, cluster)
		})
	}
}

// connect opens a connection to a database of the cluster that closes when the test ends.
func (c *cluster) connect(t *testing.T, database string) *pgx.Conn {
	t.Helper()
	config := c.config.Copy()
	config.Database = database
	if database == c.readOnlyDatabase {
		config.RuntimeParams["default_transaction_read_only"] = "on"
	}

	connection, err := pgx.ConnectConfig(t.Context(), config)
	require.NoError(t, err)
	t.Cleanup(func() { _ = connection.Close(context.Background()) })
	return connection
}

// newDatabaseName returns a random name, so it is neither that of another test's database nor that of a database that a
// live server already has. It is distinctive enough to be replaced in pg_dump output.
func newDatabaseName() string {
	suffix := make([]byte, 8)
	_, _ = rand.Read(suffix)
	return fmt.Sprintf("pgschema_test_database_%x", suffix)
}

// createDatabase runs a CREATE DATABASE statement on the maintenance database and drops the database when the test
// ends. If the statement fails, the database of that name, if any, is not the test's to drop. A template database stops
// being one first, because templates cannot be dropped.
func (c *cluster) createDatabase(t *testing.T, name, statement string) error {
	t.Helper()
	if _, err := c.maintenance.Exec(t.Context(), statement); err != nil {
		return err
	}

	t.Cleanup(func() {
		ctx := context.Background()
		if _, err := c.maintenance.Exec(ctx, "UPDATE pg_catalog.pg_database SET datistemplate = false WHERE datname = $1", name); err != nil {
			t.Errorf("drop database %s: %v", name, err)
		}

		if _, err := c.maintenance.Exec(ctx, "DROP DATABASE "+pgx.Identifier{name}.Sanitize()+" WITH (FORCE)"); err != nil {
			t.Errorf("drop database %s: %v", name, err)
		}
	})
	return nil
}

func createSourceDatabase(t *testing.T, cluster *cluster, setup string) string {
	t.Helper()
	name := newDatabaseName()
	require.NoError(t, cluster.createDatabase(t, name, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize()+" TEMPLATE template0"))
	_, err := cluster.connect(t, name).Exec(t.Context(), setup)
	require.NoError(t, err)
	return name
}

// schemaDump returns pg_dump's schema-only output for the database, with the database name in the lines that name
// the database and the random \restrict keys of newer pg_dump versions replaced by placeholders.
func (c *cluster) schemaDump(t *testing.T, database string) string {
	t.Helper()
	dump, err := c.run(t.Context(), "pg_dump", "--username="+c.config.User, "--schema-only", "--create", "--dbname="+database)
	require.NoError(t, err)

	lines := strings.Split(dump, "\n")
	for position, line := range lines {
		if strings.HasPrefix(line, `\restrict `) || strings.HasPrefix(line, `\unrestrict `) {
			lines[position], _, _ = strings.Cut(line, " ")
		}

		if strings.Contains(line, "DATABASE") || strings.HasPrefix(line, `\connect `) {
			lines[position] = strings.ReplaceAll(lines[position], database, "<database>")
		}
	}

	return strings.Join(lines, "\n")
}

// runScript runs a SQL script with psql inside the server's container, stopping at the first error.
func (c *cluster) runScript(t *testing.T, database, script string) {
	t.Helper()
	_, err := c.run(t.Context(), "sh", "-c", "echo "+base64.StdEncoding.EncodeToString([]byte(script))+
		" | base64 -d | psql --no-psqlrc --quiet --set=ON_ERROR_STOP=1 --username="+c.config.User+" --dbname="+database)
	require.NoError(t, err)
}

// TestCreateDatabaseKeepsExistingDatabase checks that the cleanup of a test whose database already exists neither drops
// nor alters the existing database, which on a live server is not the test's.
func TestCreateDatabaseKeepsExistingDatabase(t *testing.T) {
	t.Parallel()
	forEachCluster(t, func(t *testing.T, cluster *cluster) {
		name := newDatabaseName()
		statement := "CREATE DATABASE " + name + " TEMPLATE template0 IS_TEMPLATE = true"
		require.NoError(t, cluster.createDatabase(t, name, statement))

		// The cleanups of the inner test have run once t.Run returns.
		t.Run("name in use", func(t *testing.T) {
			var failure *pgconn.PgError
			require.ErrorAs(t, cluster.createDatabase(t, name, statement), &failure)
			require.Equal(t, "42P04", failure.Code, "duplicate_database")
		})

		var template bool
		require.NoError(t, cluster.maintenance.QueryRow(t.Context(), "SELECT datistemplate FROM pg_catalog.pg_database WHERE datname = $1", name).Scan(&template))
		require.True(t, template)
	})
}
