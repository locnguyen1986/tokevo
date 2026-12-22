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
