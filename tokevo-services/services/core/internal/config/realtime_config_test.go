package config

import "testing"

func TestRealtimeMaxSessionsPerOrg(t *testing.T) {
	for _, tc := range []struct {
		value string
		want  int
	}{{"", 20}, {"0", 0}, {"5", 5}, {"-20", 20}} {
		t.Run(tc.value, func(t *testing.T) {
			t.Setenv("TOKEVO_CORE_REALTIME_MAX_SESSIONS_PER_ORG", tc.value)
			cfg, err := loadWithBilling(t, nil)
			if err != nil {
				t.Fatal(err)
			}
			if cfg.RealtimeMaxSessionsPerOrg != tc.want {
				t.Fatalf("%q loaded as %d, want %d", tc.value, cfg.RealtimeMaxSessionsPerOrg, tc.want)
			}
		})
	}
}
