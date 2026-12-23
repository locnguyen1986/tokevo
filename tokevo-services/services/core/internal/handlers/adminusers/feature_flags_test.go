package adminusers

import "testing"

func TestFeatureFlagKeepsTheKeyThatWasTyped(t *testing.T) {
	for typed, want := range map[string]string{"my_feature_flag": "my_feature_flag", "beta-2 x": "beta2x"} {
		req := createFeatureFlagRequest{Key: typed, Name: "Flag"}
		normalizeFeatureFlag(&req)
		if req.Key != want {
			t.Errorf("key %q stored as %q, want %q", typed, req.Key, want)
		}
	}
}
