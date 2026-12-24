package credentialsource

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
)

const (
	MaxUpstreamHeaders          = 16
	MaxUpstreamHeaderNameLength = 128
	MaxUpstreamHeaderValueLen   = 1024
)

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

var reservedUpstreamHeaderPrefixes = []string{"X-Tokevo-", "X-Principal-", "X-User-", "X-Auth-"}

type UpstreamHeaderError struct{ Reason string }

func (e *UpstreamHeaderError) Error() string { return e.Reason }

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

func ApplyUpstreamHeaders(h http.Header, headers map[string]string) {
	for name, value := range headers {
		if IsReservedUpstreamHeader(name) {
			continue
		}
		h.Set(name, value)
	}
}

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
