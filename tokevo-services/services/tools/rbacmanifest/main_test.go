package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestScanCountsEveryPermissionHelper(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "core", "internal")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	body := `package a
func f() {
	m.RequirePermission(rbac.PermA)
	m.RequireOrgPermission(rbac.PermA)
	m.RequireScopePermission(kind, "teamId", rbac.PermA)
	middlewares.SnapshotCanAnyOrgPermission(snap, rbac.PermA)
	middlewares.SnapshotCanOrgPermission(snap, 1, rbac.PermA)
	snap.Can(scope, rbac.PermA)
	snap.CanAny(scope, rbac.PermA, rbac.PermA)
}
`
	if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	sites, err := scanCallSites(root, map[string]string{"rbac.PermA": "a.manage"})
	if err != nil {
		t.Fatal(err)
	}
	if len(sites) != 8 {
		t.Fatalf("found %d call sites, want 8: %v", len(sites), sites)
	}
}
