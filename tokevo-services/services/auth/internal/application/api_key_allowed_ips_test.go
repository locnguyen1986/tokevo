package application

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"tokevo/auth/internal/domain/apikey"
	"tokevo/auth/internal/domain/identity"
)

func (f *fakeAPIKeyRepo) SetAPIKeyAllowedIPs(_ context.Context, keyID string, allowed []string) (apikey.Key, bool, error) {
	k, ok := f.keys[keyID]
	if !ok || k.RevokedAt != nil {
		return apikey.Key{}, false, nil
	}
	k.AllowedIPs = allowed
	f.keys[keyID] = k
	return k, true, nil
}

func TestAllowedIPsOnAPersonalKey(t *testing.T) {
	svc, repo, user := newAgentTestService(t)
	ctx := context.Background()
	created, err := svc.Create(ctx, CreateAPIKeyInput{User: user, Name: "server", OrganizationID: 42, AllowedIPs: []string{" 10.1.2.3/8 ", "203.0.113.9"}})
	if err != nil || !slices.Equal(created.Key.AllowedIPs, []string{"10.0.0.0/8", "203.0.113.9"}) {
		t.Fatalf("create: %v %v", created.Key.AllowedIPs, err)
	}
	if _, err := svc.Create(ctx, CreateAPIKeyInput{User: user, Name: "bad", OrganizationID: 42, AllowedIPs: []string{"office"}}); !errors.Is(err, apikey.ErrInvalidAllowedIPs) {
		t.Fatalf("bad address on create: %v", err)
	}
	key, err := svc.SetAllowedIPs(ctx, user, created.Key.ID, nil)
	if err != nil || len(key.AllowedIPs) != 0 {
		t.Fatalf("clear: %v %v", key.AllowedIPs, err)
	}
	if _, err := svc.SetAllowedIPs(ctx, identity.User{ID: 8}, created.Key.ID, nil); !errors.Is(err, apikey.ErrNotFound) {
		t.Fatalf("another person's key: %v", err)
	}
	stored := repo.keys[created.Key.ID]
	now := time.Now()
	stored.RevokedAt = &now
	repo.keys[created.Key.ID] = stored
	if _, err := svc.SetAllowedIPs(ctx, user, created.Key.ID, nil); !errors.Is(err, apikey.ErrRevoked) {
		t.Fatalf("revoked key: %v", err)
	}
	stored.RevokedAt, stored.IsSystem = nil, true
	repo.keys[created.Key.ID] = stored
	if _, err := svc.SetAllowedIPs(ctx, user, created.Key.ID, nil); !errors.Is(err, apikey.ErrNotFound) {
		t.Fatalf("system key: %v", err)
	}
}
