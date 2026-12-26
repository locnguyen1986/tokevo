package launcher

import (
	"io"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestEverySettingInTheTemplateIsReadAndPassedByCompose(t *testing.T) {
	compose, err := os.ReadFile("../../../../../compose.yml")
	if err != nil {
		t.Fatal(err)
	}
	config, err := os.ReadFile("config.go")
	if err != nil {
		t.Fatal(err)
	}
	known, _ := catalog(t)
	names := regexp.MustCompile(`(?m)^#(TOKEVO_[A-Z0-9_]+)=`).FindAllStringSubmatch(string(settingsTemplate), -1)
	if len(names) < 10 {
		t.Fatalf("the template names %d settings", len(names))
	}
	for _, m := range names {
		name := m[1]
		service := strings.ToLower(strings.Split(name, "_")[1])
		if !strings.Contains(string(config), `"`+name+`"`) && !known[service][name] {
			t.Errorf("nothing reads %s", name)
		}
		if owned[name] {
			t.Errorf("Lite ignores %s", name)
		}
		if !strings.Contains(string(compose), "      "+name+": ${"+name+":-") {
			t.Errorf("compose.yml does not pass %s", name)
		}
	}
	if s, err := parseSettings(string(settingsTemplate)); err != nil || len(s) != 0 {
		t.Fatalf("the template must change nothing: %v %v", s, err)
	}
}

func TestSettingsFile(t *testing.T) {
	l := &Local{Home: t.TempDir(), logger: log.New(io.Discard, "", 0)}
	path := filepath.Join(l.Home, "settings.env")
	if err := l.loadSettings(); err != nil {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(path); err != nil || string(raw) != string(settingsTemplate) {
		t.Fatalf("the first start writes the template: %v", err)
	}
	t.Setenv("TOKEVO_CORE_LOG_LEVEL", "warn")
	t.Setenv("TOKEVO_LITE_PUBLIC_URL", "")
	t.Setenv("TOKEVO_LITE_SMTP_FROM", "")
	text := "# comment\r\n\nTOKEVO_CORE_LOG_LEVEL=debug\r\nTOKEVO_LITE_PUBLIC_URL = https://t.example.com\r\nTOKEVO_LITE_SMTP_FROM=\"Tokevo <t@example.com>\"\n"
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := l.loadSettings(); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"TOKEVO_CORE_LOG_LEVEL":  "warn",
		"TOKEVO_LITE_PUBLIC_URL": "https://t.example.com",
		"TOKEVO_LITE_SMTP_FROM":  "Tokevo <t@example.com>",
	} {
		if got := os.Getenv(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	for _, bad := range []string{"s3cret", "PATH=s3cret", "export TOKEVO_CORE_LOG_LEVEL=s3cret"} {
		_, err := parseSettings("\n" + bad)
		if err == nil || !strings.Contains(err.Error(), "line 2") || strings.Contains(err.Error(), "s3cret") {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

func TestSMTPReachesAuthAndCore(t *testing.T) {
	cfg := testConfig(t, map[string]string{
		"TOKEVO_LITE_SMTP_URL":  "smtp://me%40example.com:p%40ss@smtp.example.com",
		"TOKEVO_LITE_SMTP_FROM": "Tokevo <tokevo@example.com>",
	})
	known, _ := catalog(t)
	for svc, prefix := range map[Service]string{Auth: "TOKEVO_AUTH_INVITATION_SMTP_", Core: "TOKEVO_CORE_NOTIFICATION_SMTP_"} {
		env := Defaults(svc, cfg, Secrets{})
		for suffix, want := range map[string]string{
			"HOST": "smtp.example.com", "PORT": "587", "USERNAME": "me@example.com", "PASSWORD": "p@ss",
			"FROM": "Tokevo <tokevo@example.com>",
		} {
			if env[prefix+suffix] != want || !known[string(svc)][prefix+suffix] {
				t.Errorf("%s%s = %q", prefix, suffix, env[prefix+suffix])
			}
		}
	}
	if got := Defaults(Auth, cfg, Secrets{})["TOKEVO_AUTH_INVITATION_APP_URL"]; got != cfg.PublicURL {
		t.Errorf("invitations link to %q", got)
	}
	if _, set := Defaults(Auth, testConfig(t, nil), Secrets{})["TOKEVO_AUTH_INVITATION_APP_URL"]; set {
		t.Error("auth refuses an invitation URL without a relay")
	}
}

func TestSMTPRefusals(t *testing.T) {
	const from, app = "t@example.com", "https://t.example.com"
	for name, c := range map[string][3]string{
		"sender only":   {"", from, app},
		"no sender":     {"smtp://smtp.example.com", "", app},
		"not smtp":      {"https://smtp.example.com", from, app},
		"no scheme":     {"smtp.example.com:587", from, app},
		"implicit TLS":  {"smtps://smtp.example.com", from, app},
		"port 465":      {"smtp://smtp.example.com:465", from, app},
		"no password":   {"smtp://s3cret@smtp.example.com", from, app},
		"plain address": {"smtp://smtp.example.com", from, "http://10.0.0.1:8080"},
	} {
		if _, err := parseSMTP(c[0], c[1], c[2]); err == nil || strings.Contains(err.Error(), "s3cret") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if s, err := parseSMTP("", "", app); s != nil || err != nil {
		t.Errorf("no relay: %v %v", s, err)
	}
}

func TestAnEmptySettingFromComposeIsUnset(t *testing.T) {
	cfg := testConfig(t, nil)
	vars, _ := Environ(Core, cfg, Secrets{}, []string{"TOKEVO_CORE_LOG_LEVEL=", "TOKEVO_CORE_NOTIFICATION_APP_URL="})
	all := "\n" + strings.Join(vars, "\n") + "\n"
	if strings.Contains(all, "TOKEVO_CORE_LOG_LEVEL") {
		t.Error("an empty value must leave the service's default")
	}
	if !strings.Contains(all, "\nTOKEVO_CORE_NOTIFICATION_APP_URL=\n") {
		t.Error("an empty value clears one of Lite's own defaults")
	}
}

func TestAttachReadsTheInstallThatIsRunning(t *testing.T) {
	home := t.TempDir()
	logger := log.New(io.Discard, "", 0)
	if _, err := AttachLocal(home, logger); err == nil {
		t.Fatal("a directory without an install must be refused")
	}
	running := &Local{Home: home, logger: logger}
	if err := running.loadPasswords(); err != nil {
		t.Fatal(err)
	}
	if err := running.takeLock(); err != nil {
		t.Fatal(err)
	}
	defer running.unlock()
	t.Setenv("TOKEVO_LITE_DB_PORT", "19999")
	attached, err := AttachLocal(home, logger)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"TOKEVO_LITE_DB_AUTH_PASSWORD": running.passwords[localAuthRole],
		"TOKEVO_LITE_DB_PORT":          "19999",
		"TOKEVO_LITE_DATA_DIR":         filepath.Join(home, "data"),
	} {
		if got := attached.Getenv(name); got != want || got == "" {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
}
