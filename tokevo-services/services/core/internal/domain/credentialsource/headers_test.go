package credentialsource

import (
	"errors"
	"fmt"
	"net/http"
	"testing"
)

func TestNormalizeUpstreamHeadersCanonicalizesAndTrims(t *testing.T) {
	got, err := NormalizeUpstreamHeaders(map[string]string{
		" anthropic-workspace-id ": "  wrkspc_123 ",
		"anthropic-beta":           "tools-2024-04-04",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got["Anthropic-Workspace-Id"] != "wrkspc_123" || got["Anthropic-Beta"] != "tools-2024-04-04" || len(got) != 2 {
		t.Fatalf("normalized: %v", got)
	}
	if empty, err := NormalizeUpstreamHeaders(map[string]string{}); err != nil || empty != nil {
		t.Fatalf("an empty set is nil: %v %v", empty, err)
	}
}

func TestNormalizeUpstreamHeadersRefuses(t *testing.T) {
	tooMany := map[string]string{}
	for i := 0; i <= MaxUpstreamHeaders; i++ {
		tooMany[fmt.Sprintf("X-Custom-%d", i)] = "v"
	}
	cases := map[string]map[string]string{
		"auth header":          {"authorization": "Bearer x"},
		"anthropic key header": {"x-api-key": "sk-ant"},
		"azure key header":     {"api-key": "k"},
		"google key header":    {"x-goog-api-key": "k"},
		"framing header":       {"Content-Length": "1"},
		"hop-by-hop header":    {"Connection": "close"},
		"host":                 {"Host": "evil.example"},
		"tokevo family":        {"X-Tokevo-Tag": "a"},
		"principal family":     {"X-Principal-Id": "1"},
		"blank value":          {"Anthropic-Workspace-Id": "   "},
		"blank name":           {"  ": "v"},
		"bad name":             {"bad name": "v"},
		"header injection":     {"X-Custom": "a\r\nAuthorization: Bearer x"},
		"non-ascii value":      {"X-Custom": "café"},
		"duplicate by case":    {"x-custom": "a", "X-Custom": "b"},
		"too many":             tooMany,
	}
	for name, in := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := NormalizeUpstreamHeaders(in)
			var he *UpstreamHeaderError
			if !errors.As(err, &he) {
				t.Fatalf("want an UpstreamHeaderError, got %v", err)
			}
		})
	}
}

func TestApplyUpstreamHeadersReplacesTheCallersValue(t *testing.T) {
	h := http.Header{}
	h.Set("Anthropic-Workspace-Id", "caller-chosen")
	h.Set("Authorization", "Bearer platform")
	ApplyUpstreamHeaders(h, map[string]string{
		"Anthropic-Workspace-Id": "wrkspc_owner",
		"Authorization":          "Bearer smuggled", // never valid, never written
	})
	if got := h.Values("Anthropic-Workspace-Id"); len(got) != 1 || got[0] != "wrkspc_owner" {
		t.Fatalf("the owner's value must replace the caller's: %v", got)
	}
	if h.Get("Authorization") != "Bearer platform" {
		t.Fatalf("a reserved name must never be written: %q", h.Get("Authorization"))
	}
}

func TestProviderKeyWithHeadersDoesNotAliasTheRow(t *testing.T) {
	row := map[string]string{"Anthropic-Workspace-Id": "wrkspc_1"}
	c := ProviderKeyWithHeaders("sk", row)
	c.Headers["Anthropic-Workspace-Id"] = "changed"
	if row["Anthropic-Workspace-Id"] != "wrkspc_1" {
		t.Fatal("a request-scoped credential must not alias the provider row's map")
	}
	if ProviderKey("sk").Headers != nil {
		t.Fatal("a bare provider key carries no headers")
	}
}
