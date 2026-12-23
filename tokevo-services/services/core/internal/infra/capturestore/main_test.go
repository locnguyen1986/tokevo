package capturestore

import (
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	allowPathBasedStore = true
	os.Exit(m.Run())
}
