//go:build windows

package capturestore

import "os"

var (
	syncRootDir = func(*LocalStore, string) error { return nil }
	syncAbsDir  = func(string) error { return nil }
)

func sameDevice(a, b os.FileInfo) bool { return true }

func lockFile(*os.File) error { return nil }

func syncClose(f *os.File) error {
	serr := f.Sync()
	if cerr := f.Close(); serr == nil {
		serr = cerr
	}
	return serr
}

const openReadFlags = os.O_RDONLY
