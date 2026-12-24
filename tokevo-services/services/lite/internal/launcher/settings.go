package launcher

import (
	_ "embed"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/mail"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// settingsTemplate lists the settings an install usually changes, all
// commented out. scripts/setup.sh appends the same file to Docker's .env.
//
//go:embed settings.env.example
var settingsTemplate []byte

var settingName = regexp.MustCompile(`^TOKEVO_[A-Z0-9_]+$`)

// loadSettings reads <home>/settings.env into this process's environment,
// creating the commented template on first use. A variable that is already
// set in the environment wins.
func (l *Local) loadSettings() error {
	path := filepath.Join(l.Home, "settings.env")
	raw, err := os.ReadFile(path) //nolint:gosec // G304: inside the operator's --home
	if errors.Is(err, fs.ErrNotExist) {
		return os.WriteFile(path, settingsTemplate, 0o600)
	}
	if err != nil {
		return err
	}
	settings, err := parseSettings(string(raw))
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	for _, s := range settings {
		if os.Getenv(s.name) != "" {
			l.logger.Printf("settings.env: %s is set in the environment, which wins", s.name)
			continue
		}
		if err := os.Setenv(s.name, s.value); err != nil {
			return err
		}
	}
	return nil
}

type setting struct{ name, value string }

// parseSettings reads NAME=value lines as Docker Compose reads .env: # begins
// a comment line, and a value may stand in one pair of quotes. Errors name the
// line and never its value, which may be a secret.
func parseSettings(text string) ([]setting, error) {
	var out []setting
	for i, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, value, ok := strings.Cut(line, "=")
		name, value = strings.TrimSpace(name), strings.TrimSpace(value)
		if !ok {
			return nil, fmt.Errorf("line %d is not NAME=value", i+1)
		}
		if !settingName.MatchString(name) {
			return nil, fmt.Errorf("line %d: %q is not a Tokevo setting (they begin with TOKEVO_)", i+1, name)
		}
		if n := len(value); n >= 2 && (value[0] == '"' || value[0] == '\'') && value[n-1] == value[0] {
			value = value[1 : n-1]
		}
		if value != "" {
			out = append(out, setting{name, value})
		}
	}
	return out, nil
}

// SMTP is the relay every service sends email through; nil sends none.
type SMTP struct {
	Host, Username, Password, From string
	Port                           int
}

// parseSMTP reads TOKEVO_LITE_SMTP_URL (smtp://user:password@host:587) and
// TOKEVO_LITE_SMTP_FROM.
func parseSMTP(raw, from string, publicURL string) (*SMTP, error) {
	if raw == "" {
		if from != "" {
			return nil, errors.New("TOKEVO_LITE_SMTP_FROM needs TOKEVO_LITE_SMTP_URL")
		}
		return nil, nil
	}
	bad := errors.New("TOKEVO_LITE_SMTP_URL must look like smtp://user:password@smtp.example.com:587, with special characters percent-encoded")
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || strings.Trim(u.Path, "/") != "" || u.RawQuery != "" || u.Fragment != "" {
		return nil, bad
	}
	s := &SMTP{Host: u.Hostname(), Port: 587, From: from}
	if p := u.Port(); p != "" {
		if s.Port, err = strconv.Atoi(p); err != nil || s.Port < 1 || s.Port > 65535 {
			return nil, bad
		}
	}
	if u.Scheme == "smtps" || s.Port == 465 {
		return nil, errors.New("TOKEVO_LITE_SMTP_URL: Tokevo uses STARTTLS, usually on port 587, and cannot use implicit TLS (smtps, port 465)")
	}
	if u.Scheme != "smtp" {
		return nil, bad
	}
	if u.User != nil {
		s.Username = u.User.Username()
		s.Password, _ = u.User.Password()
		if s.Username == "" || s.Password == "" {
			return nil, bad
		}
	}
	if _, err := mail.ParseAddress(from); err != nil {
		return nil, errors.New("TOKEVO_LITE_SMTP_FROM must be the sender's address, like Tokevo <tokevo@example.com>")
	}
	app, err := url.Parse(publicURL)
	if err != nil {
		return nil, err
	}
	if app.Scheme != "https" && app.Hostname() != "localhost" && !net.ParseIP(app.Hostname()).IsLoopback() {
		return nil, errors.New("TOKEVO_LITE_SMTP_URL needs an https TOKEVO_LITE_PUBLIC_URL: invitation emails link to it")
	}
	return s, nil
}

// smtpSettings are the relay's settings under one service's own names.
func (c Config) smtpSettings(prefix string) map[string]string {
	if c.SMTP == nil {
		return nil
	}
	return map[string]string{
		prefix + "HOST":     c.SMTP.Host,
		prefix + "PORT":     strconv.Itoa(c.SMTP.Port),
		prefix + "USERNAME": c.SMTP.Username,
		prefix + "PASSWORD": c.SMTP.Password,
		prefix + "FROM":     c.SMTP.From,
	}
}
