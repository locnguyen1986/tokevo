package launcher

import (
	"fmt"
	"net/url"
	"path/filepath"
	"sort"
	"strings"
)

// Service names the three children. Billing is deliberately absent.
type Service string

const (
	Gateway Service = "gateway"
	Core    Service = "core"
	Auth    Service = "auth"
)

// prefix is the configuration contract's runtime prefix for a service.
func (s Service) prefix() string { return "TOKEVO_" + strings.ToUpper(string(s)) + "_" }

// passthrough are process-level variables every child may need (TLS roots,
// outbound proxies to model providers, locale). Nothing service-specific.
var passthrough = []string{
	"PATH", "HOME", "TZ", "LANG", "LC_ALL", "TMPDIR",
	"SSL_CERT_FILE", "SSL_CERT_DIR",
	"HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "no_proxy",
	"TOKEVO_IMAGE_VERSION",
}

// Schemas Lite places the services in. Bootstrap (migrations, the service
// token, the first administrator) and the user command write to the auth
// schema, so the running auth service must read the same one.
const (
	authSchema = "tokevo_auth"
	coreSchema = "llm_api"
)

// owned are settings Lite must control: for the processes to find each
// other, for the launcher's health checks to mean anything, and for
// settings that must agree with bootstrap or with another service (schemas,
// secrets, the service token, the delegation key id and audience). Secrets
// are supplied through their TOKEVO_LITE_* names instead. An operator value
// for one of these is ignored with a warning.
var owned = map[string]bool{}

func init() {
	for _, k := range []string{
		"TOKEVO_GATEWAY_HTTP_PORT",
		"TOKEVO_GATEWAY_CORE_URL",
		"TOKEVO_GATEWAY_AUTH_URL",
		"TOKEVO_GATEWAY_BILLING_URL",
		"TOKEVO_GATEWAY_AUTHZ_DELEGATION_PRIVATE_KEY",
		"TOKEVO_GATEWAY_AUTHZ_DELEGATION_KEY_ID",
		"TOKEVO_GATEWAY_TRUSTED_PROXIES",
		"TOKEVO_CORE_HTTP_PORT",
		"TOKEVO_CORE_AUTH_URL",
		"TOKEVO_CORE_DELEGATION_JWKS_URL",
		"TOKEVO_CORE_DELEGATION_AUDIENCE",
		"TOKEVO_CORE_BILLING_URL",
		"TOKEVO_CORE_BILLING_MODE",
		"TOKEVO_CORE_DB_DSN",
		"TOKEVO_CORE_DB_SCHEMA",
		"TOKEVO_CORE_AUTH_SERVICE_TOKEN",
		"TOKEVO_CORE_MODEL_PROVIDER_SECRET",
		"TOKEVO_CORE_CLAUDE_POOL_TOKEN_ENCRYPTION_KEY",
		"TOKEVO_CORE_CLAUDE_POOL_TOKEN_ENCRYPTION_KEY_ID",
		"TOKEVO_CORE_GUARDRAILS_CLOAK_SECRET",
		"TOKEVO_AUTH_HTTP_PORT",
		"TOKEVO_AUTH_CORE_URL",
		"TOKEVO_AUTH_DB_DSN",
		"TOKEVO_AUTH_DB_SCHEMA",
		"TOKEVO_AUTH_ENCRYPTION_SECRET",
		"TOKEVO_AUTH_JWT_SIGNING_SECRET",
		"TOKEVO_AUTH_PASSWORD_DIRECTORY",
		"TOKEVO_AUTH_KEYCLOAK_ENABLED",
	} {
		owned[k] = true
	}
}

func local(port int) string { return fmt.Sprintf("http://127.0.0.1:%d", port) }

// Defaults returns Lite's configuration for one service, before operator
// overrides. Every key is a runtime name from the configuration catalog
// (contract/configenv/catalog.json); a test holds them to it.
func Defaults(svc Service, cfg Config, sec Secrets) map[string]string {
	origins := cfg.PublicURL + "," + cfg.AdminPublicURL
	secure := fmt.Sprint(cfg.HTTPS())
	switch svc {
	case Gateway:
		return map[string]string{
			"TOKEVO_GATEWAY_HTTP_HOST":                    "127.0.0.1",
			"TOKEVO_GATEWAY_HTTP_PORT":                    fmt.Sprint(GatewayPort),
			"TOKEVO_GATEWAY_METRICS_PORT":                 fmt.Sprint(GatewayMetricsPort),
			"TOKEVO_GATEWAY_CORE_URL":                     local(CorePort),
			"TOKEVO_GATEWAY_AUTH_URL":                     local(AuthPort),
			"TOKEVO_GATEWAY_BILLING_URL":                  "",
			"TOKEVO_GATEWAY_AUTHZ_DELEGATION_PRIVATE_KEY": sec.DelegationPrivateKey,
			"TOKEVO_GATEWAY_AUTHZ_DELEGATION_KEY_ID":      "lite-1",
			"TOKEVO_GATEWAY_REQUIRE_PERSISTENT_KEY":       "true",
			"TOKEVO_GATEWAY_READYZ_PEERS":                 "core,auth",
			"TOKEVO_GATEWAY_TRUSTED_PROXIES":              gatewayTrustedProxies(cfg),
			"TOKEVO_GATEWAY_CORS_ALLOWED_ORIGINS":         origins,
			"TOKEVO_GATEWAY_MCP_PUBLIC_URL":               cfg.PublicURL,
		}
	case Core:
		// Versioned prices need the Discovery inbox: core refuses the other
		// combination. An operator may set both to switch either way.
		priceSource, syncMode := "legacy", "legacy"
		if sec.VersionedPrices {
			priceSource, syncMode = "offerings", "inbox"
		}
		return map[string]string{
			"TOKEVO_CORE_PRICE_SOURCE":                        priceSource,
			"TOKEVO_CORE_CATALOG_SYNC_MODE":                   syncMode,
			"TOKEVO_CORE_HTTP_HOST":                           "127.0.0.1",
			"TOKEVO_CORE_HTTP_PORT":                           fmt.Sprint(CorePort),
			"TOKEVO_CORE_METRICS_PORT":                        fmt.Sprint(CoreMetricsPort),
			"TOKEVO_CORE_DB_DSN":                              cfg.CoreDatabaseURL,
			"TOKEVO_CORE_DB_SCHEMA":                           coreSchema,
			"TOKEVO_CORE_AUTO_MIGRATE":                        "true",
			"TOKEVO_CORE_AUTH_URL":                            local(AuthPort),
			"TOKEVO_CORE_AUTH_SERVICE_TOKEN":                  sec.ServiceToken,
			"TOKEVO_CORE_DELEGATION_JWKS_URL":                 local(GatewayPort) + "/.well-known/tokevo-authz-jwks.json",
			"TOKEVO_CORE_DELEGATION_AUDIENCE":                 "tokevo-core",
			"TOKEVO_CORE_MODEL_PROVIDER_SECRET":               sec.ModelProviderSecret,
			"TOKEVO_CORE_CLAUDE_POOL_TOKEN_ENCRYPTION_KEY":    sec.PoolEncryptionKey,
			"TOKEVO_CORE_CLAUDE_POOL_TOKEN_ENCRYPTION_KEY_ID": "lite-v1",
			"TOKEVO_CORE_GUARDRAILS_CLOAK_SECRET":             sec.GuardrailsCloak,
			// No billing service: nothing is authorized or debited, usage is
			// still metered, and the apps hide wallets and deposits.
			"TOKEVO_CORE_BILLING_URL":         "",
			"TOKEVO_CORE_BILLING_MODE":        "DISABLED",
			"TOKEVO_CORE_BILLING_UI_DISABLED": "true",
			// Personal organizations are provisioned at first sign-in, as in
			// the production profile.
			"TOKEVO_CORE_ORG_PROVISIONING_ENABLED": "true",
			// Lite gets its sign-in methods from auth.
			"TOKEVO_CORE_LOGIN_METHODS":        "none",
			"TOKEVO_CORE_PREVIEW_AUTH_MODE":    "oauth",
			"TOKEVO_CORE_OAUTH_FRONTEND_URL":   cfg.PublicURL,
			"TOKEVO_CORE_OAUTH_REDIRECT_URI":   cfg.PublicURL + "/auth/callback",
			"TOKEVO_CORE_NOTIFICATION_APP_URL": cfg.PublicURL,
			"TOKEVO_CORE_MCP_ALLOWED_ORIGINS":  cfg.PublicURL,
			// One host, local disk: no Redis, no S3.
			"TOKEVO_CORE_MEDIA_STORAGE_BACKEND":      "local",
			"TOKEVO_CORE_MEDIA_LOCAL_STORAGE_PATH":   filepath.Join(cfg.DataDir, "media"),
			"TOKEVO_CORE_MEDIA_PUBLIC_URL":           cfg.PublicURL,
			"TOKEVO_CORE_CAPTURE_LOCAL_STORAGE_PATH": filepath.Join(cfg.DataDir, "capture"),
			"TOKEVO_CORE_USAGE_JOURNAL_DIR":          filepath.Join(cfg.DataDir, "usage-journal"),
			"TOKEVO_CORE_REMOTE_LLM_ENABLED":         "false",
			"TOKEVO_CORE_MODEL_SYNC_ENABLED":         "false",
		}
	case Auth:
		// TOKEVO_LITE_ADMIN_EMAIL is deliberately not passed on as
		// TOKEVO_AUTH_SYSTEM_ADMIN_EMAIL: bootstrap-admin grants the first
		// administrator a durable platform Owner role by user id, and an
		// email allowlist would keep granting platform standing to that
		// address after the owner is retired.
		return map[string]string{
			"TOKEVO_AUTH_HTTP_HOST":                "127.0.0.1",
			"TOKEVO_AUTH_HTTP_PORT":                fmt.Sprint(AuthPort),
			"TOKEVO_AUTH_METRICS_PORT":             fmt.Sprint(AuthMetricsPort),
			"TOKEVO_AUTH_DB_DSN":                   cfg.AuthDatabaseURL,
			"TOKEVO_AUTH_DB_SCHEMA":                authSchema,
			"TOKEVO_AUTH_CORE_URL":                 local(CorePort),
			"TOKEVO_AUTH_JWT_SIGNING_SECRET":       sec.JWTSigningSecret,
			"TOKEVO_AUTH_JWT_ISSUER":               "tokevo",
			"TOKEVO_AUTH_ENCRYPTION_SECRET":        sec.AuthEncryptionSecret,
			"TOKEVO_AUTH_REFRESH_COOKIE_SECURE":    secure,
			"TOKEVO_AUTH_BROWSER_ORIGINS":          origins,
			"TOKEVO_AUTH_PREVIEW_AUTH_MODE":        "oauth",
			"TOKEVO_AUTH_KEYCLOAK_ENABLED":         "false",
			"TOKEVO_AUTH_PASSWORD_DIRECTORY":       "local",
			"TOKEVO_AUTH_PASSWORD_LOGIN_ENABLED":   "true",
			"TOKEVO_AUTH_ORG_PROVISIONING_ENABLED": "true",
			"TOKEVO_AUTH_MCP_PUBLIC_URL":           cfg.PublicURL,
			"TOKEVO_AUTH_MCP_APP_URL":              cfg.PublicURL,
		}
	}
	return nil
}

// gatewayTrustedProxies names the hops the gateway skips when it looks for the
// caller's address: the launcher's own front door, and the proxies the
// operator put in front of that. The front door drops forwarding headers from
// every other peer, so the gateway never sees an address a stranger claimed.
func gatewayTrustedProxies(cfg Config) string {
	hops := []string{"127.0.0.1/32"}
	for _, p := range cfg.TrustedProxies {
		hops = append(hops, p.String())
	}
	return strings.Join(hops, ",")
}

// Environ builds one child's environment: the process basics, Lite's
// defaults for that service, then the operator's own TOKEVO_<SERVICE>_*
// values. Another service's variables never leak in. It returns the
// environment and the operator keys it ignored because Lite owns them.
func Environ(svc Service, cfg Config, sec Secrets, parent []string) ([]string, []string) {
	vals := map[string]string{"TOKEVO_ENVIRONMENT": cfg.Environment}
	parentMap := map[string]string{}
	for _, kv := range parent {
		k, v, ok := strings.Cut(kv, "=")
		if ok {
			parentMap[k] = v
		}
	}
	for _, k := range passthrough {
		if v, ok := parentMap[k]; ok {
			vals[k] = v
		}
	}
	for k, v := range Defaults(svc, cfg, sec) {
		vals[k] = v
	}
	var ignored []string
	for k, v := range parentMap {
		if !strings.HasPrefix(k, svc.prefix()) {
			continue
		}
		if owned[k] {
			if v != vals[k] {
				ignored = append(ignored, k)
			}
			continue
		}
		vals[k] = v
	}
	out := make([]string, 0, len(vals))
	for k, v := range vals {
		out = append(out, k+"="+v)
	}
	sort.Strings(out)
	sort.Strings(ignored)
	return out, ignored
}

// localUserKeys are the auth settings the auth-local-user command shares
// with the running auth service. All are launcher-owned, so both always see
// the same values.
var localUserKeys = []string{"TOKEVO_AUTH_DB_DSN", "TOKEVO_AUTH_DB_SCHEMA", "TOKEVO_AUTH_ENCRYPTION_SECRET"}

// LocalUserEnviron is the environment for the auth-local-user command: the
// auth database settings only, taken from the auth service's own defaults.
func LocalUserEnviron(cfg Config, sec Secrets, parent []string, extra map[string]string) []string {
	defaults := Defaults(Auth, cfg, sec)
	vals := map[string]string{}
	for _, k := range localUserKeys {
		vals[k] = defaults[k]
	}
	for _, kv := range parent {
		k, v, ok := strings.Cut(kv, "=")
		if ok && (k == "PATH" || k == "HOME" || k == "TZ" || k == "SSL_CERT_FILE" || k == "SSL_CERT_DIR") {
			vals[k] = v
		}
	}
	for k, v := range extra {
		vals[k] = v
	}
	out := make([]string, 0, len(vals))
	for k, v := range vals {
		out = append(out, k+"="+v)
	}
	sort.Strings(out)
	return out
}

// describeDSN names the database for logs: host, port and database name
// only. Credentials may sit in the userinfo or in query parameters, so
// nothing else is printed.
func describeDSN(dsn string) string {
	u, err := url.Parse(dsn)
	if err != nil {
		return "(unparseable)"
	}
	p := u.Port()
	if p == "" {
		p = "5432"
	}
	return fmt.Sprintf("host %s port %s database %s", u.Hostname(), p, strings.TrimPrefix(u.Path, "/"))
}
