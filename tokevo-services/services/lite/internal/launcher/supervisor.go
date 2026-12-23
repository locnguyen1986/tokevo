package launcher

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

type child struct {
	name string
	cmd  *exec.Cmd
	done chan error
}

type Supervisor struct {
	cfg    Config
	sec    Secrets
	logger *log.Logger
	out    io.Writer

	OnStart func(path string, pid int)

	mu       sync.Mutex
	children []*child
	outMu    sync.Mutex
}

func NewSupervisor(cfg Config, sec Secrets, logger *log.Logger, out io.Writer) *Supervisor {
	return &Supervisor{cfg: cfg, sec: sec, logger: logger, out: out}
}

func (s *Supervisor) Bootstrap(parent context.Context) error {
	for _, dir := range []string{"capture", "media", "usage-journal"} {
		if err := mkdirDurable(filepath.Join(s.cfg.DataDir, dir)); err != nil {
			return err
		}
	}
	s.logger.Printf("database %s", describeDSN(s.cfg.AuthDatabaseURL))
	ctx, cancel := context.WithTimeout(parent, s.cfg.StartTimeout)
	defer cancel()
	timedOut := func(step string, err error) error {
		if parent.Err() != nil {
			return parent.Err()
		}
		if ctx.Err() != nil {
			return fmt.Errorf("%s did not finish within TOKEVO_LITE_START_TIMEOUT (%s): %w", step, s.cfg.StartTimeout, err)
		}
		return nil
	}
	var status string
	for attempt := 1; ; attempt++ {
		out, err := s.localUserOutput(ctx, nil, "migrate-and-claim", "--fingerprint", s.sec.Fingerprint())
		if err == nil {
			status = strings.TrimSpace(out)
			break
		}
		if terr := timedOut("migrating and claiming the database", err); terr != nil {
			return terr
		}
		if attempt == 1 {
			s.logger.Printf("waiting for the database: %v", err)
		}
		select {
		case <-ctx.Done():
			return timedOut("migrating and claiming the database", err)
		case <-time.After(dbRetryInterval):
		}
	}
	switch status {
	case "claimed":
	case "mismatch":
		return fmt.Errorf("the database belongs to a different set of secrets than %s (and any TOKEVO_LITE_* secrets) provide: another Tokevo Lite install uses this database, or its secrets were lost or changed. Nothing was migrated. Restore the lite.env (and external secrets) that belong to this database, or point this install at its own database", s.cfg.SecretsPath())
	default:
		return fmt.Errorf("migrate and claim the database: unexpected answer %q from auth local-user migrate-and-claim", status)
	}
	if err := s.localUser(ctx, map[string]string{"TOKEVO_LOCAL_SERVICE_TOKEN": s.sec.ServiceToken}, nil,
		"seed-service-token", "--name", "tokevo-core", "--audience", "tokevo-auth",
		"--scopes", "provider:read,provider:write,api_keys:system:issue", "--ttl", "87600h"); err != nil {
		if terr := timedOut("registering core's service token", err); terr != nil {
			return terr
		}
		return fmt.Errorf("register core's service token: %w", err)
	}
	if s.cfg.AdminEmail == "" && s.cfg.AdminPassword != "" {
		out, err := s.localUserOutput(ctx, nil, "bootstrap-status")
		if err != nil {
			if terr := timedOut("checking the administrator bootstrap", err); terr != nil {
				return terr
			}
			return fmt.Errorf("check the administrator bootstrap: %w", err)
		}
		status := strings.TrimSpace(out)
		switch {
		case status == "complete":
			s.logger.Printf("ignoring TOKEVO_LITE_ADMIN_PASSWORD without TOKEVO_LITE_ADMIN_EMAIL: the first administrator already exists")
		case status == "none" || strings.HasPrefix(status, "pending "):
			return fmt.Errorf("TOKEVO_LITE_ADMIN_PASSWORD is set without TOKEVO_LITE_ADMIN_EMAIL and the first administrator has not been created (bootstrap %s): set both", status)
		default:
			return fmt.Errorf("check the administrator bootstrap: unexpected answer %q", status)
		}
	}
	if s.cfg.AdminEmail != "" {
		extra := map[string]string{}
		if s.cfg.AdminPassword != "" {
			extra["TOKEVO_LOCAL_USER_PASSWORD"] = s.cfg.AdminPassword
		}
		if err := s.localUser(ctx, extra, nil,
			"bootstrap-admin", "--email", s.cfg.AdminEmail, "--name", s.cfg.AdminName); err != nil {
			if terr := timedOut("creating the administrator", err); terr != nil {
				return terr
			}
			if s.cfg.AdminPassword == "" {
				return fmt.Errorf("the first administrator has not been created and TOKEVO_LITE_ADMIN_PASSWORD is empty: set it for the first start (it can be removed afterwards): %w", err)
			}
			return fmt.Errorf("create the administrator: %w", err)
		}
	}
	return nil
}

type commandError struct {
	err            error
	stdout, stderr string
}

func (e *commandError) Error() string {
	return fmt.Sprintf("%v: %s", e.err, strings.TrimSpace(e.stdout+e.stderr))
}

func (e *commandError) Unwrap() error { return e.err }

func (s *Supervisor) localUser(ctx context.Context, extra map[string]string, stdin io.Reader, args ...string) error {
	_, err := s.runLocalUser(ctx, extra, stdin, true, args...)
	return err
}

func (s *Supervisor) localUserOutput(ctx context.Context, extra map[string]string, args ...string) (string, error) {
	return s.runLocalUser(ctx, extra, nil, false, args...)
}

func (s *Supervisor) runLocalUser(ctx context.Context, extra map[string]string, stdin io.Reader, logOutput bool, args ...string) (string, error) {
	var logger *log.Logger
	if logOutput {
		logger = s.logger
	}
	return runAuthLocalUser(ctx, s.cfg.BinDir, LocalUserEnviron(s.cfg, s.sec, os.Environ(), extra), stdin, logger, args...)
}

func runAuthLocalUser(ctx context.Context, binDir string, env []string, stdin io.Reader, logger *log.Logger, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, filepath.Join(binDir, string(Auth)), append([]string{"local-user"}, args...)...) //nolint:gosec // G204: the launcher's own bundled binary with launcher-built arguments
	cmd.Env = env
	cmd.Stdin = stdin
	cmd.WaitDelay = 5 * time.Second
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil {
		return "", &commandError{err: err, stdout: stdout.String(), stderr: stderr.String()}
	}
	if logger != nil {
		for _, b := range [][]byte{stdout.Bytes(), stderr.Bytes()} {
			for _, line := range bytes.Split(bytes.TrimSpace(b), []byte("\n")) {
				if len(line) > 0 {
					logger.Printf("auth local-user: %s", line)
				}
			}
		}
	}
	return stdout.String(), nil
}

func VerifyKeyring(ctx context.Context, cfg Config, sec Secrets) error {
	out, err := runAuthLocalUser(ctx, cfg.BinDir, LocalUserEnviron(cfg, sec, os.Environ(), nil), nil, nil,
		"check-keyring", "--fingerprint", sec.Fingerprint())
	if err != nil {
		return fmt.Errorf("check that the database belongs to this install: %w", err)
	}
	switch status := strings.TrimSpace(out); status {
	case "match":
		return nil
	case "mismatch":
		return fmt.Errorf("the database belongs to a different set of secrets than %s (and any TOKEVO_LITE_* secrets) provide; refusing to change accounts in it", cfg.SecretsPath())
	case "none", "absent":
		return errors.New("the database has not been claimed by a Tokevo Lite install yet; start Tokevo Lite once, then retry")
	default:
		return fmt.Errorf("check that the database belongs to this install: unexpected answer %q from auth local-user check-keyring", status)
	}
}

func RunUserCommand(ctx context.Context, cfg Config, sec Secrets, args []string, password string, stdin io.Reader, stdout, stderr io.Writer) error {
	if err := VerifyKeyring(ctx, cfg, sec); err != nil {
		return err
	}
	extra := map[string]string{}
	if password != "" {
		extra["TOKEVO_LOCAL_USER_PASSWORD"] = password
	}
	cmd := exec.CommandContext(ctx, filepath.Join(cfg.BinDir, string(Auth)), append([]string{"local-user"}, args...)...) //nolint:gosec // G204: the launcher's own bundled binary
	cmd.Env = LocalUserEnviron(cfg, sec, os.Environ(), extra)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, stdout, stderr
	return cmd.Run()
}

var dbRetryInterval = 2 * time.Second

func RequireFreshInstall(parent context.Context, cfg Config, logger *log.Logger) error {
	ctx, cancel := context.WithTimeout(parent, cfg.StartTimeout)
	defer cancel()
	var env []string
	for _, kv := range LocalUserEnviron(cfg, Secrets{}, os.Environ(), nil) {
		if !strings.HasPrefix(kv, "TOKEVO_AUTH_ENCRYPTION_SECRET=") {
			env = append(env, kv)
		}
	}
	for attempt := 1; ; attempt++ {
		out, err := runAuthLocalUser(ctx, cfg.BinDir, env, nil, nil, "install-status")
		if err == nil {
			switch status := strings.TrimSpace(out); status {
			case "fresh":
				return nil
			case "initialized":
				return fmt.Errorf("%s is missing, but the database already belongs to a Tokevo Lite install: refusing to generate new keys, which would make its stored credentials unreadable. Restore lite.env from your backup of the data volume, or supply every secret as its TOKEVO_LITE_* variable, then start again", cfg.SecretsPath())
			default:
				return fmt.Errorf("check whether the database is new: unexpected answer %q from auth local-user install-status", status)
			}
		}
		if parent.Err() != nil {
			return parent.Err()
		}
		if ctx.Err() != nil {
			return fmt.Errorf("could not check whether the database is new within TOKEVO_LITE_START_TIMEOUT (%s): %w", cfg.StartTimeout, err)
		}
		if attempt == 1 {
			logger.Printf("waiting for the database: %v", err)
		}
		select {
		case <-ctx.Done():
		case <-time.After(dbRetryInterval):
		}
	}
}

func (s *Supervisor) Start(ctx context.Context) error {
	if err := s.spawn(Auth); err != nil {
		return err
	}
	if s.cfg.Billing {
		if err := s.spawn(Billing); err != nil {
			return err
		}
		if err := s.waitHealthy(ctx, "billing", local(BillingPort)+"/healthz"); err != nil {
			return err
		}
	}
	if err := s.spawn(Core); err != nil {
		return err
	}
	if err := s.waitHealthy(ctx, "auth", local(AuthPort)+"/healthz"); err != nil {
		return err
	}
	if err := s.waitHealthy(ctx, "core", local(CorePort)+"/healthz"); err != nil {
		return err
	}
	if err := s.spawn(Gateway); err != nil {
		return err
	}
	return s.waitHealthy(ctx, "gateway", local(GatewayPort)+"/healthz")
}

func (s *Supervisor) spawn(svc Service) error {
	env, ignored := Environ(svc, s.cfg, s.sec, os.Environ())
	for _, k := range ignored {
		s.logger.Printf("%s: ignoring %s; Tokevo Lite sets it", svc, k)
	}
	cmd := exec.Command(filepath.Join(s.cfg.BinDir, string(svc))) //nolint:gosec,noctx // G204: one of the bundled service binaries; lifetime is managed by Stop
	cmd.Env = env
	cmd.Dir = s.cfg.BinDir
	w := s.lineWriter(svc)
	cmd.Stdout = w
	cmd.Stderr = w
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start %s: %w", svc, err)
	}
	c := &child{name: string(svc), cmd: cmd, done: make(chan error, 1)}
	go func() {
		err := cmd.Wait()
		w.Flush()
		c.done <- err
	}()
	s.mu.Lock()
	s.children = append(s.children, c)
	s.mu.Unlock()
	if s.OnStart != nil {
		s.OnStart(cmd.Path, cmd.Process.Pid)
	}
	s.logger.Printf("started %s (pid %d)", svc, cmd.Process.Pid)
	return nil
}

const maxLine = 1 << 20

type LineWriter struct {
	service string
	mu      sync.Mutex
	buf     []byte
	dropped int
	out     io.Writer
	outMu   *sync.Mutex
}

func NewLineWriter(service string, out io.Writer, outMu *sync.Mutex) *LineWriter {
	return &LineWriter{service: service, out: out, outMu: outMu}
}

func (s *Supervisor) lineWriter(svc Service) *LineWriter {
	return NewLineWriter(string(svc), s.out, &s.outMu)
}

func (w *LineWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	n := len(p)
	for len(p) > 0 {
		i := bytes.IndexByte(p, '\n')
		if w.dropped > 0 {
			if i < 0 {
				w.dropped += len(p)
				break
			}
			w.dropped += i
			w.notice()
			p = p[i+1:]
			continue
		}
		if i < 0 {
			if len(w.buf)+len(p) > maxLine {
				w.dropped = len(w.buf) + len(p)
				w.buf = w.buf[:0]
			} else {
				w.buf = append(w.buf, p...)
			}
			break
		}
		if len(w.buf)+i > maxLine {
			w.dropped = len(w.buf) + i
			w.buf = w.buf[:0]
			w.notice()
		} else {
			w.buf = append(w.buf, p[:i+1]...)
			w.emit(w.buf)
			w.buf = w.buf[:0]
		}
		p = p[i+1:]
	}
	if len(w.buf) == 0 && cap(w.buf) > 64*1024 {
		w.buf = nil
	}
	return n, nil
}

func (w *LineWriter) Flush() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.dropped > 0 {
		w.notice()
	}
	if len(w.buf) > 0 {
		w.emit(append(w.buf, '\n'))
		w.buf = w.buf[:0]
	}
}

func (w *LineWriter) notice() {
	line, _ := json.Marshal(struct {
		Level   string `json:"level"`
		Service string `json:"service"`
		Message string `json:"message"`
		Bytes   int    `json:"bytes"`
	}{"warn", w.service, "tokevo-lite: dropped oversized log line", w.dropped})
	w.emit(append(line, '\n'))
	w.dropped = 0
}

func (w *LineWriter) emit(b []byte) {
	w.outMu.Lock()
	_, _ = w.out.Write(b)
	w.outMu.Unlock()
}

const healthInterval = 25 * time.Millisecond

func (s *Supervisor) waitHealthy(ctx context.Context, name, url string) error {
	client := &http.Client{Timeout: 2 * time.Second}
	deadline := time.Now().Add(s.cfg.StartTimeout)
	for {
		if err := s.exited(); err != nil {
			return err
		}
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if resp, err := client.Do(req); err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				s.logger.Printf("%s is healthy", name)
				return nil
			}
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("%s did not become healthy within %s", name, s.cfg.StartTimeout)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(healthInterval):
		}
	}
}

func (s *Supervisor) exited() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.children {
		select {
		case err := <-c.done:
			c.done <- err
			return fmt.Errorf("%s exited during start-up: %w", c.name, errOrExited(err))
		default:
		}
	}
	return nil
}

func (s *Supervisor) Wait(ctx context.Context) error {
	s.mu.Lock()
	children := append([]*child(nil), s.children...)
	s.mu.Unlock()
	exited := make(chan error, len(children))
	for _, c := range children {
		go func(c *child) {
			err := <-c.done
			c.done <- err
			exited <- fmt.Errorf("%s exited: %w", c.name, errOrExited(err))
		}(c)
	}
	select {
	case <-ctx.Done():
		return nil
	case err := <-exited:
		return err
	}
}

func (s *Supervisor) Stop(deadline time.Time) {
	s.mu.Lock()
	children := append([]*child(nil), s.children...)
	s.mu.Unlock()
	for i := len(children) - 1; i >= 0; i-- {
		c := children[i]
		if c.cmd.Process != nil {
			_ = c.cmd.Process.Signal(syscall.SIGTERM)
		}
	}
	timer := time.NewTimer(time.Until(deadline))
	defer timer.Stop()
	for _, c := range children {
		select {
		case err := <-c.done:
			c.done <- err
		case <-timer.C:
			for _, k := range children {
				if k.cmd.Process != nil {
					_ = k.cmd.Process.Kill()
				}
			}
			return
		}
	}
}

var ErrStopped = errors.New("stopped")
