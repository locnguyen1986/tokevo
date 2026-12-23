package config

import "testing"

func TestRemoteProviderIsOffByDefault(t *testing.T) {
	t.Setenv("DB_POSTGRESQL_WRITE_DSN", "postgres://test:test@localhost:5432/test")
	t.Setenv("REMOTE_LLM_PROVIDER_URL", "https://llm.example.test/v1")
	for value, want := range map[string]int{"": 0, "false": 0, "true": 1} {
		t.Setenv("REMOTE_LLM_ENABLED", value)
		cfg, err := Load()
		if err != nil {
			t.Fatal(err)
		}
		if got := len(cfg.ProviderBootstrapEntries()); got != want {
			t.Errorf("REMOTE_LLM_ENABLED=%q registers %d providers, want %d", value, got, want)
		}
	}
}

func TestRemoteProviderEntryAutoEnableOff(t *testing.T) {
	cfg := Config{RemoteLLMEnabled: true, RemoteLLMProviderURL: "https://llm.example.test/v1", RemoteAPIKey: "k"}
	entry := cfg.remoteProviderEntry()
	if entry == nil {
		t.Fatal("expected a bootstrap entry")
	}
	if entry.AutoEnableNewModels {
		t.Error("AutoEnableNewModels must default to false for a new provider")
	}
	if got := entry.Metadata["auto_enable_new_models"]; got != "false" {
		t.Errorf("auto_enable_new_models metadata = %q; want \"false\"", got)
	}
}
