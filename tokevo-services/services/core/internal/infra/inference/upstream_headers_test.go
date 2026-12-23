package inference

import (
	"net/http"
	"testing"

	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/routing/credentialsource"
)

// A credential's configured headers go out with it and replace a caller's value
// of the same name; a configured Anthropic-Version replaces the default.
func TestApplyProviderAuth_SendsTheCredentialsUpstreamHeaders(t *testing.T) {
	anthropic := &domainmodel.Provider{Kind: domainmodel.ProviderAnthropic,
		UpstreamHeaders: map[string]string{"Anthropic-Workspace-Id": "wrkspc_platform"}}

	// The caller asks for a workspace of the platform's key: the row decides.
	h := http.Header{"Anthropic-Workspace-Id": {"wrkspc_caller"}}
	applyProviderAuth(h, anthropic, credentialsource.ProviderKeyWithHeaders("sk-ant-api03-key", anthropic.UpstreamHeaders))
	if got := h.Values("Anthropic-Workspace-Id"); len(got) != 1 || got[0] != "wrkspc_platform" {
		t.Fatalf("the provider's header must replace the caller's: %v", got)
	}
	if h.Get("X-API-Key") != "sk-ant-api03-key" || h.Get("Anthropic-Version") != "2023-06-01" {
		t.Fatalf("auth must be unchanged: %v", h)
	}

	h = http.Header{}
	applyProviderAuth(h, anthropic, credentialsource.ProviderKeyWithHeaders("k", map[string]string{"Anthropic-Version": "2024-10-22"}))
	if h.Get("Anthropic-Version") != "2024-10-22" {
		t.Fatalf("a configured Anthropic-Version replaces the default: %v", h)
	}
}

// The provider row's headers belong to its key: a pooled account or an
// organization's key never carries them, whatever the provider says.
func TestApplyProviderAuth_ProviderHeadersNeverRideAnotherCredential(t *testing.T) {
	anthropic := &domainmodel.Provider{Kind: domainmodel.ProviderAnthropic,
		UpstreamHeaders: map[string]string{"Anthropic-Workspace-Id": "wrkspc_platform"}}

	h := http.Header{}
	applyProviderAuth(h, anthropic, &credentialsource.Credential{Secret: "sk-ant-oat01-tok", Scheme: credentialsource.SchemeBearer, Source: credentialsource.SourcePool})
	if h.Get("Anthropic-Workspace-Id") != "" {
		t.Fatalf("a pooled credential must not carry the provider's workspace: %v", h)
	}

	h = http.Header{}
	id := int64(7)
	applyProviderAuth(h, anthropic, &credentialsource.Credential{Secret: "sk-org", Scheme: credentialsource.SchemeAPIKey,
		Source: credentialsource.SourceOrgKey, OrgCredentialID: &id, Headers: map[string]string{"Anthropic-Workspace-Id": "wrkspc_org"}})
	if h.Get("Anthropic-Workspace-Id") != "wrkspc_org" || h.Get("X-API-Key") != "sk-org" {
		t.Fatalf("an org key carries its own headers only: %v", h)
	}
}

func TestCreateRestyClientWithKey_SendsUpstreamHeaders(t *testing.T) {
	ip := NewInferenceProvider(nil)
	provider := &domainmodel.Provider{PublicID: "p1", DisplayName: "Anthropic", Kind: domainmodel.ProviderAnthropic,
		BaseURL: "https://api.anthropic.com/v1", UpstreamHeaders: map[string]string{"Anthropic-Workspace-Id": "wrkspc_platform"}}

	client, _, err := ip.createRestyClientWithKey(t.Context(), provider,
		credentialsource.ProviderKeyWithHeaders("sk-ant-api03-k", map[string]string{"Anthropic-Workspace-Id": "wrkspc_platform", "Anthropic-Version": "2024-10-22"}))
	if err != nil {
		t.Fatal(err)
	}
	if client.Header().Get("Anthropic-Workspace-Id") != "wrkspc_platform" || client.Header().Get("Anthropic-Version") != "2024-10-22" {
		t.Fatalf("model listing and non-passthrough calls must send the headers: %v", client.Header())
	}
	if client.Header().Get("X-API-Key") != "sk-ant-api03-k" {
		t.Fatalf("auth lost: %v", client.Header())
	}

	client, _, err = ip.createRestyClientWithKey(t.Context(), provider, &credentialsource.Credential{Secret: "tok", Scheme: credentialsource.SchemeBearer, Source: credentialsource.SourcePool})
	if err != nil {
		t.Fatal(err)
	}
	if client.Header().Get("Anthropic-Workspace-Id") != "" {
		t.Fatalf("a pooled credential must not carry the provider's headers: %v", client.Header())
	}
}
