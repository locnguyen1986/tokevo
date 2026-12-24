package config

import "sync/atomic"

var (
	pristinePtr atomic.Pointer[Config]
	runtimePtr  atomic.Pointer[Config]
)

func (c *Config) Clone() *Config {
	if c == nil {
		return nil
	}
	out := *c
	if c.MCPAllowedOrigins != nil {
		out.MCPAllowedOrigins = append([]string(nil), c.MCPAllowedOrigins...)
	}
	if c.OAuthRedirectURIsExtra != nil {
		out.OAuthRedirectURIsExtra = append([]string(nil), c.OAuthRedirectURIsExtra...)
	}
	if c.LoginMethods != nil {
		out.LoginMethods = append([]string(nil), c.LoginMethods...)
	}
	if c.ClaudePoolAllowedHosts != nil {
		out.ClaudePoolAllowedHosts = append([]string(nil), c.ClaudePoolAllowedHosts...)
	}
	if c.InferenceDialectRefusals != nil {
		out.InferenceDialectRefusals = append([]string(nil), c.InferenceDialectRefusals...)
	}
	if c.GitHubBindings != nil {
		m := make(map[int64]int64, len(c.GitHubBindings))
		for k, v := range c.GitHubBindings {
			m[k] = v
		}
		out.GitHubBindings = m
	}
	if c.providerEntry != nil {
		pe := *c.providerEntry
		if pe.Endpoints != nil {
			pe.Endpoints = append([]EndpointConfig(nil), pe.Endpoints...)
		}
		if pe.Metadata != nil {
			m := make(map[string]string, len(pe.Metadata))
			for k, v := range pe.Metadata {
				m[k] = v
			}
			pe.Metadata = m
		}
		out.providerEntry = &pe
	}
	return &out
}

func CapturePristine(cfg *Config) {
	if cfg != nil {
		pristinePtr.Store(cfg.Clone())
	}
}

func Pristine() *Config {
	if p := pristinePtr.Load(); p != nil {
		return p.Clone()
	}
	return GetGlobal().Clone()
}

func PublishRuntime(cfg *Config) {
	if cfg != nil {
		runtimePtr.Store(cfg)
	}
}

func Runtime() *Config {
	if c := runtimePtr.Load(); c != nil {
		return c
	}
	return GetGlobal()
}
