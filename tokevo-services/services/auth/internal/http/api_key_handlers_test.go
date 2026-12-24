package httpapi

import "testing"

func TestSplitAPIKeyAction(t *testing.T) {
	for _, tc := range []struct {
		remainder  string
		wantID     string
		wantAction string
		wantShaped bool
	}{
		{"abc", "abc", "", true},
		{"abc/", "abc", "", true},
		{" abc ", "abc", "", true},
		{"abc/enable", "abc", "enable", true},
		{"abc/disable", "abc", "disable", true},
		{"abc/enable/", "abc", "enable", true},
		{"", "", "", true},
		{"/", "", "", true},
		{"abc/DISABLE", "", "", false},
		{"abc/rotate", "", "", false},
		{"abc/enable/extra", "", "", false},
		{"abc/disable/extra", "", "", false},
	} {
		gotID, gotAction, gotShaped := splitAPIKeyAction(tc.remainder)
		if gotID != tc.wantID || gotAction != tc.wantAction || gotShaped != tc.wantShaped {
			t.Fatalf("splitAPIKeyAction(%q) = (%q, %q, %v), want (%q, %q, %v)",
				tc.remainder, gotID, gotAction, gotShaped, tc.wantID, tc.wantAction, tc.wantShaped)
		}
	}
}

func TestInternalSystemAPIKeyUserIDFromPath(t *testing.T) {
	for _, tc := range []struct {
		path string
		want int64
		ok   bool
	}{
		{"/api/auth/internal/users/42/system-key", 42, true},
		{"/auth/internal/users/42/system-key", 42, true},
		{"/api/auth/internal/users/42/system-key/", 42, true},
		{"/api/auth/internal/users/0/system-key", 0, false},
		{"/api/auth/internal/users/nope/system-key", 0, false},
		{"/api/auth/internal/users/42/api-keys", 0, false},
		{"/api/auth/api-keys/42", 0, false},
	} {
		got, ok := internalSystemAPIKeyUserIDFromPath(tc.path)
		if got != tc.want || ok != tc.ok {
			t.Fatalf("internalSystemAPIKeyUserIDFromPath(%q) = (%d, %v), want (%d, %v)", tc.path, got, ok, tc.want, tc.ok)
		}
	}
}
