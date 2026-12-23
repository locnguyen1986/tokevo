package config

import "testing"

func TestSharedReturnsSameInstance(t *testing.T) {
	t.Setenv("DB_POSTGRESQL_WRITE_DSN", "postgres://test:test@localhost:5432/test")

	a, err := Shared()
	if err != nil {
		t.Fatalf("Shared() error: %v", err)
	}
	b, err := Shared()
	if err != nil {
		t.Fatalf("Shared() second call error: %v", err)
	}
	if a != b {
		t.Fatal("Shared() returned different instances across calls")
	}
	if got := GetGlobal(); got != a {
		t.Fatal("GetGlobal() diverged from Shared() — globalConfig must point at the shared instance")
	}
}
