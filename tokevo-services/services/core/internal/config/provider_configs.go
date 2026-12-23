package config

import (
	"net/url"
	"strings"
)

// ProviderBootstrapEntry describes a provider that should be bootstrapped on startup.
type ProviderBootstrapEntry struct {
	Name                string
	Vendor              string
	Category            string // "llm" or "image"; defaults to "llm"
	BaseURL             string
	Endpoints           []EndpointConfig
	APIKey              string
	Active              bool
	Metadata            map[string]string
	AutoEnableNewModels bool
	SyncModels          bool
}

// EndpointConfig describes a single endpoint for a provider.
type EndpointConfig struct {
	URL      string `yaml:"url"`
	Weight   int    `yaml:"weight"`
	Priority int    `yaml:"priority"`
}

// remoteProviderEntry is the provider REMOTE_LLM_ENABLED, REMOTE_LLM_PROVIDER_URL
// and REMOTE_API_KEY describe. Nil unless it is enabled and has a usable URL.
func (c *Config) remoteProviderEntry() *ProviderBootstrapEntry {
	if !c.RemoteLLMEnabled {
		return nil
	}
	parsed, err := url.Parse(strings.TrimSpace(c.RemoteLLMProviderURL))
	if err != nil || parsed.Host == "" {
		return nil
	}
	normalizedURL := strings.TrimSuffix(parsed.String(), "/")

	return &ProviderBootstrapEntry{
		Name:     "Remote LLM Provider",
		Vendor:   "custom",
		Category: "llm",
		BaseURL:  normalizedURL,
		Endpoints: []EndpointConfig{
			{URL: normalizedURL, Weight: 1},
		},
		APIKey: strings.TrimSpace(c.RemoteAPIKey),
		Active: true,
		Metadata: map[string]string{
			"environment":            "remote",
			"auto_enable_new_models": "false",
			"tool_support":           "true",
			"image_input":            `{"supported":true,"url":true,"base64":true}`,
			"file_attachment":        `{"supported":true,"url":true,"base64":true,"file_upload":true}`,
		},
		AutoEnableNewModels: false,
		SyncModels:          true,
	}
}
