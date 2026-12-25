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
		if err := user(logger, os.Args[2:]); err != nil {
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
		fmt.Fprintln(os.Stderr, "usage: tokevo-lite [run] | tokevo-lite local --home DIR | "+userUsage)
		os.Exit(2)
	}
	if err := run(logger, launcher.Getenv, nil, nil); err != nil {
		logger.Printf("fatal: %v", err)
		os.Exit(1)
	}
}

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

const (
	shutdownBudget = 40 * time.Second
	httpDrain      = 25 * time.Second
)

const userUsage = "tokevo-lite user [--home DIR] set-password --email EMAIL [--name NAME] [--create] [--platform-owner] | tokevo-lite user [--home DIR] reset-second-factor --email EMAIL"

func loadForUser(getenv func(string) string) (launcher.Config, launcher.Secrets, error) {
	cfg, err := launcher.LoadConfig(getenv)
	if err != nil {
		return launcher.Config{}, launcher.Secrets{}, err
	}
	sec, err := launcher.ReadSecrets(cfg.SecretsPath(), getenv)
	return cfg, sec, err
}

func user(logger *log.Logger, args []string) error {
	getenv := launcher.Getenv
	if len(args) > 1 && args[0] == "--home" {
		l, err := launcher.AttachLocal(args[1], logger)
		if err != nil {
			return err
		}
		getenv, args = l.Getenv, args[2:]
	}
	if len(args) == 0 || (args[0] != "set-password" && args[0] != "reset-second-factor") {
		return errors.New("usage: " + userUsage)
	}
	cfg, sec, err := loadForUser(getenv)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	return launcher.RunUserCommand(ctx, cfg, sec, args, os.Getenv("TOKEVO_LOCAL_USER_PASSWORD"), os.Stdin, os.Stdout, os.Stderr)
}

func run(logger *log.Logger, getenv func(string) string, database <-chan error, started func(path string, pid int)) error {
	cfg, err := launcher.LoadConfig(getenv)
	if err != nil {
		return err
	}
	logger.Printf("customer app %s (port %d), console %s (port %d), environment %s",
		cfg.PublicURL, cfg.WebPort, cfg.AdminPublicURL, cfg.AdminPort, cfg.Environment)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	sec, err := launcher.LoadSecrets(cfg.SecretsPath(), getenv, func() error {
		return launcher.RequireFreshInstall(ctx, cfg, logger)
	})
	if err != nil {
		return err
	}

	if err := launcher.CheckStaticRoots(cfg, os.Environ()); err != nil {
		return err
	}
	sup := launcher.NewSupervisor(cfg, sec, logger, os.Stdout)
	sup.OnStart = started
	if err := sup.Bootstrap(ctx); err != nil {
		return err
	}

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
