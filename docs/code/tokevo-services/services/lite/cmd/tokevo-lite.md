# tokevo-services/services/lite/cmd/tokevo-lite

## main.go

Command tokevo-lite runs Tokevo Lite: one container with the gateway, core and auth services, the customer app on TOKEVO_LITE_WEB_PORT and the platform console on TOKEVO_LITE_ADMIN_PORT, against one PostgreSQL.

```text
tokevo-lite                       run everything (the container default)
tokevo-lite local --home DIR      run everything without Docker, from a release bundle
tokevo-lite user set-password --email a@b.c [--name N] [--create] [--platform-owner]
tokevo-lite user reset-second-factor --email a@b.c
```

The user command sets a local password (read from stdin, or from TOKEVO_LOCAL_USER_PASSWORD) for an existing or new account. Run it inside the running container: docker compose -f compose.yml exec -T tokevo-lite tokevo-lite user ...

`user --home DIR` acts on an install that `tokevo up` runs, from the same bundle. It reads that install's own files, so it needs no environment.

### `local`

local runs everything on this machine from a release bundle, with the bundled PostgreSQL. `tokevo up` starts it.

### `shutdownBudget`

Shutdown budget. Everything fits in shutdownBudget, which is below the Compose stop_grace_period (60s): HTTP draining may use at most httpDrain, and the children get whatever remains (at least 15 seconds).

### `loadForUser`

loadForUser reads the configuration and the already-initialized secrets for the user command, which never generates secrets.

### `user`

user forwards to auth local-user with the auth database settings.

### `run`

run starts everything and blocks until a signal or a failure. database, when set, reports a database this process also owns stopping; started, when set, is told of each service process.

- `sec, err := launcher.LoadSecrets(cfg.SecretsPath(), getenv, func() error {`: Keys are generated only for a database that is confirmed new: a lost lite.env in front of an existing database must not get fresh keys. LoadSecrets asks under its lock, only when it would generate.
- `if err := launcher.CheckStaticRoots(cfg, os.Environ()); err != nil {`: Served directories must not expose the data directory.
- `api := launcher.NewGatewayProxy(fmt.Sprintf("http://127.0.0.1:%d", launcher.GatewayPort), cfg.TrustedProxies)`: The front doors start before the services so a probe gets a clear "starting" answer rather than a refused connection.
- `launcher.ShutdownServers(drain, servers)`: Both listeners drain together, and the children stop only after both are done (or the drain budget ran out).
