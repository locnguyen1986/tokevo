//go:build unix

package launcher

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func finishQuickly(t *testing.T, name string, f func() error) error {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- f() }()
	select {
	case err := <-done:
		return err
	case <-time.After(5 * time.Second):
		t.Fatalf("%s blocked on a FIFO", name)
		return nil
	}
}

func TestSecretFilesMustBeRegularFiles(t *testing.T) {
	data := t.TempDir()
	path := filepath.Join(data, "secrets", "lite.env")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := finishQuickly(t, "LoadSecrets", func() error { _, err := loadSecretsFresh(path, env(nil)); return err }); err == nil || !strings.Contains(err.Error(), "regular file") {
		t.Fatalf("startup with a FIFO lite.env: %v", err)
	}
	if err := finishQuickly(t, "ReadSecrets", func() error { _, err := ReadSecrets(path, env(nil)); return err }); err == nil || !strings.Contains(err.Error(), "regular file") {
		t.Fatalf("user command with a FIFO lite.env: %v", err)
	}

	data2 := t.TempDir()
	path2 := filepath.Join(data2, "secrets", "lite.env")
	if err := os.MkdirAll(filepath.Dir(path2), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(path2+".lock", 0o600); err != nil {
		t.Fatal(err)
	}
	if err := finishQuickly(t, "LoadSecrets", func() error { _, err := loadSecretsFresh(path2, env(nil)); return err }); err == nil || !strings.Contains(err.Error(), "regular file") {
		t.Fatalf("FIFO lock file: %v", err)
	}

	data3 := t.TempDir()
	path3 := filepath.Join(data3, "secrets", "lite.env")
	if err := os.MkdirAll(path3, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadSecrets(path3, env(nil)); err == nil {
		t.Fatal("a directory was read as lite.env")
	}
}
