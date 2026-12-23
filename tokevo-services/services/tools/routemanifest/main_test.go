package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestScanFindsDirectRegistrationsInCoreAndGateway(t *testing.T) {
	root := t.TempDir()
	write := func(path, body string) {
		t.Helper()
		path = filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("core/internal/a.go", "package a\nfunc f() { r.POST(\"/v1/x\", h) }\n")
	write("core/internal/a_test.go", "package a\nfunc g() { r.GET(\"/v1/test\", h) }\n")
	write("gateway/internal/server/server.go", `package server
func f() {
	router.GET("/healthcheck", h)
	router.GET("/.well-known/tokevo-authz-jwks.json", h)
	router.POST("/healthcheck", h)
	router.GET("/v1/new", h)
}
`)
	write("gateway/internal/server/other.go", "package server\nfunc g() { router.GET(\"/healthcheck\", h) }\n")
	got, err := scan(root)
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, f := range got {
		lines = append(lines, f.File+" "+f.Method+" "+f.Route)
	}
	want := []string{
		"core/internal/a.go POST /v1/x",
		"gateway/internal/server/other.go GET /healthcheck",
		"gateway/internal/server/server.go POST /healthcheck",
		"gateway/internal/server/server.go GET /v1/new",
	}
	if len(lines) != len(want) {
		t.Fatalf("got %q, want %q", lines, want)
	}
	for i := range want {
		if lines[i] != want[i] {
			t.Fatalf("got %q, want %q", lines, want)
		}
	}
}
