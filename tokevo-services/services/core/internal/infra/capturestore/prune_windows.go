//go:build windows

package capturestore

const pruneSupported = false

func (s *LocalStore) removeEmptyDir(string) bool { return false }
