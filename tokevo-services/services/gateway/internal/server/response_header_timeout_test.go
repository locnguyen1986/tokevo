package server

import (
	"testing"
	"time"
)

func TestResponseHeaderTimeout(t *testing.T) {
	cases := []struct {
		name  string
		value string
		want  time.Duration
	}{
		{"default", "", 5 * time.Minute},
		{"explicit", "90s", 90 * time.Second},
		{"minutes", "10m", 10 * time.Minute},
		{"garbage falls back", "soon", 5 * time.Minute},
		{"non-positive falls back", "-1s", 5 * time.Minute},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("GATEWAY_RESPONSE_HEADER_TIMEOUT", tc.value)
			if got := responseHeaderTimeout(); got != tc.want {
				t.Fatalf("responseHeaderTimeout() = %v, want %v", got, tc.want)
			}
		})
	}
}
