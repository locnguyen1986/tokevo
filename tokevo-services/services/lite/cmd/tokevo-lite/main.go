// Command tokevo-lite runs Tokevo Lite: one container with the gateway,
// core and auth services, the customer app on TOKEVO_LITE_WEB_PORT and the
// platform console on TOKEVO_LITE_ADMIN_PORT, against one PostgreSQL.
//
//	tokevo-lite                       run everything (the container default)
//	tokevo-lite local --home DIR      run everything without Docker, from a release bundle
//	tokevo-lite user set-password --email a@b.c [--name N] [--create] [--platform-owner]
//
// The user command sets a local password (read from stdin, or from
// TOKEVO_LOCAL_USER_PASSWORD) for an existing or new account. Run it inside
// the running container: docker compose -f compose.yml exec -T tokevo-lite tokevo-lite user ...
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"tokevo/lite/internal/launcher"
)

func main() {
	logger := log.New(os.Stderr, "tokevo-lite: ", log.LstdFlags|log.LUTC)
	if len(os.Args) > 1 && os.Args[1] == "user" {
		if err := user(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "tokevo-lite user:", err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "local" {
		if err := local(logger, os.Args[2:]); err != nil {
			logger.Printf("fatal: %v", err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] != "run" {
		fmt.Fprintln(os.Stderr, "usage: tokevo-lite [run] | tokevo-lite local --home DIR | tokevo-lite user set-password --email EMAIL [--name NAME] [--create] [--platform-owner]")
		os.Exit(2)
	}
	if err := run(logger, launcher.Getenv, nil, nil); err != nil {
		logger.Printf("fatal: %v", err)
		os.Exit(1)
	}
}

// local runs everything on this machine from a release bundle, with the
// bundled PostgreSQL. `tokevo up` starts it.
func local(logger *log.Logger, args []string) error {
	fs := flag.NewFlagSet("local", flag.ContinueOnError)
	home := fs.String("home", "", "directory for the database and generated secrets")
	if err := fs.Parse(args); err != nil {
		return err
	}
	l, err := launcher.OpenLocal(*home, logger, os.Stdout)
	if err != nil {
		return err
	}
	defer l.Stop()
	cfg, err := launcher.LoadConfig(l.Getenv)
	if err != nil {
		return err
	}
	if err := l.StopOrphans(); err != nil {
		return err
	}
	if err := launcher.CheckPorts(cfg); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := l.StartDatabase(ctx); err != nil {
		return err
	}
	l.StartDemo()
	return run(logger, l.Getenv, l.Exited(), l.Started)
}

// Shutdown budget. Everything fits in shutdownBudget, which is below the
// Compose stop_grace_period (60s): HTTP draining may use at most httpDrain,
// and the children get whatever remains (at least 15 seconds).
const (
	shutdownBudget = 40 * time.Second
	httpDrain      = 25 * time.Second
)

// loadForUser reads the configuration and the already-initialized secrets
// for the user command, which never generates secrets.
func loadForUser() (launcher.Config, launcher.Secrets, error) {
	cfg, err := launcher.LoadConfig(launcher.Getenv)
	if err != nil {
		return launcher.Config{}, launcher.Secrets{}, err
	}
	sec, err := launcher.ReadSecrets(cfg.SecretsPath(), launcher.Getenv)
	return cfg, sec, err
}

// user forwards to auth local-user with the auth database settings.
func user(args []string) error {
	if len(args) == 0 || args[0] != "set-password" {
		return errors.New("usage: tokevo-lite user set-password --email EMAIL [--name NAME] [--create] [--platform-owner]")
	}
	cfg, sec, err := loadForUser()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	return launcher.RunUserCommand(ctx, cfg, sec, args, os.Getenv("TOKEVO_LOCAL_USER_PASSWORD"), os.Stdin, os.Stdout, os.Stderr)
}

// run starts everything and blocks until a signal or a failure. database, when
// set, reports a database this process also owns stopping; started, when set, is
// told of each service process.
func run(logger *log.Logger, getenv func(string) string, database <-chan error, started func(path string, pid int)) error {
	cfg, err := launcher.LoadConfig(getenv)
	if err != nil {
		return err
	}
	logger.Printf("customer app %s (port %d), console %s (port %d), environment %s",
		cfg.PublicURL, cfg.WebPort, cfg.AdminPublicURL, cfg.AdminPort, cfg.Environment)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// Keys are generated only for a database that is confirmed new: a lost
	// lite.env in front of an existing database must not get fresh keys.
	// LoadSecrets asks under its lock, only when it would generate.
	sec, err := launcher.LoadSecrets(cfg.SecretsPath(), getenv, func() error {
		return launcher.RequireFreshInstall(ctx, cfg, logger)
	})
	if err != nil {
		return err
	}

	// Served directories must not expose the data directory.
	if err := launcher.CheckStaticRoots(cfg, os.Environ()); err != nil {
		return err
	}
	sup := launcher.NewSupervisor(cfg, sec, logger, os.Stdout)
	sup.OnStart = started
	if err := sup.Bootstrap(ctx); err != nil {
		return err
	}

	// The front doors start before the services so a probe gets a clear
	// "starting" answer rather than a refused connection.
	api := launcher.NewGatewayProxy(fmt.Sprintf("http://127.0.0.1:%d", launcher.GatewayPort), cfg.TrustedProxies)
	web, err := launcher.WebSite(cfg.WebRoot, cfg.DocsRoot).Handler(api)
	if err != nil {
		return err
	}
	admin, err := launcher.AdminSite(cfg.AdminRoot).Handler(api)
	if err != nil {
		return err
	}
	servers := []*http.Server{
		launcher.NewServer(cfg.ListenHost, cfg.WebPort, web),
		launcher.NewServer(cfg.ListenHost, cfg.AdminPort, admin),
	}
	serveErr := make(chan error, len(servers))
	for _, srv := range servers {
		go func(srv *http.Server) {
			if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				serveErr <- fmt.Errorf("listen %s: %w", srv.Addr, err)
			}
		}(srv)
	}

	defer func() {
		deadline := time.Now().Add(shutdownBudget)
		drain, cancel := context.WithDeadline(context.Background(), time.Now().Add(httpDrain))
		defer cancel()
		// Both listeners drain together, and the children stop only after
		// both are done (or the drain budget ran out).
		launcher.ShutdownServers(drain, servers)
		sup.Stop(deadline)
		logger.Printf("stopped")
	}()

	if err := sup.Start(ctx); err != nil {
		return err
	}
	logger.Printf("ready: open %s", cfg.PublicURL)

	waitErr := make(chan error, 1)
	go func() { waitErr <- sup.Wait(ctx) }()
	select {
	case <-ctx.Done():
		logger.Printf("shutting down")
		return nil
	case err := <-serveErr:
		return err
	case err := <-database:
		return fmt.Errorf("the database stopped: %w", err)
	case err := <-waitErr:
		if err == nil {
			return nil
		}
		return err
	}
}
