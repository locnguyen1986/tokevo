package credentialsource

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
)

// Upstream headers are extra request headers an administrator configures on a
// credential's owner (a platform provider row, or an organization's own key),
// for an upstream that wants more than the key: Anthropic's
// anthropic-workspace-id, an OpenAI-Organization, a gateway's routing header.
//
// They travel WITH THE CREDENTIAL, never with the provider kind: a platform
// provider's headers go only with that provider's own key, an organization's
// only with its key, and a pooled account's request carries none. So a header
// that names something the key's account owns (a workspace, an organization)
// never reaches the upstream beside another account's key.
//
// They are configuration, not secrets: they are stored in plain text and
// returned to the administrators who can edit them. Anything that
// authenticates belongs in the key, which is why the auth headers are refused.

// Limits on a credential's upstream headers.
const (
	MaxUpstreamHeaders          = 16
	MaxUpstreamHeaderNameLength = 128
	MaxUpstreamHeaderValueLen   = 1024
)

// reservedUpstreamHeaders are names an administrator may not set: the
// credential headers core writes itself, the framing headers the forward owns,
// hop-by-hop headers, and the caller-identity families core strips.
var reservedUpstreamHeaders = map[string]struct{}{
	"Authorization":       {},
	"Proxy-Authorization": {},
	"X-Api-Key":           {},
	"Api-Key":             {},
	"X-Goog-Api-Key":      {},
	"Cookie":              {},
	"Set-Cookie":          {},
	"Host":                {},
	"Content-Length":      {},
	"Content-Type":        {},
	"Content-Encoding":    {},
	"Accept-Encoding":     {},
	"Transfer-Encoding":   {},
	"Connection":          {},
	"Keep-Alive":          {},
	"Proxy-Connection":    {},
	"Proxy-Authenticate":  {},
	"Te":                  {},
	"Trailer":             {},
	"Upgrade":             {},
	"Expect":              {},
	"Forwarded":           {},
	"X-Forwarded-For":     {},
	"X-Forwarded-Host":    {},
	"X-Forwarded-Proto":   {},
	"X-Real-Ip":           {},
}

// reservedUpstreamHeaderPrefixes are families no configured header may enter:
// Tokevo's own request metadata and the gateway → core authorization family.
var reservedUpstreamHeaderPrefixes = []string{"X-Tokevo-", "X-Principal-", "X-User-", "X-Auth-"}

// UpstreamHeaderError is a validation failure, worded for the administrator
// who sent the headers.
type UpstreamHeaderError struct{ Reason string }

func (e *UpstreamHeaderError) Error() string { return e.Reason }

// NormalizeUpstreamHeaders validates a configured header set and returns it
// with canonical names and trimmed values. An empty set (or nil) is nil: no
// extra headers. A blank value is refused rather than dropped, so a typo does
// not silently configure nothing.
func NormalizeUpstreamHeaders(in map[string]string) (map[string]string, error) {
	if len(in) == 0 {
		return nil, nil
	}
	if len(in) > MaxUpstreamHeaders {
		return nil, &UpstreamHeaderError{Reason: fmt.Sprintf("at most %d upstream headers are allowed", MaxUpstreamHeaders)}
	}
	out := make(map[string]string, len(in))
	for _, rawName := range sortedKeys(in) {
		name := strings.TrimSpace(rawName)
		if name == "" {
			return nil, &UpstreamHeaderError{Reason: "upstream header name is required"}
		}
		if len(name) > MaxUpstreamHeaderNameLength {
			return nil, &UpstreamHeaderError{Reason: fmt.Sprintf("upstream header name %q is longer than %d characters", name, MaxUpstreamHeaderNameLength)}
		}
		if !validHeaderName(name) {
			return nil, &UpstreamHeaderError{Reason: fmt.Sprintf("upstream header name %q is not a valid HTTP header name", name)}
		}
		canonical := http.CanonicalHeaderKey(name)
		if IsReservedUpstreamHeader(canonical) {
			return nil, &UpstreamHeaderError{Reason: fmt.Sprintf("upstream header %q is set by Tokevo and cannot be configured", name)}
		}
		if _, dup := out[canonical]; dup {
			return nil, &UpstreamHeaderError{Reason: fmt.Sprintf("upstream header %q is configured twice", name)}
		}
		value := strings.TrimSpace(in[rawName])
		if value == "" {
			return nil, &UpstreamHeaderError{Reason: fmt.Sprintf("upstream header %q needs a value", name)}
		}
		if len(value) > MaxUpstreamHeaderValueLen {
			return nil, &UpstreamHeaderError{Reason: fmt.Sprintf("upstream header %q value is longer than %d characters", name, MaxUpstreamHeaderValueLen)}
		}
		if !validHeaderValue(value) {
			return nil, &UpstreamHeaderError{Reason: fmt.Sprintf("upstream header %q value contains characters a header cannot carry", name)}
		}
		out[canonical] = value
	}
	return out, nil
}

// IsReservedUpstreamHeader reports whether a header name may never be
// configured. The name is compared canonically.
func IsReservedUpstreamHeader(name string) bool {
	canonical := http.CanonicalHeaderKey(strings.TrimSpace(name))
	if _, ok := reservedUpstreamHeaders[canonical]; ok {
		return true
	}
	for _, prefix := range reservedUpstreamHeaderPrefixes {
		if strings.HasPrefix(canonical, prefix) {
			return true
		}
	}
	return false
}

// ApplyUpstreamHeaders sets each configured header on an outgoing request,
// replacing any value the caller sent under the same name: the credential's
// owner decides, for example, which workspace its key bills. A reserved name
// that somehow reached storage is skipped, never written.
func ApplyUpstreamHeaders(h http.Header, headers map[string]string) {
	for name, value := range headers {
		if IsReservedUpstreamHeader(name) {
			continue
		}
		h.Set(name, value)
	}
}

// CloneUpstreamHeaders copies a header set so a request-scoped credential can
// never alias a cached row's map.
func CloneUpstreamHeaders(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// validHeaderName is RFC 9110's token: visible ASCII except separators.
func validHeaderName(name string) bool {
	for i := 0; i < len(name); i++ {
		c := name[i]
		if c <= ' ' || c >= 0x7f {
			return false
		}
		if strings.IndexByte(`"(),/:;<=>?@[\]{}`, c) >= 0 {
			return false
		}
	}
	return true
}

// validHeaderValue refuses control characters (CR and LF above all, which
// would split the request) and non-ASCII bytes.
func validHeaderValue(value string) bool {
	for i := 0; i < len(value); i++ {
		c := value[i]
		if c == '\t' {
			continue
		}
		if c < ' ' || c >= 0x7f {
			return false
		}
	}
	return true
}
