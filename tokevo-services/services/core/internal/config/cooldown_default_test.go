package config

import (
	"testing"
	"time"
)

func TestTheShippedCooldownCeilingIsSixtySeconds(t *testing.T) {
	cfg, err := loadWithBilling(t, nil)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.InferenceCooldownMax != 60*time.Second {
		t.Fatalf("INFERENCE_COOLDOWN_MAX default = %v, want 60s", cfg.InferenceCooldownMax)
	}
	cfg, err = loadWithBilling(t, map[string]string{"INFERENCE_COOLDOWN_MAX": "5m"})
	if err != nil || cfg.InferenceCooldownMax != 5*time.Minute {
		t.Fatalf("an explicit INFERENCE_COOLDOWN_MAX was not honoured: %v %v", cfg.InferenceCooldownMax, err)
	}
}
