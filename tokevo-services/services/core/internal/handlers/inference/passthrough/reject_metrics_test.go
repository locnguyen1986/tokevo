package passthrough

import (
	"context"
	"net/http"
	"testing"

	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/limits/trafficlimit"
	"tokevo/core/internal/domain/routing/credentialsource"
	"tokevo/core/internal/domain/routing/inferencemetrics"
)

type refusingForwarder struct {
	fakeForwarder
	err error
}

func (r *refusingForwarder) ReservePassthrough(context.Context, *domainmodel.Provider, *credentialsource.Credential, int64, string) (*credentialsource.Credential, *trafficlimit.Lease, error) {
	return nil, nil, r.err
}

func TestForward_CapacityRefusalIsCountedAtTheCooldownStage(t *testing.T) {
	for _, code := range []string{"upstream_cooldown", "concurrency_limit"} {
		fwd := &refusingForwarder{err: &trafficlimit.Refusal{Code: code, RetryAfter: 60}}
		c, rec := newCtx(`{"model":"m","messages":[]}`, true)
		atCooldown := inferencemetrics.RejectCount(inferencemetrics.StageCooldown, code)
		atGuard := inferencemetrics.RejectCount(inferencemetrics.StageGuard, code)
		handled, err := Forward(context.Background(), c, fwd, passthroughProvider(true), "/messages", nil, Admission{})
		if !handled || err != nil || rec.Code != http.StatusTooManyRequests {
			t.Fatalf("%s: handled=%v err=%v status=%d", code, handled, err, rec.Code)
		}
		if got := inferencemetrics.RejectCount(inferencemetrics.StageCooldown, code); got != atCooldown+1 {
			t.Fatalf("cooldown/%s delta = %v, want 1", code, got-atCooldown)
		}
		if inferencemetrics.RejectCount(inferencemetrics.StageGuard, code) != atGuard {
			t.Fatalf("a capacity refusal was also counted at the guard stage")
		}
	}
}

func TestForward_AbandonedCapacityRefusalIsNotCounted(t *testing.T) {
	fwd := &refusingForwarder{err: &trafficlimit.Refusal{Code: "upstream_cooldown", RetryAfter: 60}}
	c, _ := newCtx(`{"model":"m","messages":[]}`, true)
	before := inferencemetrics.RejectCount(inferencemetrics.StageCooldown, "upstream_cooldown")
	_, err := Forward(context.Background(), c, fwd, passthroughProvider(true), "/messages", nil,
		Admission{AbandonOnRejection: func(int) bool { return true }})
	if err == nil {
		t.Fatal("want the refusal handed back")
	}
	if inferencemetrics.RejectCount(inferencemetrics.StageCooldown, "upstream_cooldown") != before {
		t.Fatal("a refusal handed back for fallback was counted")
	}
}
