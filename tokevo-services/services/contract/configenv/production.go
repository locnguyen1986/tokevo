package configenv

import (
	"encoding/base64"
	"fmt"
	"strings"
)

func permissive(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "", "0", "false", "no", "off":
		return false
	default:
		return true
	}
}

func validateProduction(service string, env map[string]string) error {
	require := func(key string, min int) error {
		v := strings.TrimSpace(env[key])
		if len(v) < min || strings.Contains(strings.ToLower(v), "dev-local") || strings.Contains(v, "dev-only-model-provider-secret") || strings.Contains(v, "svc_tokevo_auth_service_token_dev") {
			return fmt.Errorf("PROD_%s: %s requires explicit production configuration", strings.ToUpper(service), key)
		}
		return nil
	}
	switch service {
	case "gateway":
		if err := require("AUTHZ_DELEGATION_KEY_ID", 1); err != nil {
			return err
		}
		key, err := base64.StdEncoding.DecodeString(env["AUTHZ_DELEGATION_PRIVATE_KEY"])
		if err != nil || len(key) != 64 {
			return fmt.Errorf("PROD_GATEWAY_DELEGATION_PRIVATE_KEY: a stable Ed25519 private key is required")
		}
	case "auth":
		for _, key := range []string{"JWT_SIGNING_SECRET", "TOKEVO_AUTH_ENCRYPTION_SECRET"} {
			if err := require(key, 32); err != nil {
				return err
			}
		}
		if env["PREVIEW_AUTH_MODE"] == "local" {
			return fmt.Errorf("PROD_AUTH_PREVIEW_AUTH_MODE: local preview login is forbidden")
		}
	case "core":
		for _, key := range []string{"MODEL_PROVIDER_SECRET", "TOKEVO_AUTH_SERVICE_TOKEN"} {
			if err := require(key, 32); err != nil {
				return err
			}
		}
		if err := require("TOKEVO_DELEGATION_JWKS_URL", 1); err != nil {
			return err
		}
	case "billing":
		if permissive(env["TOKEVO_DELEGATION_PERMISSIVE_REVOCATION"]) {
			return fmt.Errorf("PROD_BILLING_DELEGATION_PERMISSIVE_REVOCATION: permissive revocation is forbidden")
		}
		if strings.TrimSpace(env["TOKEVO_BILLING_DEFAULT_PAYMENT_PROVIDER"]) != "" {
			if env["TOKEVO_BILLING_DEPLOYMENT_BAND"] != "live" {
				return fmt.Errorf("PROD_BILLING_DEPLOYMENT_BAND: configured payments require live band")
			}
		}
	}
	return nil
}
