package adminconfig

import (
	"testing"

	"tokevo/core/internal/domain/platform/adminconfig"
)

func TestTheAdminCooldownDefaultIsSixtySeconds(t *testing.T) {
	if defaultCooldownMaxSeconds != 60 {
		t.Fatalf("admin default cooldown = %ds, want 60s", defaultCooldownMaxSeconds)
	}
	if maxCooldownSeconds != 900 {
		t.Fatalf("operator ceiling = %ds, want 900s (trafficlimit.MaxCooldown)", maxCooldownSeconds)
	}
	if got := adminconfig.RegistryMap[cooldownMaxKey].DefaultValue; got != "60s" {
		t.Fatalf("catalog default for %s = %q, want 60s", cooldownMaxKey, got)
	}
	if got, err := parseCooldownSeconds(""); err != nil || got != 60 {
		t.Fatalf("unset cooldown reads as %d (%v), want 60", got, err)
	}
	if err := validateCooldownSeconds(60); err != nil {
		t.Fatalf("the default must be a value the page accepts: %v", err)
	}
}
