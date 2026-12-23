package config

import "testing"

func TestDefaultModelProviderSecretMatchesTheEnvDefault(t *testing.T) {
	cfg, err := loadWithBilling(t, nil)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.ModelProviderSecret != DefaultModelProviderSecret {
		t.Fatalf("MODEL_PROVIDER_SECRET default = %q, DefaultModelProviderSecret = %q", cfg.ModelProviderSecret, DefaultModelProviderSecret)
	}
}
