package httpapi

import (
	"testing"

	"tokevo/contract"
)

func TestAdminEmailAllowsScope(t *testing.T) {
	cases := map[contract.ScopeKind]bool{
		contract.ScopePlatform: true,
		contract.ScopeNone:     true,
		contract.ScopeOrg:      false,
		contract.ScopeTeam:     false,
		contract.ScopeKind(""): false,
	}
	for kind, want := range cases {
		if got := adminEmailAllowsScope(kind); got != want {
			t.Fatalf("adminEmailAllowsScope(%q) = %v, want %v", kind, got, want)
		}
	}
}
