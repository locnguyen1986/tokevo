package launcher

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	GatewayPort        = 18080
	CorePort           = 18090
	AuthPort           = 18092
	BillingPort        = 18093
	GatewayMetricsPort = 19092
	CoreMetricsPort    = 19091
	AuthMetricsPort    = 19093
	BillingMetricsPort = 19094
)

type Config struct {
	AuthDatabaseURL    string
	CoreDatabaseURL    string
	Billing            bool
	BillingDatabaseURL string
	PublicURL          string
	AdminPublicURL     string
	ListenHost         string
	WebPort            int
	AdminPort          int
	DataDir            string
	BinDir             string
	WebRoot            string
	AdminRoot          string
	DocsRoot           string
	Environment        string
	AdminEmail         string
	AdminPassword      string
	AdminName          string
	StartTimeout       time.Duration
	TrustedProxies     []netip.Prefix
	SMTP               *SMTP
}

func LoadConfig(getenv func(string) string) (Config, error) {
	get := func(key, def string) string {
		if v := strings.TrimSpace(getenv(key)); v != "" {
			return v
		}
		return def
	}
	cfg := Config{
		DataDir:       get("TOKEVO_LITE_DATA_DIR", "/data"),
		BinDir:        get("TOKEVO_LITE_BIN_DIR", "/app"),
		AdminEmail:    strings.ToLower(get("TOKEVO_LITE_ADMIN_EMAIL", "")),
		AdminPassword: getenv("TOKEVO_LITE_ADMIN_PASSWORD"),
		AdminName:     get("TOKEVO_LITE_ADMIN_NAME", "Administrator"),
		ListenHost:    get("TOKEVO_LITE_LISTEN_HOST", ""),
	}
	if cfg.ListenHost != "" {
		if _, err := netip.ParseAddr(cfg.ListenHost); err != nil {
			return Config{}, errors.New("TOKEVO_LITE_LISTEN_HOST must be an IP address, like 127.0.0.1 or 0.0.0.0")
		}
	}
	var err error
	if cfg.DataDir, err = absPath("TOKEVO_LITE_DATA_DIR", cfg.DataDir); err != nil {
		return Config{}, err
	}
	if cfg.BinDir, err = absPath("TOKEVO_LITE_BIN_DIR", cfg.BinDir); err != nil {
		return Config{}, err
	}
	for _, p := range []struct {
		name string
		dst  *string
		def  string
	}{
		{"TOKEVO_LITE_WEB_ROOT", &cfg.WebRoot, filepath.Join(cfg.BinDir, "web")},
		{"TOKEVO_LITE_ADMIN_ROOT", &cfg.AdminRoot, filepath.Join(cfg.BinDir, "admin")},
		{"TOKEVO_LITE_DOCS_ROOT", &cfg.DocsRoot, filepath.Join(cfg.BinDir, "public-docs")},
	} {
		if *p.dst, err = absPath(p.name, get(p.name, p.def)); err != nil {
			return Config{}, err
		}
	}

	if cfg.AuthDatabaseURL, err = serviceDatabaseURL("AUTH", get, getenv); err != nil {
		return Config{}, err
	}
	if cfg.CoreDatabaseURL, err = serviceDatabaseURL("CORE", get, getenv); err != nil {
		return Config{}, err
	}
	if cfg.Billing, err = billingEnabled(getenv); err != nil {
		return Config{}, err
	}
	if cfg.Billing {
		if cfg.BillingDatabaseURL, err = serviceDatabaseURL("BILLING", get, getenv); err != nil {
			return Config{}, err
		}
	}
	if cfg.WebPort, err = port(get("TOKEVO_LITE_WEB_PORT", "8080")); err != nil {
		return Config{}, fmt.Errorf("TOKEVO_LITE_WEB_PORT: %w", err)
	}
	if cfg.AdminPort, err = port(get("TOKEVO_LITE_ADMIN_PORT", "8081")); err != nil {
		return Config{}, fmt.Errorf("TOKEVO_LITE_ADMIN_PORT: %w", err)
	}
	if cfg.PublicURL, err = canonicalOrigin(get("TOKEVO_LITE_PUBLIC_URL", fmt.Sprintf("http://localhost:%d", cfg.WebPort))); err != nil {
		return Config{}, fmt.Errorf("TOKEVO_LITE_PUBLIC_URL: %w", err)
	}
	if cfg.AdminPublicURL, err = canonicalOrigin(get("TOKEVO_LITE_ADMIN_PUBLIC_URL", fmt.Sprintf("http://localhost:%d", cfg.AdminPort))); err != nil {
		return Config{}, fmt.Errorf("TOKEVO_LITE_ADMIN_PUBLIC_URL: %w", err)
	}
	if cfg.TrustedProxies, err = parsePrefixes(get("TOKEVO_LITE_TRUSTED_PROXIES", "")); err != nil {
		return Config{}, fmt.Errorf("TOKEVO_LITE_TRUSTED_PROXIES: %w", err)
	}
	if cfg.SMTP, err = parseSMTP(get("TOKEVO_LITE_SMTP_URL", ""), get("TOKEVO_LITE_SMTP_FROM", ""), cfg.PublicURL); err != nil {
		return Config{}, err
	}
	if cfg.StartTimeout, err = time.ParseDuration(get("TOKEVO_LITE_START_TIMEOUT", "180s")); err != nil || cfg.StartTimeout <= 0 {
		return Config{}, errors.New("TOKEVO_LITE_START_TIMEOUT must be a positive duration")
	}

	cfg.Environment = strings.ToLower(get("TOKEVO_ENVIRONMENT", ""))
	if cfg.Environment == "" {
		cfg.Environment = "prod"
		if !cfg.HTTPS() {
			cfg.Environment = "dev"
		}
	}
	if err := cfg.normalizeDatabases(); err != nil {
		return Config{}, err
	}
	return cfg, cfg.validate()
}

func billingEnabled(getenv func(string) string) (bool, error) {
	raw := strings.TrimSpace(getenv("TOKEVO_LITE_BILLING"))
	if raw == "" {
		return false, nil
	}
	on, err := strconv.ParseBool(raw)
	if err != nil {
		return false, errors.New("TOKEVO_LITE_BILLING must be true or false")
	}
	return on, nil
}

func databaseURL(svc string, get func(key, def string) string, getenv func(string) string) (string, error) {
	host := get("TOKEVO_LITE_DB_HOST", "")
	name := get("TOKEVO_LITE_DB_NAME", "")
	userKey, passKey := "TOKEVO_LITE_DB_"+svc+"_USER", "TOKEVO_LITE_DB_"+svc+"_PASSWORD"
	if get(userKey, "") == "" {
		userKey, passKey = "TOKEVO_LITE_DB_USER", "TOKEVO_LITE_DB_PASSWORD" //nolint:gosec // G101: environment variable names, not credentials
	}
	user := get(userKey, "")
	if name == "" || user == "" {
		return "", fmt.Errorf("TOKEVO_LITE_DB_HOST needs TOKEVO_LITE_DB_NAME and TOKEVO_LITE_DB_%s_USER (or TOKEVO_LITE_DB_USER)", svc)
	}
	p, err := strconv.Atoi(get("TOKEVO_LITE_DB_PORT", "5432"))
	if err != nil || p < 1 || p > 65535 {
		return "", errors.New("TOKEVO_LITE_DB_PORT must be a TCP port")
	}
	mode := get("TOKEVO_LITE_DB_SSLMODE", "disable")
	switch mode {
	case "disable", "allow", "prefer", "require", "verify-ca", "verify-full":
	default:
		return "", errors.New("TOKEVO_LITE_DB_SSLMODE must be a PostgreSQL sslmode (disable, require, verify-full, ...)")
	}
	u := url.URL{
		Scheme:   "postgres",
		Host:     net.JoinHostPort(host, strconv.Itoa(p)),
		Path:     "/" + name,
		RawQuery: url.Values{"sslmode": {mode}}.Encode(),
	}
	if pw := getenv(passKey); pw != "" {
		u.User = url.UserPassword(user, pw)
	} else {
		u.User = url.User(user)
	}
	return u.String(), nil
}

func serviceDatabaseURL(svc string, get func(key, def string) string, getenv func(string) string) (string, error) {
	if v := get("TOKEVO_LITE_"+svc+"_DATABASE_URL", ""); v != "" {
		return v, nil
	}
	if v := get("TOKEVO_LITE_DATABASE_URL", ""); v != "" {
		return v, nil
	}
	if get("TOKEVO_LITE_DB_HOST", "") == "" {
		return "", nil
	}
	return databaseURL(svc, get, getenv)
}

func canonicalOrigin(raw string) (string, error) {
	bad := errors.New("must be an http(s) origin with no path, query or credentials, like https://tokevo.example.com")
	if strings.ContainsAny(raw, "?#") {
		return "", bad
	}
	u, err := url.Parse(raw)
	if err != nil || u.Opaque != "" || u.User != nil || (u.Path != "" && u.Path != "/") {
		return "", bad
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", bad
	}
	host, err := canonicalHost(u.Hostname())
	if err != nil {
		return "", err
	}
	if p := u.Port(); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return "", bad
		}
		if (scheme != "http" || n != 80) && (scheme != "https" || n != 443) {
			host += ":" + strconv.Itoa(n)
		}
	} else if strings.HasSuffix(u.Host, ":") {
		return "", bad
	}
	return scheme + "://" + host, nil
}

func canonicalHost(raw string) (string, error) {
	if raw == "" {
		return "", errors.New("must name a host")
	}
	if a, err := netip.ParseAddr(raw); err == nil {
		switch {
		case a.Zone() != "":
			return "", errors.New("an IPv6 zone is not allowed in a browser origin")
		case a.Is4In6():
			return "", errors.New("use the plain IPv4 address instead of an IPv4-mapped IPv6 address")
		case a.Is6():
			return "[" + a.String() + "]", nil
		}
		return a.String(), nil
	}
	if strings.Contains(raw, ":") {
		return "", fmt.Errorf("%q is not a valid IP address", raw)
	}
	for _, r := range raw {
		if r >= 0x80 {
			return "", fmt.Errorf("host %q must be ASCII: give an internationalized name in its punycode (xn--) form", raw)
		}
	}
	host := strings.ToLower(raw)
	for _, r := range host {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' && r != '.' && r != '_' {
			return "", fmt.Errorf("host %q has a character a browser origin cannot carry", raw)
		}
	}
	labels := strings.Split(strings.TrimSuffix(host, "."), ".")
	last := labels[len(labels)-1]
	if last == "" || strings.Trim(last, "0123456789") == "" || strings.HasPrefix(last, "0x") {
		return "", fmt.Errorf("host %q looks like an IPv4 address but is not one in dotted-decimal form", raw)
	}
	return host, nil
}

func parsePrefixes(raw string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if strings.Contains(part, "/") {
			p, err := netip.ParsePrefix(part)
			if err != nil {
				return nil, fmt.Errorf("%q is not a CIDR", part)
			}
			out = append(out, p.Masked())
			continue
		}
		a, err := netip.ParseAddr(part)
		if err != nil {
			return nil, fmt.Errorf("%q is not an IP address or CIDR", part)
		}
		a = a.Unmap()
		out = append(out, netip.PrefixFrom(a, a.BitLen()))
	}
	return out, nil
}

func absPath(name, p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", fmt.Errorf("%s: %w", name, err)
	}
	return abs, nil
}

func port(raw string) (int, error) {
	p, err := strconv.Atoi(raw)
	if err != nil || p < 1 || p > 65535 {
		return 0, errors.New("must be a TCP port")
	}
	switch p {
	case GatewayPort, CorePort, AuthPort, GatewayMetricsPort, CoreMetricsPort, AuthMetricsPort, DemoPort:
		return 0, fmt.Errorf("%d is reserved for an internal service", p)
	}
	return p, nil
}

type dbTarget struct {
	host, port, name string
	options          url.Values
}

var targetOptions = []string{"host", "hostaddr", "port", "dbname", "service", "servicefile"}

func parseDBTarget(dsn string) (dbTarget, *url.Userinfo, error) {
	u, err := url.Parse(dsn)
	if err != nil {
		return dbTarget{}, nil, errors.New("not a valid URL")
	}
	if u.Scheme != "postgres" && u.Scheme != "postgresql" {
		return dbTarget{}, nil, errors.New("must be a postgres:// URL")
	}
	if u.Host == "" || strings.Contains(u.Host, ",") {
		return dbTarget{}, nil, errors.New("must name exactly one host")
	}
	q := u.Query()
	t := dbTarget{host: strings.ToLower(u.Hostname()), port: u.Port()}
	if t.port == "" {
		t.port = "5432"
	}
	t.name = strings.TrimPrefix(u.Path, "/")
	if strings.Contains(t.name, "/") {
		return dbTarget{}, nil, errors.New("has more than one path segment")
	}
	if names := q["dbname"]; len(names) > 0 {
		if len(names) > 1 || t.name != "" {
			return dbTarget{}, nil, errors.New("names its database more than once (path and dbname, or repeated dbname)")
		}
		t.name = names[0]
	}
	for _, k := range targetOptions {
		if k != "dbname" && q.Has(k) {
			return dbTarget{}, nil, fmt.Errorf("sets the connection option %q; give the server only as the URL's host and port", k)
		}
	}
	login := u.User
	if q.Has("user") || q.Has("password") {
		if login != nil || len(q["user"]) > 1 || len(q["password"]) > 1 {
			return dbTarget{}, nil, errors.New("gives its login more than once (in the URL and as user/password options)")
		}
		if q.Get("password") != "" {
			login = url.UserPassword(q.Get("user"), q.Get("password"))
		} else {
			login = url.User(q.Get("user"))
		}
	}
	for _, k := range []string{"user", "password", "dbname"} {
		q.Del(k)
	}
	t.options = q
	return t, login, nil
}

func (t dbTarget) dsn(login *url.Userinfo) string {
	u := url.URL{
		Scheme:   "postgres",
		User:     login,
		Host:     net.JoinHostPort(t.host, t.port),
		Path:     "/" + t.name,
		RawQuery: t.options.Encode(),
	}
	return u.String()
}

func (c *Config) normalizeDatabases() error {
	targets := map[string]dbTarget{}
	logins := map[string]*url.Userinfo{}
	dsns := map[string]string{"AUTH": c.AuthDatabaseURL, "CORE": c.CoreDatabaseURL}
	if c.Billing {
		dsns["BILLING"] = c.BillingDatabaseURL
	}
	for svc, dsn := range dsns {
		if dsn == "" {
			return fmt.Errorf("no database for %s: set TOKEVO_LITE_DB_HOST, TOKEVO_LITE_DB_NAME and TOKEVO_LITE_DB_%s_USER / TOKEVO_LITE_DB_%s_PASSWORD (or a shared TOKEVO_LITE_DB_USER / TOKEVO_LITE_DB_PASSWORD), or TOKEVO_LITE_%s_DATABASE_URL / TOKEVO_LITE_DATABASE_URL", svc, svc, svc, svc)
		}
		t, login, err := parseDBTarget(dsn)
		if err != nil {
			return fmt.Errorf("the %s database URL %w", svc, err)
		}
		if t.name == "" {
			return fmt.Errorf("the %s database URL names no database: set TOKEVO_LITE_DB_NAME, or a database in the URL path", svc)
		}
		targets[svc], logins[svc] = t, login
	}
	if diff := targets["AUTH"].differences(targets["CORE"]); len(diff) > 0 {
		return fmt.Errorf("the auth and core database URLs must name the same database and differ only in user and password; they differ in: %s", strings.Join(diff, ", "))
	}
	if c.Billing {
		if diff := targets["AUTH"].differences(targets["BILLING"]); len(diff) > 0 {
			return fmt.Errorf("the auth and billing database URLs must name the same database and differ only in user and password; they differ in: %s", strings.Join(diff, ", "))
		}
		c.BillingDatabaseURL = targets["BILLING"].dsn(logins["BILLING"])
	}
	c.AuthDatabaseURL = targets["AUTH"].dsn(logins["AUTH"])
	c.CoreDatabaseURL = targets["CORE"].dsn(logins["CORE"])
	return nil
}

func (t dbTarget) differences(o dbTarget) []string {
	var diff []string
	if t.host != o.host {
		diff = append(diff, "host")
	}
	if t.port != o.port {
		diff = append(diff, "port")
	}
	if t.name != o.name {
		diff = append(diff, "database name")
	}
	keys := map[string]bool{}
	for k := range t.options {
		keys[k] = true
	}
	for k := range o.options {
		keys[k] = true
	}
	var opts []string
	for k := range keys {
		if strings.Join(t.options[k], "\x00") != strings.Join(o.options[k], "\x00") {
			opts = append(opts, k)
		}
	}
	sort.Strings(opts)
	for _, k := range opts {
		diff = append(diff, "option "+k)
	}
	return diff
}

func (c Config) validate() error {
	if c.PublicURL == c.AdminPublicURL {
		return errors.New("TOKEVO_LITE_ADMIN_PUBLIC_URL must differ from TOKEVO_LITE_PUBLIC_URL: the console is a separate origin")
	}
	if c.WebPort == c.AdminPort {
		return errors.New("TOKEVO_LITE_WEB_PORT and TOKEVO_LITE_ADMIN_PORT must differ")
	}
	for _, p := range []int{c.WebPort, c.AdminPort} {
		if c.Billing && (p == BillingPort || p == BillingMetricsPort) {
			return fmt.Errorf("port %d is reserved for the billing service", p)
		}
	}
	if c.Environment != "dev" && c.Environment != "prod" {
		return errors.New("TOKEVO_ENVIRONMENT must be dev or prod for Tokevo Lite")
	}
	if c.Environment == "prod" && (!c.HTTPS() || !strings.HasPrefix(c.AdminPublicURL, "https://")) {
		return errors.New("TOKEVO_ENVIRONMENT=prod needs https public URLs; put a TLS proxy in front and set TOKEVO_LITE_PUBLIC_URL / TOKEVO_LITE_ADMIN_PUBLIC_URL to its https addresses")
	}
	return nil
}

func (c Config) HTTPS() bool { return strings.HasPrefix(c.PublicURL, "https://") }

func (c Config) SecretsPath() string { return filepath.Join(c.DataDir, "secrets", "lite.env") }

func Getenv(key string) string { return os.Getenv(key) }
