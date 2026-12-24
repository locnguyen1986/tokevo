package configenv

import (
	"strings"
	"testing"
)

func TestScopedResolutionAndDiagnosticLabels(t *testing.T) {
	resolved, warnings, err := Resolve("gateway", map[string]string{"TOKEVO_ENVIRONMENT": "stag", "TOKEVO_GATEWAY_HTTP_PORT": "8080"})
	if err != nil || len(warnings) != 0 || resolved["HTTP_PORT"] != "8080" {
		t.Fatalf("resolution failed: %v", err)
	}
	_, _, err = Resolve("gateway", map[string]string{"TOKEVO_ENVIRONMENT": "stag", "TOKEVO_GATEWAY_HTTP_PORT": "private-accidental-paste"})
	if err == nil || !strings.Contains(err.Error(), "STAG_GATEWAY_HTTP_PORT") || strings.Contains(err.Error(), "private-accidental-paste") {
		t.Fatal("diagnostic must identify environment/service/key, never value")
	}
}

func TestLegacyConflictAndWrongServiceAreRefused(t *testing.T) {
	for _, env := range []map[string]string{
		{"TOKEVO_GATEWAY_HTTP_PORT": "8080", "HTTP_PORT": "8090"},
		{"TOKEVO_AUTH_JWT_SIGNING_SECRET": "private-token"},
		{"TOKEVO_GATEWAY_HTP_PORT": "8080"},
		{"PROD_GATEWAY_HTTP_PORT": "8080"},
		{"DB_POSTGRESQL_WRITE_DSN": "private-dsn"},
	} {
		out, _, err := Resolve("gateway", env)
		if err == nil || out != nil {
			t.Fatal("unsafe input accepted")
		}
		if strings.Contains(err.Error(), "private-token") || strings.Contains(err.Error(), "private-dsn") {
			t.Fatal("secret in diagnostic")
		}
	}
	_, warnings, err := Resolve("gateway", map[string]string{"HTTP_PORT": "8080"})
	if err != nil || len(warnings) != 1 {
		t.Fatal("legacy alias must warn and remain compatible")
	}
}

func TestCoreRejectsSharedSecretsAndRequiresImpersonationCredential(t *testing.T) {
	base := map[string]string{"TOKEVO_CORE_DB_DSN": "test-dsn"}
	if _, _, err := Resolve("core", base); err != nil {
		t.Fatal(err)
	}
	base["TOKEVO_CORE_ADMIN_IMPERSONATION_ENABLED"] = "true"
	if _, _, err := Resolve("core", base); err == nil {
		t.Fatal("impersonation must not silently use a fallback signing key")
	}
	base["TOKEVO_CORE_IMPERSONATION_SIGNING_SECRET"] = strings.Repeat("x", 32)
	if _, _, err := Resolve("core", base); err != nil {
		t.Fatal(err)
	}
	base["JWT_SIGNING_SECRET"] = "shared-secret"
	if _, _, err := Resolve("core", base); err == nil {
		t.Fatal("shared legacy signing secret accepted")
	}
}

func TestProductionAndEnvironmentConflicts(t *testing.T) {
	_, _, err := Resolve("gateway", map[string]string{"TOKEVO_ENVIRONMENT": "prod"})
	if err == nil {
		t.Fatal("production gateway accepted ephemeral signing")
	}
	_, _, err = Resolve("gateway", map[string]string{"TOKEVO_ENVIRONMENT": "stag", "ENVIRONMENT": "production"})
	if err == nil {
		t.Fatal("conflicting environment identity accepted")
	}
}

func TestNonFiniteFeatureTuningIsRejected(t *testing.T) {
	for _, value := range []string{"NaN", "nan", "+Inf", "-Infinity"} {
		_, _, err := Resolve("core", map[string]string{
			"TOKEVO_CORE_DB_DSN":                          "test-dsn",
			"TOKEVO_CORE_CLAUDE_POOL_UTILIZATION_CEILING": value,
		})
		if err == nil {
			t.Fatal("non-finite feature tuning accepted")
		}
	}
}

func TestCatalogNamesAreUniqueAndServiceScoped(t *testing.T) {
	seen := map[string]bool{}
	for _, e := range ReadCatalog().Entries {
		key := e.Service + "/" + e.Runtime
		if seen[key] {
			t.Errorf("ambiguous mapping %s", key)
		}
		seen[key] = true
		if e.Runtime != "TOKEVO_ENVIRONMENT" && !strings.HasPrefix(e.Runtime, "TOKEVO_"+strings.ToUpper(e.Service)+"_") {
			t.Errorf("unscoped runtime name %s", e.Runtime)
		}
		if e.Sensitive && e.Default != nil {
			t.Errorf("secret default in generated catalog: %s", e.Runtime)
		}
	}
}

// prodCoreBase is the minimum a production core has to supply. Every field is a
// production check in its own right (32-char non-default secrets, an explicit
// JWKS URL), so a test that wants to assert ONE thing has to satisfy the rest.
func prodCoreBase() map[string]string {
	return map[string]string{
		"TOKEVO_ENVIRONMENT":                "prod",
		"TOKEVO_CORE_DB_DSN":                "postgres://u:p@db:5432/tokevo?sslmode=require",
		"TOKEVO_CORE_MODEL_PROVIDER_SECRET": "a-real-production-model-provider-key",
		"TOKEVO_CORE_AUTH_SERVICE_TOKEN":    "a-real-production-auth-service-token",
		"TOKEVO_CORE_DELEGATION_JWKS_URL":   "http://tokevo-gateway:80/.well-known/tokevo-authz-jwks.json",
	}
}

func TestProductionCoreResolves(t *testing.T) {
	if _, _, err := Resolve("core", prodCoreBase()); err != nil {
		t.Fatalf("production core rejected with a strict checker wired: %v", err)
	}
}

// A value that is neither on nor off is refused, not quietly read as off.
func TestAmbiguousPermissiveRevocationIsRefused(t *testing.T) {
	for _, v := range []string{"yes", "on", "maybe"} {
		billing := map[string]string{
			"TOKEVO_ENVIRONMENT":                      "prod",
			"TOKEVO_BILLING_DB_DSN":                   "postgres://u:p@db:5432/tokevo?sslmode=require",
			"TOKEVO_DELEGATION_PERMISSIVE_REVOCATION": v,
		}
		if _, _, err := Resolve("billing", billing); err == nil {
			t.Fatalf("billing accepted an unparseable permissive value %q", v)
		}
	}
}

// "TRUE" once slipped through a comparison against "", "0" and "false".
func TestProductionBillingRejectsPermissiveRevocation(t *testing.T) {
	for _, v := range []string{"1", "true", "TRUE", "t"} {
		env := map[string]string{
			"TOKEVO_ENVIRONMENT":                      "prod",
			"TOKEVO_BILLING_DB_DSN":                   "postgres://u:p@db:5432/tokevo?sslmode=require",
			"TOKEVO_DELEGATION_PERMISSIVE_REVOCATION": v,
		}
		if _, _, err := Resolve("billing", env); err == nil {
			t.Fatalf("production billing accepted permissive revocation %q", v)
		}
	}
}

// The default payment provider is the payments switch. Production loads its
// secret item whole, so a staged provider key on its own must not demand the
// live band; naming a provider does.
func TestProductionBillingBandFollowsDefaultProvider(t *testing.T) {
	env := map[string]string{
		"TOKEVO_ENVIRONMENT":               "prod",
		"TOKEVO_BILLING_DB_DSN":            "postgres://u:p@db:5432/tokevo?sslmode=require",
		"TOKEVO_BILLING_DEPLOYMENT_BAND":   "test",
		"TOKEVO_BILLING_STRIPE_SECRET_KEY": "sk_live_staged",
		"TOKEVO_BILLING_AIRWALLEX_API_KEY": "staged",
	}
	if _, _, err := Resolve("billing", env); err != nil {
		t.Fatalf("payments-off production billing refused a staged key: %v", err)
	}
	env["TOKEVO_BILLING_DEFAULT_PAYMENT_PROVIDER"] = "stripe"
	if _, _, err := Resolve("billing", env); err == nil || !strings.Contains(err.Error(), "PROD_BILLING_DEPLOYMENT_BAND") {
		t.Fatalf("a named provider on the test band must be refused, got %v", err)
	}
	env["TOKEVO_BILLING_DEPLOYMENT_BAND"] = "live"
	if _, _, err := Resolve("billing", env); err != nil {
		t.Fatalf("a named provider on the live band must resolve: %v", err)
	}
}
