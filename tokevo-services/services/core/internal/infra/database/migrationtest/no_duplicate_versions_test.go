package migrationtest

import (
	"regexp"
	"testing"

	"tokevo/core/migrations"
)

func TestNoDuplicateMigrationVersions(t *testing.T) {
	entries, err := migrations.FS.ReadDir(".")
	if err != nil {
		t.Fatalf("read the migrations directory: %v", err)
	}
	version := regexp.MustCompile(`^(\d+)_`)
	claimed := map[string]string{}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		m := version.FindStringSubmatch(e.Name())
		if m == nil {
			continue
		}
		if !regexpUp.MatchString(e.Name()) {
			continue
		}
		if first, dup := claimed[m[1]]; dup {
			t.Errorf("migration version %s is claimed twice: %q and %q.\n"+
				"golang-migrate's iofs driver refuses a duplicate at driver init, which "+
				"AutoMigrate performs on every boot — core cannot start against any "+
				"database until one of these is renumbered to a free slot.",
				m[1], first, e.Name())
			continue
		}
		claimed[m[1]] = e.Name()
	}
}

var regexpUp = regexp.MustCompile(`\.up\.sql$`)
