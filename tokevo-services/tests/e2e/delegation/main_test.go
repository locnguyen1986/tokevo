package delegation_test

import (
	"os"
	"testing"

	"github.com/locnguyen1986/tokevo/tests/e2e/internal/testclient"
)

func TestMain(m *testing.M) { os.Exit(testclient.RunSuite(m)) }
