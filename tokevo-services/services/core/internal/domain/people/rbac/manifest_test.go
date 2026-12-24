package rbac

import "testing"

func TestPermissionCallSiteCountsAnnotateCatalog(t *testing.T) {
	perms := []Permission{
		{Name: "org.admin"},
		{Name: "admin.settings.manage"},
		{Name: "admin.example.manage"},
	}

	got := WithPermissionCallSiteCounts(perms)
	if got[0].CallSiteCount == 0 {
		t.Fatalf("expected org.admin to have call sites")
	}
	if got[1].CallSiteCount == 0 {
		t.Fatalf("expected admin.settings.manage to have a call site (platform settings routes)")
	}
	if got[2].CallSiteCount != 0 {
		t.Fatalf("expected admin.example.manage to have no direct call sites, got %d", got[2].CallSiteCount)
	}
	if perms[0].CallSiteCount != 0 {
		t.Fatalf("WithPermissionCallSiteCounts mutated input")
	}
}
