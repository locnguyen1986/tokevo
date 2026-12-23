package migrationtest

import (
	"regexp"
	"sort"
	"strconv"
	"testing"

	"tokevo/core/migrations"
)

var retiredVersions = map[uint]string{}

var reservedVersions = map[uint]string{}

func TestNoUnclaimedVersionGaps(t *testing.T) {
	entries, err := migrations.FS.ReadDir(".")
	if err != nil {
		t.Fatalf("read the migrations directory: %v", err)
	}

	versionRE := regexp.MustCompile(`^(\d+)_`)
	present := map[uint]string{}
	for _, e := range entries {
		if e.IsDir() || !regexpUp.MatchString(e.Name()) {
			continue
		}
		m := versionRE.FindStringSubmatch(e.Name())
		if m == nil {
			continue
		}
		parsed, convErr := strconv.ParseUint(m[1], 10, 64)
		if convErr != nil {
			t.Fatalf("migration %q has an unparseable version prefix: %v", e.Name(), convErr)
		}
		present[uint(parsed)] = e.Name()
	}
	if len(present) == 0 {
		t.Fatal("no migrations found; the embed pattern is broken")
	}

	all := make([]uint, 0, len(present))
	for v := range present {
		all = append(all, v)
	}
	sort.Slice(all, func(i, j int) bool { return all[i] < all[j] })
	lowest, highest := all[0], all[len(all)-1]

	for v, why := range retiredVersions {
		if name, taken := present[v]; taken {
			t.Errorf("migration version %06d is retired but %q claims it.\n"+
				"Retired because: %s.\n"+
				"Renumber to the next free version above %06d - a retired number may still "+
				"be the recorded version of a live database, where this migration would "+
				"never run.", v, name, why, highest)
		}
	}

	for v := lowest; v <= highest; v++ {
		if _, taken := present[v]; taken {
			continue
		}
		if _, retired := retiredVersions[v]; retired {
			continue
		}
		if _, reserved := reservedVersions[v]; reserved {
			continue
		}
		t.Errorf("migration version %06d is missing and is not listed in retiredVersions.\n"+
			"An undeclared gap is a trap: it looks like a free slot, but if any database "+
			"has a recorded version at or above it, a migration placed here never runs "+
			"there. If this number was vacated, add it to retiredVersions with the reason. "+
			"If a file was deleted by accident, restore it.", v)
	}
}
