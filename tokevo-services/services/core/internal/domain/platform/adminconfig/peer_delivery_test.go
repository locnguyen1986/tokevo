package adminconfig

import (
	"context"
	"strings"
	"testing"

	"tokevo/core/internal/config"
)

func TestPeerSnapshotCarriesOnlyOverrides(t *testing.T) {
	svc, _ := settingsFixture(t)
	ctx := context.Background()
	if err := svc.SyncFromConfig(ctx); err != nil {
		t.Fatalf("sync: %v", err)
	}

	snap, err := svc.PeerSnapshot(ctx, "gateway")
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if len(snap.Settings) != 0 {
		t.Fatalf("a synced store has no overrides to deliver: %+v", snap.Settings)
	}
	empty := snap.Fingerprint

	if _, err := svc.UpdateEntry(ctx, "TOKEVO_GATEWAY_RL_ORG_RPM", "5000", "op@test"); err != nil {
		t.Fatalf("update: %v", err)
	}
	snap, err = svc.PeerSnapshot(ctx, "gateway")
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if snap.Settings["TOKEVO_GATEWAY_RL_ORG_RPM"] != "5000" {
		t.Fatalf("override not delivered: %+v", snap.Settings)
	}
	if len(snap.Settings) != 1 {
		t.Fatalf("untouched keys must stay absent so the peer keeps its own env: %+v", snap.Settings)
	}
	if snap.Fingerprint == empty {
		t.Fatal("fingerprint did not move with the delivered content")
	}

	moved := snap.Fingerprint
	if _, err := svc.UpdateEntry(ctx, "MODEL_SYNC_ENABLED", "false", "op@test"); err != nil {
		t.Fatalf("update: %v", err)
	}
	snap, err = svc.PeerSnapshot(ctx, "gateway")
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if snap.Fingerprint != moved {
		t.Fatal("core-only write moved the gateway fingerprint")
	}
}

func TestPeerSnapshotDropsResetKeysAndUnknownServices(t *testing.T) {
	svc, _ := settingsFixture(t)
	ctx := context.Background()
	if err := svc.SyncFromConfig(ctx); err != nil {
		t.Fatalf("sync: %v", err)
	}
	if _, err := svc.UpdateEntry(ctx, "TOKEVO_GATEWAY_RATELIMIT_MODE", "enforce", "op@test"); err != nil {
		t.Fatalf("update: %v", err)
	}
	if _, err := svc.ResetEntry(ctx, "TOKEVO_GATEWAY_RATELIMIT_MODE"); err != nil {
		t.Fatalf("reset: %v", err)
	}
	snap, err := svc.PeerSnapshot(ctx, "gateway")
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if _, ok := snap.Settings["TOKEVO_GATEWAY_RATELIMIT_MODE"]; ok {
		t.Fatal("a reset key must disappear from the payload so the peer reverts it")
	}

	if _, err := svc.PeerSnapshot(ctx, "core"); err == nil {
		t.Fatal("core is not a peer: expected a refusal")
	}
	if _, err := svc.PeerSnapshot(ctx, "nope"); err == nil {
		t.Fatal("expected a refusal for an unknown service")
	}
}

func TestPeerOverrideDoesNotReachCoreConfig(t *testing.T) {
	svc, _ := settingsFixture(t)
	ctx := context.Background()
	if _, err := svc.UpdateEntry(ctx, "TOKEVO_GATEWAY_MAX_INFLIGHT", "42", "op@test"); err != nil {
		t.Fatalf("update: %v", err)
	}
	if rt := config.Runtime(); rt == nil {
		t.Fatal("a peer write must still publish a core snapshot")
	}
	cfg := &config.Config{}
	if _, ok := envField(cfg, "TOKEVO_GATEWAY_MAX_INFLIGHT"); ok {
		t.Fatal("peer runtime name resolves to a core config field")
	}
}

func TestPeerValueValidation(t *testing.T) {
	for _, tc := range []struct {
		key, value string
		valid      bool
	}{
		{"TOKEVO_GATEWAY_RATELIMIT_MODE", "enforce", true},
		{"TOKEVO_GATEWAY_RATELIMIT_MODE", "shadow", false},
		{"TOKEVO_GATEWAY_RATELIMIT_FAIL_MODE", "closed", true},
		{"TOKEVO_GATEWAY_RATELIMIT_FAIL_MODE", "shut", false},
		{"TOKEVO_GATEWAY_RL_ORG_RPM", "0", true},
		{"TOKEVO_GATEWAY_RL_ORG_RPM", "-1", false},
		{"TOKEVO_GATEWAY_RL_ORG_RPM", "many", false},
		{"TOKEVO_GATEWAY_MAX_INFLIGHT", "2000", true},
		{"TOKEVO_GATEWAY_MAX_INFLIGHT", "-5", false},
		{"TOKEVO_GATEWAY_MAX_INFLIGHT", "0", false},
		{"TOKEVO_GATEWAY_MAX_INFLIGHT_INFERENCE", "0", false},
		{"TOKEVO_GATEWAY_MAX_INFLIGHT_INFERENCE", "1", true},
	} {
		err := validateValue(tc.key, tc.value)
		if tc.valid && err != nil {
			t.Errorf("%s=%s: unexpected rejection: %v", tc.key, tc.value, err)
		}
		if !tc.valid && err == nil {
			t.Errorf("%s=%s: expected a rejection", tc.key, tc.value)
		}
		if err != nil && strings.Contains(err.Error(), tc.value) {
			t.Errorf("%s: validator echoed the submitted value", tc.key)
		}
	}
}
