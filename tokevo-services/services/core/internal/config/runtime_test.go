package config

import (
	"reflect"
	"sync"
	"testing"
	"time"
)

func TestCloneDoesNotAliasReferenceFields(t *testing.T) {
	orig := &Config{
		MCPAllowedOrigins:      []string{"https://app.example.test"},
		OAuthRedirectURIsExtra: []string{"https://a.example"},
		LoginMethods:           []string{"password"},
		ClaudePoolAllowedHosts: []string{"api.anthropic.com"},
		GitHubBindings:         map[int64]int64{1: 2},
		providerEntry: &ProviderBootstrapEntry{
			Name:      "remote",
			Endpoints: []EndpointConfig{{URL: "https://p.example", Weight: 1}},
			Metadata:  map[string]string{"k": "v"},
		},
	}

	clone := orig.Clone()
	clone.MCPAllowedOrigins[0] = "https://other.example.test"
	if orig.MCPAllowedOrigins[0] != "https://app.example.test" {
		t.Fatal("Clone aliased MCPAllowedOrigins")
	}

	clone.OAuthRedirectURIsExtra[0] = "mutated"
	clone.LoginMethods[0] = "mutated"
	clone.ClaudePoolAllowedHosts[0] = "mutated"
	clone.providerEntry.Name = "mutated"
	clone.providerEntry.Endpoints[0].URL = "mutated"
	clone.providerEntry.Metadata["k"] = "mutated"
	clone.GitHubBindings[1] = 99

	if orig.OAuthRedirectURIsExtra[0] != "https://a.example" {
		t.Fatal("Clone aliased OAuthRedirectURIsExtra")
	}
	if orig.LoginMethods[0] != "password" {
		t.Fatal("Clone aliased LoginMethods")
	}
	if orig.ClaudePoolAllowedHosts[0] != "api.anthropic.com" {
		t.Fatal("Clone aliased ClaudePoolAllowedHosts")
	}
	if orig.providerEntry.Name != "remote" {
		t.Fatal("Clone aliased providerEntry")
	}
	if orig.providerEntry.Endpoints[0].URL != "https://p.example" {
		t.Fatal("Clone aliased providerEntry.Endpoints")
	}
	if orig.providerEntry.Metadata["k"] != "v" {
		t.Fatal("Clone aliased providerEntry.Metadata")
	}
	if orig.GitHubBindings[1] != 2 {
		t.Fatal("Clone aliased GitHubBindings")
	}
}

func TestCloneNilReceiver(t *testing.T) {
	var c *Config
	if c.Clone() != nil {
		t.Fatal("Clone of nil must be nil")
	}
}

func TestCloneCoversReferenceFields(t *testing.T) {
	handled := map[string]bool{
		"MCPAllowedOrigins":        true,
		"OAuthRedirectURIsExtra":   true,
		"LoginMethods":             true,
		"ClaudePoolAllowedHosts":   true,
		"InferenceDialectRefusals": true,
		"GitHubBindings":           true,
		"providerEntry":            true,
	}
	timeType := reflect.TypeOf(time.Time{})

	tp := reflect.TypeOf(Config{})
	for i := 0; i < tp.NumField(); i++ {
		f := tp.Field(i)
		if f.Type == timeType {
			continue
		}
		switch f.Type.Kind() {
		case reflect.Slice, reflect.Map, reflect.Pointer, reflect.Chan, reflect.Func, reflect.Interface:
			if !handled[f.Name] {
				t.Errorf("Config.%s is reference-typed (%s) but not handled by Clone; deep-copy it in Clone and add it to this allowlist", f.Name, f.Type.Kind())
			}
		default:
		}
	}
}

func TestRuntimePublishAndFallback(t *testing.T) {
	defer runtimePtr.Store(runtimePtr.Load())

	snap := &Config{OAuthFrontendURL: "published"}
	PublishRuntime(snap)
	if got := Runtime(); got != snap {
		t.Fatal("Runtime did not return the published snapshot")
	}

	PublishRuntime(nil)
	if got := Runtime(); got != snap {
		t.Fatal("PublishRuntime(nil) must not clear the snapshot")
	}
}

func TestPristineReturnsPrivateClone(t *testing.T) {
	base := &Config{OAuthFrontendURL: "baseline", OAuthRedirectURIsExtra: []string{"x"}}
	CapturePristine(base)

	a := Pristine()
	b := Pristine()
	if a == b {
		t.Fatal("Pristine must return a fresh clone per call")
	}
	a.OAuthFrontendURL = "mutated"
	a.OAuthRedirectURIsExtra[0] = "mutated"
	if b.OAuthFrontendURL != "baseline" || Pristine().OAuthRedirectURIsExtra[0] != "x" {
		t.Fatal("mutating a Pristine clone leaked into the baseline")
	}

	base.OAuthFrontendURL = "changed-after-capture"
	if Pristine().OAuthFrontendURL != "baseline" {
		t.Fatal("CapturePristine must clone, not retain, its argument")
	}
}

func TestRuntimeConcurrentAccess(t *testing.T) {
	CapturePristine(&Config{ModelSyncIntervalMinutes: 1})
	PublishRuntime(&Config{ModelSyncIntervalMinutes: 1})
	var readers, publishers sync.WaitGroup
	stop := make(chan struct{})

	for w := 0; w < 4; w++ {
		readers.Add(1)
		go func() {
			defer readers.Done()
			for {
				select {
				case <-stop:
					return
				default:
					_ = Runtime().ModelSyncIntervalMinutes
				}
			}
		}()
	}
	for w := 0; w < 2; w++ {
		publishers.Add(1)
		go func(n int) {
			defer publishers.Done()
			for i := 0; i < 500; i++ {
				c := Pristine()
				c.ModelSyncIntervalMinutes = n + i
				PublishRuntime(c)
			}
		}(w)
	}

	publishers.Wait()
	close(stop)
	readers.Wait()
}

func TestClampStreamSetting(t *testing.T) {
	for _, tc := range []struct{ in, want time.Duration }{
		{0, 0},
		{-time.Second, 0},
		{time.Millisecond, MinStreamKeepAliveInterval},
		{15 * time.Second, 15 * time.Second},
		{time.Hour, MaxStreamKeepAliveInterval},
	} {
		if got := ClampStreamSetting(tc.in, MinStreamKeepAliveInterval, MaxStreamKeepAliveInterval); got != tc.want {
			t.Errorf("ClampStreamSetting(%s) = %s, want %s", tc.in, got, tc.want)
		}
	}
}
