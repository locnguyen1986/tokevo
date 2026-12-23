//go:build unix

package launcher

import (
	"context"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func testLocal(t *testing.T) *Local {
	t.Helper()
	l := &Local{Home: t.TempDir(), Bundle: "/bundle", dbPort: LocalDBPort, logger: log.New(io.Discard, "", 0)}
	if err := l.loadPasswords(); err != nil {
		t.Fatal(err)
	}
	return l
}

// normalizeSQL reduces a script to its statements, comments and the psql
// variable syntax removed.
func normalizeSQL(sql string) []string {
	sql = regexp.MustCompile(`(?m)^\s*--.*$`).ReplaceAllString(sql, "")
	sql = regexp.MustCompile(`:["']([a-z_]+)["']`).ReplaceAllString(sql, "$1")
	var out []string
	for _, s := range strings.Split(sql, ";") {
		if s = strings.Join(strings.Fields(s), " "); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// The bundled database gets exactly the roles, grants and schemas Compose's
// does: a privilege added to one and not the other fails here.
func TestLocalDatabaseMatchesTheComposeProvisioning(t *testing.T) {
	raw, err := os.ReadFile("../../../../../infra/docker/lite-db-init.sh")
	if err != nil {
		t.Fatal(err)
	}
	blocks := regexp.MustCompile(`(?s)<<'SQL'\n(.*?)\nSQL\n`).FindAllStringSubmatch(string(raw), -1)
	if len(blocks) != 2 {
		t.Fatalf("lite-db-init.sh has %d SQL blocks, want 2", len(blocks))
	}
	names := strings.NewReplacer(localAuthRole, "auth_user", localCoreRole, "core_user", "'AP'", "auth_password", "'CP'", "core_password",
		"DATABASE "+localDBName, "DATABASE app_db")
	for i, ours := range []string{clusterSQL("AP", "CP"), databaseSQL} {
		want, got := normalizeSQL(blocks[i][1]), normalizeSQL(names.Replace(ours))
		if strings.Join(want, "\n") != strings.Join(got, "\n") {
			t.Errorf("block %d\ncompose:\n%s\nlocal:\n%s", i, strings.Join(want, "\n"), strings.Join(got, "\n"))
		}
	}
}

func TestLocalConfigBindsLoopbackAndUsesItsOwnDatabase(t *testing.T) {
	t.Setenv("TOKEVO_LITE_DATABASE_URL", "postgres://someone:else@db.example.com/prod")
	t.Setenv("TOKEVO_LITE_LISTEN_HOST", "")
	l := testLocal(t)
	cfg, err := LoadConfig(l.Getenv)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ListenHost != "127.0.0.1" || NewServer(cfg.ListenHost, 8080, nil).Addr != "127.0.0.1:8080" {
		t.Fatalf("listen host %q", cfg.ListenHost)
	}
	for _, dsn := range []string{cfg.AuthDatabaseURL, cfg.CoreDatabaseURL} {
		if !strings.Contains(dsn, "@127.0.0.1:18432/tokevo") {
			t.Fatalf("local mode must use its bundled database, got %s", describeDSN(dsn))
		}
	}
	t.Setenv("TOKEVO_LITE_LISTEN_HOST", "example.com")
	if _, err := LoadConfig(l.Getenv); err == nil {
		t.Fatal("a listen host must be an address")
	}
	for _, svc := range []Service{Gateway, Core, Auth} {
		if got := Defaults(svc, cfg, Secrets{})[svc.prefix()+"HTTP_HOST"]; got != "127.0.0.1" {
			t.Errorf("%s listens on %q", svc, got)
		}
	}
}

func TestLocalPasswordsPersistAndAreNeverReplacedForAnExistingDatabase(t *testing.T) {
	l := testLocal(t)
	first := l.passwords[localAuthRole]
	if first == l.passwords[localCoreRole] || len(first) != 48 {
		t.Fatal("each role needs its own generated password")
	}
	info, err := os.Stat(filepath.Join(l.Home, "local.env"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("local.env: %v %v", info, err)
	}
	if err := l.loadPasswords(); err != nil || l.passwords[localAuthRole] != first {
		t.Fatalf("passwords must be reused: %v", err)
	}
	if err := os.MkdirAll(l.pgData(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(l.Home, "local.env")); err != nil {
		t.Fatal(err)
	}
	if err := l.loadPasswords(); err == nil {
		t.Fatal("a lost local.env beside an existing database must be refused")
	}
}

func TestLocalLockIsExclusiveAndNamesTheProcess(t *testing.T) {
	a := testLocal(t)
	if err := a.takeLock(); err != nil {
		t.Fatal(err)
	}
	b := &Local{Home: a.Home}
	if err := b.takeLock(); err == nil {
		t.Fatal("a second launcher took the lock")
	}
	a.unlock()
	if err := b.takeLock(); err != nil {
		t.Fatalf("the lock was not released: %v", err)
	}
	b.unlock()
}

// TestHelperProcess is not a test: TestStopOrphans runs it as a service.
func TestHelperProcess(*testing.T) {
	if os.Getenv("TOKEVO_LITE_HELPER") == "1" {
		time.Sleep(time.Minute)
	}
}

func TestStopOrphansStopsOnlyWhatTheKilledLauncherStarted(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	start := func() (int, chan error) {
		cmd := exec.Command(exe, "-test.run=^TestHelperProcess$")
		cmd.Env = append(os.Environ(), "TOKEVO_LITE_HELPER=1")
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		t.Cleanup(func() { _ = cmd.Process.Kill() })
		return cmd.Process.Pid, done
	}
	orphan, orphanDone := start()
	other, otherDone := start()

	killed := testLocal(t)
	killed.Started(exe, orphan)
	// The pid now belongs to another program.
	killed.Started("/bundle/app/gateway", other)

	next := &Local{Home: killed.Home, logger: killed.logger}
	next.Stop()
	if _, err := os.Stat(next.childrenPath()); err != nil {
		t.Fatalf("a start that failed before stopping the orphans lost the record: %v", err)
	}
	if err := next.StopOrphans(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-orphanDone:
	case <-time.After(5 * time.Second):
		t.Fatal("the orphan still runs")
	}
	select {
	case <-otherDone:
		t.Fatal("a program the launcher did not start was stopped")
	case <-time.After(100 * time.Millisecond):
	}
	if err := next.StopOrphans(); err != nil {
		t.Fatalf("nothing left to stop: %v", err)
	}
	next.Started(exe, other)
	next.Stop()
	if _, err := os.Stat(next.childrenPath()); !os.IsNotExist(err) {
		t.Fatalf("a clean stop keeps the record: %v", err)
	}
}

// A service that stops with status 0 is a failure with a readable reason.
func TestSupervisorNamesACleanExit(t *testing.T) {
	c := &child{name: "auth", done: make(chan error, 1)}
	c.done <- nil
	s := &Supervisor{children: []*child{c}}
	for _, err := range []error{s.exited(), s.Wait(t.Context())} {
		if err == nil || !strings.HasSuffix(err.Error(), ": exit status 0") {
			t.Errorf("got %v", err)
		}
	}
}

func TestGatewaySkipsTheOperatorsProxies(t *testing.T) {
	for trusted, want := range map[string]string{
		"":                        "127.0.0.1/32",
		"10.1.2.3, 2001:db8::/32": "127.0.0.1/32,10.1.2.3/32,2001:db8::/32",
	} {
		t.Setenv("TOKEVO_LITE_TRUSTED_PROXIES", trusted)
		cfg, err := LoadConfig(testLocal(t).Getenv)
		if err != nil {
			t.Fatal(err)
		}
		if got := Defaults(Gateway, cfg, Secrets{})["TOKEVO_GATEWAY_TRUSTED_PROXIES"]; got != want {
			t.Errorf("trusted %q: gateway trusts %q, want %q", trusted, got, want)
		}
	}
}

// With a real PostgreSQL (TOKEVO_TEST_POSTGRES_BUNDLE is a directory holding
// postgres/bin), create the cluster, start it, stop it and start it again.
func TestLocalDatabaseLifecycle(t *testing.T) {
	bundle := os.Getenv("TOKEVO_TEST_POSTGRES_BUNDLE")
	if bundle == "" {
		t.Skip("TOKEVO_TEST_POSTGRES_BUNDLE is not set")
	}
	if os.Geteuid() == 0 {
		t.Skip("run as a normal user: the temporary directory is private")
	}
	l := testLocal(t)
	l.Bundle, l.out, l.dbPort = bundle, io.Discard, 28432
	if err := os.MkdirAll(filepath.Join(l.Home, "pg"), 0o700); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := l.StartDatabase(context.Background()); err != nil {
			t.Fatal(err)
		}
		l.Stop()
	}
}

// Billing's role and schema are the same in both databases too.
func TestLocalBillingMatchesTheComposeProvisioning(t *testing.T) {
	raw, err := os.ReadFile("../../../../../infra/docker/lite-db-billing.sh")
	if err != nil {
		t.Fatal(err)
	}
	block := regexp.MustCompile(`(?s)\\gexec\n(.*?)\nSQL\n`).FindStringSubmatch(string(raw))
	if block == nil {
		t.Fatal("lite-db-billing.sh has no SQL after \\gexec")
	}
	names := strings.NewReplacer(localBillingRole, "billing_user", "'BP'", "billing_password", "DATABASE "+localDBName, "DATABASE app_db")
	_, ours, _ := strings.Cut(billingSQL("BP"), "END $$;")
	want, got := normalizeSQL(block[1]), normalizeSQL(names.Replace(ours))
	if strings.Join(want, "\n") != strings.Join(got, "\n") {
		t.Errorf("compose:\n%s\nlocal:\n%s", strings.Join(want, "\n"), strings.Join(got, "\n"))
	}
}
