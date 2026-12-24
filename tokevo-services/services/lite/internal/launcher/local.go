package launcher

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Local mode: `tokevo-lite local` runs Tokevo Lite on one machine without
// Docker, from a release bundle, with the PostgreSQL that ships in it.
//
//	<bundle>/app/        the services, migrations, apps and docs (TOKEVO_LITE_BIN_DIR)
//	<bundle>/postgres/   PostgreSQL (bin, lib, share)
//	<home>/data/         the launcher's data directory (secrets, media, capture)
//	<home>/pg/data/      the database cluster
//	<home>/settings.env  the operator's settings (settings.go)
//	<home>/local.env     the database role passwords (0600)
//	<home>/lite.lock     held while running; its content is the launcher's pid
//	<home>/children.pid  the programs it started; removed by a clean stop
//
// Every listener, the web app and the console included, binds loopback
// unless TOKEVO_LITE_LISTEN_HOST says otherwise.

const (
	// LocalDBPort is the bundled PostgreSQL's default port.
	LocalDBPort = 18432
	// DemoPort is the bundled synthetic upstream's loopback port.
	DemoPort = 18876

	localDBName   = "tokevo"
	localAuthRole = "lite_auth"
	localCoreRole = "lite_core"

	localBillingRole = "lite_billing"
)

// Local is a running local install: its lock, database and demo upstream.
type Local struct {
	Home, Bundle string
	dbPort       int
	passwords    map[string]string
	account      *pgAccount
	logger       *log.Logger
	out          io.Writer
	lock         *os.File
	postgres     *exec.Cmd
	pgDone       chan error
	demo         *exec.Cmd
	noOrphans    bool // children.pid lists only this launcher's own programs
}

// OpenLocal prepares home and takes its lock.
func OpenLocal(home string, logger *log.Logger, out io.Writer) (*Local, error) {
	if home == "" {
		return nil, errors.New("local needs --home DIR, where the database and generated secrets are kept")
	}
	home, err := filepath.Abs(home)
	if err != nil {
		return nil, err
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return nil, err
	}
	l := &Local{Home: home, Bundle: filepath.Dir(filepath.Dir(exe)), logger: logger, out: out, dbPort: LocalDBPort}
	if _, err := os.Stat(l.pgBin("postgres")); err != nil {
		return nil, fmt.Errorf("no bundled PostgreSQL at %s: `local` runs from a release bundle: %w", l.pgBin(""), err)
	}
	if err := os.MkdirAll(home, 0o700); err != nil {
		return nil, err
	}
	// Before the lock: `tokevo up` takes a settings file newer than the lock
	// as changed since the start.
	if err := l.loadSettings(); err != nil {
		return nil, err
	}
	if raw := strings.TrimSpace(os.Getenv("TOKEVO_LITE_DB_PORT")); raw != "" {
		if l.dbPort, err = port(raw); err != nil {
			return nil, fmt.Errorf("TOKEVO_LITE_DB_PORT: %w", err)
		}
	}
	if l.account, err = postgresAccount(); err != nil {
		return nil, err
	}
	for _, dir := range []string{filepath.Join(home, "data"), filepath.Join(home, "pg")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
	}
	if err := l.takeLock(); err != nil {
		return nil, err
	}
	if err := l.account.own(home, filepath.Join(home, "pg")); err != nil {
		l.unlock()
		return nil, err
	}
	if err := l.loadPasswords(); err != nil {
		l.unlock()
		return nil, err
	}
	return l, nil
}

func (l *Local) pgBin(name string) string { return filepath.Join(l.Bundle, "postgres", "bin", name) }
func (l *Local) pgData() string           { return filepath.Join(l.Home, "pg", "data") }

func (l *Local) takeLock() error {
	path := filepath.Join(l.Home, "lite.lock")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600) //nolint:gosec // G304: inside the operator's --home
	if err != nil {
		return err
	}
	if err := tryLock(f); err != nil {
		_ = f.Close()
		return fmt.Errorf("Tokevo Lite is already running from %s", l.Home) //nolint:staticcheck // ST1005: a product name
	}
	if err := f.Truncate(0); err == nil {
		_, err = f.WriteAt([]byte(strconv.Itoa(os.Getpid())+"\n"), 0)
		if err != nil {
			_ = f.Close()
			return err
		}
	}
	l.lock = f
	return nil
}

func (l *Local) unlock() {
	if l.lock != nil {
		_ = l.lock.Close()
		l.lock = nil
	}
}

// loadPasswords reads the role passwords, generating them on first use.
// They are hexadecimal, so they need no quoting in SQL.
func (l *Local) loadPasswords() error {
	path := filepath.Join(l.Home, "local.env")
	l.passwords = map[string]string{}
	raw, err := os.ReadFile(path) //nolint:gosec // G304: inside the operator's --home
	if err == nil {
		for _, line := range strings.Split(string(raw), "\n") {
			if k, v, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
				l.passwords[k] = v
			}
		}
		for _, role := range []string{localAuthRole, localCoreRole} {
			if b, err := hex.DecodeString(l.passwords[role]); err != nil || len(b) < 16 {
				return fmt.Errorf("%s has no usable password for %s; restore the file that belongs to this database", path, role)
			}
		}
		return nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if _, err := os.Stat(l.pgData()); err == nil {
		return fmt.Errorf("%s is missing but the database in %s exists; restore the file", path, l.pgData())
	}
	var text strings.Builder
	for _, role := range []string{localAuthRole, localCoreRole} {
		if l.passwords[role], err = newPassword(); err != nil {
			return err
		}
		text.WriteString(role + "=" + l.passwords[role] + "\n")
	}
	return replaceFile(path, text.String())
}

func newPassword() (string, error) {
	b := make([]byte, 24)
	_, err := rand.Read(b)
	return hex.EncodeToString(b), err
}

func replaceFile(path, text string) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(text), 0o600); err != nil { //nolint:gosec // G703: inside the operator's --home
		return err
	}
	return os.Rename(tmp, path)
}

// provisionBilling gives the stopped cluster billing's role and schema. The
// password is recorded last: while it is missing, the next start does it again.
func (l *Local) provisionBilling(ctx context.Context) error {
	password, err := newPassword()
	if err != nil {
		return err
	}
	if err := l.single(ctx, l.pgData(), localDBName, billingSQL(password)); err != nil {
		return err
	}
	if err := l.writeHBA(l.pgData(), localAuthRole, localCoreRole, localBillingRole); err != nil {
		return err
	}
	path := filepath.Join(l.Home, "local.env")
	raw, err := os.ReadFile(path) //nolint:gosec // G304: inside the operator's --home
	if err != nil {
		return err
	}
	if err := replaceFile(path, strings.TrimRight(string(raw), "\n")+"\n"+localBillingRole+"="+password+"\n"); err != nil {
		return err
	}
	l.passwords[localBillingRole] = password
	return nil
}

// billingSQL is infra/docker/lite-db-billing.sh for the bundled database.
func billingSQL(password string) string {
	return strings.Join([]string{
		"DO $$ BEGIN IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = '" + localBillingRole + "') THEN CREATE ROLE " + localBillingRole + "; END IF; END $$",
		"ALTER ROLE " + localBillingRole + " LOGIN PASSWORD '" + password + "' NOSUPERUSER NOCREATEROLE NOCREATEDB NOREPLICATION NOBYPASSRLS",
		"GRANT CONNECT, TEMPORARY, CREATE ON DATABASE " + localDBName + " TO " + localBillingRole,
		"CREATE SCHEMA IF NOT EXISTS " + billingSchema + " AUTHORIZATION " + localBillingRole,
		"REVOKE ALL ON SCHEMA " + billingSchema + " FROM PUBLIC",
	}, ";\n\n") + ";\n\n"
}

// StartDatabase creates the cluster on first use and starts PostgreSQL.
func (l *Local) StartDatabase(ctx context.Context) error {
	if _, err := os.Stat(l.pgData()); errors.Is(err, os.ErrNotExist) {
		if err := l.createCluster(ctx); err != nil {
			return fmt.Errorf("create the database: %w", err)
		}
	}
	// A launcher that was killed leaves its PostgreSQL behind. pg_ctl
	// checks the pid file against the live process before it signals.
	if _, err := os.Stat(filepath.Join(l.pgData(), "postmaster.pid")); err == nil {
		_ = l.pg(ctx, "", "pg_ctl", "stop", "-D", l.pgData(), "-m", "fast", "-w", "-t", "20")
	}
	if billing, err := billingEnabled(os.Getenv); err != nil {
		return err
	} else if billing && l.passwords[localBillingRole] == "" {
		if err := l.provisionBilling(ctx); err != nil {
			return fmt.Errorf("prepare the database for billing: %w", err)
		}
	}
	if err := portFree(l.dbPort); err != nil {
		return fmt.Errorf("PostgreSQL: %w (TOKEVO_LITE_DB_PORT chooses another port)", err)
	}
	cmd := exec.Command(l.pgBin("postgres"), "-D", l.pgData(), //nolint:gosec,noctx // G204: the bundled server; its lifetime is Stop's
		"-c", "listen_addresses=127.0.0.1", "-c", "port="+strconv.Itoa(l.dbPort),
		"-c", "unix_socket_directories=", "-c", "log_min_messages=warning")
	l.account.apply(cmd)
	cmd.Env = l.pgEnv()
	cmd.Stdout, cmd.Stderr = l.out, l.out
	if err := cmd.Start(); err != nil {
		return err
	}
	l.postgres, l.pgDone = cmd, make(chan error, 1)
	// Closed after the one report, so every later receive returns at once.
	go func() {
		l.pgDone <- errOrExited(cmd.Wait())
		close(l.pgDone)
	}()
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(l.dbPort))
	deadline := time.Now().Add(60 * time.Second)
	for {
		select {
		case err := <-l.pgDone:
			return fmt.Errorf("PostgreSQL stopped while starting (see the log): %w", err)
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(20 * time.Millisecond):
		}
		if conn, err := net.DialTimeout("tcp", addr, time.Second); err == nil { //nolint:noctx // a loopback probe
			_ = conn.Close()
			return nil
		}
		if time.Now().After(deadline) {
			return errors.New("PostgreSQL did not start listening within 60s")
		}
	}
}

// errOrExited names a clean exit too: a program that should keep running and
// stops with status 0 has still failed.
func errOrExited(err error) error {
	if err == nil {
		return errors.New("exit status 0")
	}
	return err
}

// Exited reports PostgreSQL stopping on its own.
func (l *Local) Exited() <-chan error { return l.pgDone }

// createCluster builds the cluster beside its final place and renames it
// there last, so an interrupted first start leaves nothing half-made.
//
// Roles, grants and schemas are those of infra/docker/lite-db-init.sh; a
// test keeps the two in step. They run in PostgreSQL's single-user mode, so
// the bundle needs no client and the superuser never gets a password: only
// the service roles can connect at all (pg_hba.conf).
func (l *Local) createCluster(ctx context.Context) error {
	tmp := filepath.Join(l.Home, "pg", "data.new")
	if err := os.RemoveAll(tmp); err != nil {
		return err
	}
	if err := l.pg(ctx, "", "initdb", "-D", tmp, "-U", "postgres", "--encoding=UTF8",
		"--locale=C", "--locale-provider=builtin", "--builtin-locale=C.UTF-8",
		"--auth=reject"); err != nil {
		return err
	}
	return l.provision(ctx, tmp)
}

func (l *Local) provision(ctx context.Context, dir string) error {
	if err := l.writeHBA(dir, localAuthRole, localCoreRole); err != nil {
		return err
	}
	for _, step := range []struct{ db, sql string }{
		{"postgres", clusterSQL(l.passwords[localAuthRole], l.passwords[localCoreRole])},
		{localDBName, databaseSQL},
	} {
		if err := l.single(ctx, dir, step.db, step.sql); err != nil {
			return err
		}
	}
	return os.Rename(dir, l.pgData())
}

// single runs sql as the superuser in single-user mode, on a stopped cluster.
func (l *Local) single(ctx context.Context, dir, db, sql string) error {
	// -j ends a statement at a semicolon and an empty line, not at a newline.
	return l.pg(ctx, sql, "postgres", "--single", "-j", "-D", dir, "-c", "exit_on_error=true", db)
}

// writeHBA lets only the named service roles in, only over loopback. The file
// is truncated in place, so it keeps the account PostgreSQL runs as for owner.
func (l *Local) writeHBA(dir string, roles ...string) error {
	hba := "# Written by tokevo-lite local: only the service roles, only over loopback.\n"
	for _, role := range roles {
		hba += "host " + localDBName + " " + role + " 127.0.0.1/32 scram-sha-256\n"
	}
	return os.WriteFile(filepath.Join(dir, "pg_hba.conf"), []byte(hba), 0o600)
}

func clusterSQL(authPassword, corePassword string) string {
	return strings.Join([]string{
		"CREATE ROLE " + localAuthRole + " LOGIN PASSWORD '" + authPassword + "' NOSUPERUSER NOCREATEROLE NOCREATEDB NOREPLICATION NOBYPASSRLS",
		"CREATE ROLE " + localCoreRole + " LOGIN PASSWORD '" + corePassword + "' NOSUPERUSER NOCREATEROLE NOCREATEDB NOREPLICATION NOBYPASSRLS",
		"CREATE DATABASE " + localDBName,
		"REVOKE ALL ON DATABASE " + localDBName + " FROM PUBLIC",
		"GRANT CONNECT, TEMPORARY ON DATABASE " + localDBName + " TO " + localAuthRole + ", " + localCoreRole,
		"GRANT CREATE ON DATABASE " + localDBName + " TO " + localAuthRole + ", " + localCoreRole,
		"REVOKE CONNECT ON DATABASE postgres FROM PUBLIC",
		"GRANT SET ON PARAMETER tokevo.usage_maintenance, tokevo.usage_rollup_write TO " + localCoreRole,
	}, ";\n\n") + ";\n\n"
}

var databaseSQL = strings.Join([]string{
	"CREATE SCHEMA " + authSchema + " AUTHORIZATION " + localAuthRole,
	"CREATE SCHEMA " + coreSchema + " AUTHORIZATION " + localCoreRole,
	"REVOKE ALL ON SCHEMA " + authSchema + ", " + coreSchema + " FROM PUBLIC",
	"REVOKE CREATE ON SCHEMA public FROM PUBLIC",
}, ";\n\n") + ";\n\n"

func (l *Local) pgEnv() []string {
	env := []string{"LC_ALL=C", "TZ=UTC"}
	for _, k := range []string{"PATH", "TMPDIR"} {
		if v := os.Getenv(k); v != "" {
			env = append(env, k+"="+v)
		}
	}
	return env
}

// pg runs one bundled PostgreSQL program to completion.
func (l *Local) pg(ctx context.Context, stdin, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, l.pgBin(name), args...) //nolint:gosec // G204: the bundled PostgreSQL programs
	l.account.apply(cmd)
	cmd.Env = l.pgEnv()
	cmd.Dir = filepath.Join(l.Home, "pg")
	cmd.Stdin = strings.NewReader(stdin)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s: %w: %s", name, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// StartDemo runs the synthetic upstream the demo provider points at.
func (l *Local) StartDemo() {
	path := filepath.Join(l.Bundle, "app", "usagestub")
	if _, err := os.Stat(path); err != nil {
		return
	}
	cmd := exec.Command(path, "-addr", net.JoinHostPort("127.0.0.1", strconv.Itoa(DemoPort))) //nolint:gosec,noctx // G204: a bundled binary
	cmd.Env = []string{"PATH=" + os.Getenv("PATH")}
	cmd.Stdout, cmd.Stderr = l.out, l.out
	if err := cmd.Start(); err != nil {
		l.logger.Printf("the demo upstream did not start: %v", err)
		return
	}
	l.demo = cmd
	l.Started(path, cmd.Process.Pid)
	go func() { _ = cmd.Wait() }()
}

// Getenv is the launcher configuration for this install: the operator's
// environment over the local defaults, except the database, which is ours.
func (l *Local) Getenv(key string) string {
	switch key {
	case "TOKEVO_LITE_DATA_DIR":
		return filepath.Join(l.Home, "data")
	case "TOKEVO_LITE_BIN_DIR":
		return filepath.Join(l.Bundle, "app")
	case "TOKEVO_LITE_DB_HOST":
		return "127.0.0.1"
	case "TOKEVO_LITE_DB_PORT":
		return strconv.Itoa(l.dbPort)
	case "TOKEVO_LITE_DB_NAME":
		return localDBName
	case "TOKEVO_LITE_DB_SSLMODE":
		return "disable"
	case "TOKEVO_LITE_DB_AUTH_USER":
		return localAuthRole
	case "TOKEVO_LITE_DB_CORE_USER":
		return localCoreRole
	case "TOKEVO_LITE_DB_BILLING_USER":
		return localBillingRole
	case "TOKEVO_LITE_DB_BILLING_PASSWORD":
		return l.passwords[localBillingRole]
	case "TOKEVO_LITE_DB_AUTH_PASSWORD":
		return l.passwords[localAuthRole]
	case "TOKEVO_LITE_DB_CORE_PASSWORD":
		return l.passwords[localCoreRole]
	case "TOKEVO_LITE_DATABASE_URL", "TOKEVO_LITE_AUTH_DATABASE_URL", "TOKEVO_LITE_CORE_DATABASE_URL", "TOKEVO_LITE_BILLING_DATABASE_URL":
		return ""
	case "TOKEVO_LITE_LISTEN_HOST":
		if v := os.Getenv(key); v != "" {
			return v
		}
		return "127.0.0.1"
	}
	return os.Getenv(key)
}

// Stop ends the demo upstream and PostgreSQL (a fast shutdown: open
// transactions roll back, the cluster closes cleanly) and frees the lock.
func (l *Local) Stop() {
	if l.demo != nil {
		_ = l.demo.Process.Kill()
	}
	if l.postgres != nil {
		_ = l.postgres.Process.Signal(os.Interrupt)
		stopped := make(chan struct{})
		go func() {
			for range l.pgDone { // any exit is the stop we asked for
			}
			close(stopped)
		}()
		select {
		case <-stopped:
		case <-time.After(20 * time.Second):
			l.logger.Printf("PostgreSQL did not stop within 20s; killing it (it recovers on the next start)")
			_ = l.postgres.Process.Kill()
			<-stopped
		}
	}
	if l.noOrphans {
		_ = os.Remove(l.childrenPath())
	}
	l.unlock()
}

func (l *Local) childrenPath() string { return filepath.Join(l.Home, "children.pid") }

// Started records a program this launcher runs, one "pid path" line each, so
// the next start can stop it if this launcher is killed.
func (l *Local) Started(path string, pid int) {
	f, err := os.OpenFile(l.childrenPath(), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err == nil {
		_, err = fmt.Fprintf(f, "%d %s\n", pid, path)
		err = errors.Join(err, f.Close())
	}
	if err != nil {
		l.logger.Printf("could not record %s (pid %d): %v", path, pid, err)
	}
}

// orphanStop is how long an orphan may take to stop before it is killed.
var orphanStop = 20 * time.Second

// StopOrphans stops the programs a killed launcher left behind: they still
// hold their ports. A pid counts only while it runs the recorded program, so
// a reused pid is never signaled. The caller holds the lock, so no live
// launcher owns them. PostgreSQL is StartDatabase's.
func (l *Local) StopOrphans() error {
	raw, err := os.ReadFile(l.childrenPath())
	if errors.Is(err, os.ErrNotExist) {
		l.noOrphans = true
		return nil
	}
	if err != nil {
		return err
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	// Newest first, as Supervisor.Stop does.
	for i := len(lines) - 1; i >= 0; i-- {
		number, path, ok := strings.Cut(lines[i], " ")
		pid, err := strconv.Atoi(number)
		if !ok || err != nil || pid <= 1 || !runs(pid, path) {
			continue
		}
		l.logger.Printf("stopping %s (pid %d), left by a launcher that was killed", filepath.Base(path), pid)
		if err := stopProcess(pid, path); err != nil {
			return fmt.Errorf("stop %s (pid %d), left by a launcher that was killed: %w", path, pid, err)
		}
	}
	l.noOrphans = true
	return os.Remove(l.childrenPath())
}

func stopProcess(pid int, path string) error {
	p, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	for _, sig := range []os.Signal{syscall.SIGTERM, os.Kill} {
		if err := p.Signal(sig); err != nil && !errors.Is(err, os.ErrProcessDone) {
			return err
		}
		for deadline := time.Now().Add(orphanStop); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			if !runs(pid, path) {
				return nil
			}
		}
	}
	return errors.New("it does not stop")
}

// CheckPorts reports a port another program holds, before anything starts.
func CheckPorts(cfg Config) error {
	ports := []int{cfg.WebPort, cfg.AdminPort, GatewayPort, CorePort, AuthPort, GatewayMetricsPort, CoreMetricsPort, AuthMetricsPort}
	if cfg.Billing {
		ports = append(ports, BillingPort, BillingMetricsPort)
	}
	for _, p := range ports {
		if err := portFree(p); err != nil {
			hint := ""
			switch p {
			case cfg.WebPort:
				hint = " (TOKEVO_LITE_WEB_PORT chooses another port)"
			case cfg.AdminPort:
				hint = " (TOKEVO_LITE_ADMIN_PORT chooses another port)"
			}
			return fmt.Errorf("%w%s", err, hint)
		}
	}
	return nil
}

func portFree(p int) error {
	ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(p))) //nolint:noctx // a bind probe
	if err != nil {
		return fmt.Errorf("port %d is already in use by another program: %w", p, err)
	}
	return ln.Close()
}
