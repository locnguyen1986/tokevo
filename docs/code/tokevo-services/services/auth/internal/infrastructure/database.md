# tokevo-services/services/auth/internal/infrastructure/database

## backfill.go

### `prunedPermissionsSQLArray`

prunedPermissionsSQLArray lists the catalog entries that are not enforced and so are excluded from the catalog.

Core still seeds all ten, and this backfill copies core's catalog with ON CONFLICT (name) DO UPDATE — so running the tool would put every one of them back, along with their role grants. Excluding them here means the cutover tool and the schema agree on what the catalog is.

The grants copy is filtered by EXISTENCE in the target catalog rather than by name, so it stays correct automatically if this list ever changes.

## migrate.go

### `RunMigrations`

- `bound, berr := dbutil.WithSearchPath(cfg.DSN, schema)`: Bind the migration connection to the target schema via search_path so unqualified table refs inside migration SQL resolve correctly. A DSN that cannot carry the option is refused here rather than opened unbound: migrating into `public` because the schema silently did not stick is the failure this returns instead of.

### `migrationExecutor`

migrationExecutor is what the runner needs: a pool (\*sql.DB, the service boot path) or one pinned session (\*sql.Conn, RunMigrationsOn).

### `RunMigrationsOn`

RunMigrationsOn applies the auth migrations on one pinned session: every statement, transaction and check runs on conn, never on another connection. A caller that holds a session-level advisory lock on conn (auth local-user migrate-and-claim) therefore migrates only while it holds that lock: if the session is lost, the next statement fails and nothing further is applied (each migration commits atomically with its schema_migrations row, so a lost session never leaves one half-applied). conn's search_path is set to the schema, as RunMigrations binds its connections, and left set.
