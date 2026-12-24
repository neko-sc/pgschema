# pgschema

Read a PostgreSQL database schema into a canonical, JSON-serializable model and emit the DDL to recreate it. Definitions use the server's own rendering, so inspecting an unchanged database always yields an equal model.

Requires **Go 1.27+** and **PostgreSQL 18/19**.

## Usage

```go
conn, err := pgx.Connect(ctx, dsn)
if err != nil {
	return err
}

model, err := pgschema.Inspect(ctx, conn) // also accepts *pgxpool.Pool or pgx.Tx
if unsupported, ok := errors.AsType[*pgschema.UnsupportedError](err); ok {
	return fmt.Errorf("unsupported schema objects: %v", unsupported.Objects)
}
if err != nil {
	return err
}

plan, err := model.Plan(pgschema.PlanOptions{DatabaseName: "restored"})
if err != nil {
	return err
}
```

Execute the plan in order:

1. `plan.CreateDatabase` — on another database in the cluster.
2. `plan.Session` — first on every connection to the new database.
3. `plan.PreData` — sequentially, then load data.
4. `plan.PostData` — in parallel, respecting `Step.DependsOn` and `Step.ConflictsWith`.
5. `plan.Privileges` — sequentially.
6. `plan.Refresh` — in parallel, like `plan.PostData`.
7. `plan.Final` — sequentially.

Or run `plan.SQL()` as a single serial script against the already-created database (omits `plan.CreateDatabase`).

- **`PlanOptions.NoOwners` / `NoPrivileges`:** Omit owners or privileges. Without owners, the executing role owns all objects and replaces the source owner in ACLs; `ALTER DEFAULT PRIVILEGES FOR ROLE` still targets source roles unless `NoPrivileges` is also set.
- **Versioning:** Models carry `FormatVersion`; `Plan` rejects any other version.

## Scope

**Supported:** Database properties, settings, comment, and ACL; schemas; extensions; enum, domain, and composite types; functions and procedures; sequences; tables, partitioned tables, and partitions; constraints; indexes; views and materialized views; triggers; RLS policies; extended statistics; comments, owners, ACLs, and default privileges. Invalid non-partitioned indexes are skipped like `pg_dump`; invalid partitioned indexes are kept.

**Unsupported (`*UnsupportedError`):** `Inspect` fails rather than returning a partial model when it encounters:

- **Objects:** non-`_RETURN` rules, event triggers, publications/subscriptions, FDWs/servers/user mappings/foreign tables, non-partition table inheritance, typed tables, unknown relation kinds, large objects, non-default tablespaces, security labels, and non-extension user-defined operators, operator classes/families, casts, conversions, aggregates, range/multirange/base types, collations, text search objects, transforms, access methods, or procedural languages.
- **Constraints & triggers:** internal triggers in a changed state, partition-attached `NOT VALID` not-null constraints with a different name from their parent, constraint triggers renamed to collide with another constraint on the table, and `REPLICA IDENTITY USING INDEX` whose index was dropped.
- **Privileges & comments:** non-owner grantors, changed privileges on row types or system/extension objects (`information_schema` ignored like `pg_dump`), cluster-wide `GRANT ... ON PARAMETER`, and comments on row/array types, inherited partition FKs/triggers, or internal triggers.
- **Dependencies:** explicit `ALTER ... DEPENDS ON EXTENSION`, dependency cycles, or pre-data objects depending on post-data objects (e.g., views using `GROUP BY` on a primary key while selecting other columns).

## Limitations

- **Roles & permissions:** Roles are never created and must exist beforehand; restoring a full plan typically requires superuser.
- **Data:** Sequence current values are not included.
- **Extension tables:** User-added indexes, triggers, and policies on extension-owned tables are neither inspected nor reported (PostgreSQL does not distinguish them from the extension's own, matching `pg_dump`).
- **Partition locality:** Whether a partition also defines an inherited *validated* `NOT NULL` constraint locally is not preserved (matching `pg_dump`).
- **Concurrency:** `Inspect` takes no schema-stabilizing locks (only `ACCESS SHARE` on catalogs and relations read while rendering views/SQL functions), so concurrent DDL can make it fail. Use `REPEATABLE READ` when passing a `pgx.Tx`.
- **Trusted input:** `Plan` embeds model definitions verbatim. only plan models from sources you trust to run SQL.

## Tests

Requires Go and Docker (`postgres:18` and `postgres:19` via testcontainers; `pg_dump` and `psql` run inside the containers):

```sh
go test ./...         # PostgreSQL 18 and 19
go test -short ./...  # PostgreSQL 19 only
```

`TestLiveDatabase` verifies invariants against an existing database (creating and dropping only random-named round-trip databases; requires `CREATEDB`). Set `PGSCHEMA_LIVE_CONTAINER` to also run `pg_dump` and `psql` checks inside its Docker container:

```sh
PGSCHEMA_LIVE_DSN='postgres://postgres:postgres@127.0.0.1:5432/mydb?sslmode=disable' \
PGSCHEMA_LIVE_CONTAINER=my-postgres \
go test -run TestLiveDatabase ./...
```

## License

Copyright 2026 Neko Works LLC. All rights reserved. See [LICENSE](LICENSE).
