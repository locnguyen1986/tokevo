package server

import (
	"net/http"
	"testing"
)

func TestStripUpstreamCORSHeaders(t *testing.T) {
	resp := &http.Response{Header: http.Header{}}
	resp.Header.Set("Access-Control-Allow-Origin", "*")
	resp.Header.Set("Access-Control-Allow-Methods", "GET, POST")
	resp.Header.Set("Access-Control-Allow-Headers", "Authorization")
	resp.Header.Set("Access-Control-Allow-Credentials", "true")
	resp.Header.Set("Access-Control-Expose-Headers", "X-Request-Id")
	resp.Header.Set("Access-Control-Max-Age", "600")
	resp.Header.Set("X-Request-Id", "abc-123")
	resp.Header.Set("Content-Type", "application/json")

	if err := stripUpstreamHeaders(resp); err != nil {
		t.Fatalf("stripUpstreamHeaders: %v", err)
	}

	gone := []string{
		"Access-Control-Allow-Origin",
		"Access-Control-Allow-Methods",
		"Access-Control-Allow-Headers",
		"Access-Control-Allow-Credentials",
		"Access-Control-Expose-Headers",
		"Access-Control-Max-Age",
	}
	for _, h := range gone {
		if got := resp.Header.Get(h); got != "" {
			t.Errorf("%s should be stripped, still has %q", h, got)
		}
	}

	if got := resp.Header.Get("X-Request-Id"); got != "abc-123" {
		t.Errorf("X-Request-Id should be preserved, got %q", got)
	}
	if got := resp.Header.Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type should be preserved, got %q", got)
	}
}

func TestStripUpstreamCORSHeaders_NilResponse(t *testing.T) {
	if err := stripUpstreamHeaders(nil); err != nil {
		t.Fatalf("expected nil error on nil response, got %v", err)
	}
}

func TestStripUpstreamHeaders_DropsCallerIdentity(t *testing.T) {
	resp := &http.Response{Header: http.Header{}}
	leaked := map[string]string{
		"X-User-Email":                    "member@example.com",
		"X-User-ID":                       "23",
		"X-User-Subject":                  "23",
		"X-User-Username":                 "member",
		"X-Principal-Id":                  "23",
		"X-Auth-Method":                   "apikey",
		"X-Scopes":                        "auth.authenticated",
		"X-Tokevo-Authz-Organization-ID":  "1",
		"X-Tokevo-Authz-Org-ID":           "1",
		"X-Tokevo-Authz-Principal-Email":  "member@example.com",
		"X-Tokevo-Authz-Snapshot-Version": "7",
	}
	for k, v := range leaked {
		resp.Header.Set(k, v)
	}
	resp.Header.Set("X-Request-Id", "abc-123")
	resp.Header.Set("X-Tokevo-Execution-Id", "exec-1")
	resp.Header.Set("Content-Type", "application/json")

	if err := stripUpstreamHeaders(resp); err != nil {
		t.Fatalf("stripUpstreamHeaders: %v", err)
	}
	for k := range leaked {
		if got := resp.Header.Get(k); got != "" {
			t.Errorf("%s must not reach the client, still has %q", k, got)
		}
	}
	for k, want := range map[string]string{
		"X-Request-Id":          "abc-123",
		"X-Tokevo-Execution-Id": "exec-1",
		"Content-Type":          "application/json",
	} {
		if got := resp.Header.Get(k); got != want {
			t.Errorf("%s should be preserved, got %q want %q", k, got, want)
		}
	}
}
