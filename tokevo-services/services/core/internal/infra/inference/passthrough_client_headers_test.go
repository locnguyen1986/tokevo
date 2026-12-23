package inference

import (
	"net/http"
	"testing"
)

// Tokevo client labels (launch id, tags, capture choice) are core's inputs and
// never reach the provider; ordinary custom headers still do.
func TestCopyForwardableHeadersDropsTokevoClientLabels(t *testing.T) {
	src := http.Header{}
	src.Set("X-Tokevo-Launch-Id", "lch_1")
	src.Add("X-Tokevo-Tag", "exp-42")
	src.Set("Tokevo-Tag", "alias")
	src.Set("X-Tokevo-Capture", "off")
	src.Set("Anthropic-Beta", "tools-2024")
	dst := http.Header{}
	copyForwardableHeaders(src, dst)
	for _, h := range []string{"X-Tokevo-Launch-Id", "X-Tokevo-Tag", "Tokevo-Tag", "X-Tokevo-Capture"} {
		if dst.Get(h) != "" {
			t.Fatalf("%s forwarded upstream: %q", h, dst.Get(h))
		}
	}
	if dst.Get("Anthropic-Beta") != "tools-2024" {
		t.Fatalf("ordinary header dropped: %v", dst)
	}
}

// What a gateway or proxy adds about the caller's network stays here; what a
// coding tool sends to its provider does not change.
func TestCopyForwardableHeadersDropsNetworkHeaders(t *testing.T) {
	src := http.Header{}
	for _, h := range []string{"X-Forwarded-For", "X-Forwarded-Proto", "X-Real-Ip", "Forwarded", "Cf-Connecting-Ip", "Cf-Ray", "True-Client-Ip", "Via"} {
		src.Set(h, "203.0.113.7")
	}
	kept := []string{"Anthropic-Beta", "Anthropic-Version", "User-Agent", "X-App", "X-Stainless-Lang", "Openai-Beta", "Session_id", "X-Client-Request-Id", "Accept"}
	for _, h := range kept {
		src.Set(h, "kept")
	}
	dst := http.Header{}
	copyForwardableHeaders(src, dst)
	for name := range dst {
		if dst.Get(name) != "kept" {
			t.Errorf("%s reaches the provider", name)
		}
	}
	for _, h := range kept {
		if dst.Get(h) != "kept" {
			t.Errorf("%s is dropped", h)
		}
	}
}
