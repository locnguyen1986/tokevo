package apikey

import (
	"context"
	"testing"
	"time"

	"github.com/rs/zerolog"

	"tokevo/core/internal/domain/user"
)

func TestCreateKeyThenValidateReturnsActorMetadata(t *testing.T) {
	userName := "ana"
	userEmail := "ana@example.com"
	userRepo := &fakeUserRepo{user: &user.User{ID: 42, Subject: "sub_42", Username: &userName, Email: &userEmail}}
	repo := newFakeAPIKeyRepo()
	service := NewService(repo, userRepo, Config{DefaultTTL: time.Hour, MaxTTL: time.Hour, KeyPrefix: "sk_test"}, zerolog.Nop())

	key, secret, err := service.CreateKey(context.Background(), userRepo.user, "Local", 0, SourceManual)
	if err != nil {
		t.Fatalf("CreateKey returned error: %v", err)
	}
	if secret == "" {
		t.Fatal("expected raw secret")
	}
	info, err := service.ValidateAPIKey(context.Background(), secret)
	if err != nil {
		t.Fatalf("ValidateAPIKey returned error: %v", err)
	}
	if info.APIKeyID != key.ID {
		t.Fatalf("expected api_key_id %q, got %q", key.ID, info.APIKeyID)
	}
	if info.APIKeySource != SourceManual {
		t.Fatalf("expected api_key_source %q, got %q", SourceManual, info.APIKeySource)
	}
	if info.AuthMethod != "api_key" {
		t.Fatalf("expected auth_method api_key, got %q", info.AuthMethod)
	}
	if info.IsSystem {
		t.Fatal("manual key should not be system")
	}
}

func TestCreateKeyLifetime(t *testing.T) {
	const defaultTTL, maxTTL = 720 * time.Hour, 2160 * time.Hour
	userRepo := &fakeUserRepo{user: &user.User{ID: 7}}
	service := NewService(newFakeAPIKeyRepo(), userRepo, Config{DefaultTTL: defaultTTL, MaxTTL: maxTTL, KeyPrefix: "sk"}, zerolog.Nop())
	for requested, want := range map[time.Duration]time.Duration{
		0: defaultTTL, time.Hour: time.Hour, maxTTL: maxTTL, maxTTL + time.Hour: maxTTL,
	} {
		key, _, err := service.CreateKey(context.Background(), userRepo.user, "k", requested, SourceKeycloak)
		if err != nil {
			t.Fatal(err)
		}
		if got := time.Until(key.ExpiresAt); got > want || got < want-time.Minute {
			t.Errorf("requested %s: lifetime %s, want %s", requested, got, want)
		}
	}
}

type fakeAPIKeyRepo struct {
	byID   map[string]*APIKey
	byHash map[string]*APIKey
}

func newFakeAPIKeyRepo() *fakeAPIKeyRepo {
	return &fakeAPIKeyRepo{byID: map[string]*APIKey{}, byHash: map[string]*APIKey{}}
}

func (r *fakeAPIKeyRepo) Create(ctx context.Context, key *APIKey) (*APIKey, error) {
	clone := *key
	r.byID[clone.ID] = &clone
	r.byHash[clone.Hash] = &clone
	return &clone, nil
}

func (r *fakeAPIKeyRepo) FindByHash(ctx context.Context, hash string) (*APIKey, error) {
	key := r.byHash[hash]
	if key == nil {
		return nil, nil
	}
	clone := *key
	return &clone, nil
}

func (r *fakeAPIKeyRepo) PurgeExpiredSystemKeys(ctx context.Context, olderThan time.Time) (int64, error) {
	var removed int64
	for id, key := range r.byID {
		if key.IsSystem && key.ExpiresAt.Before(olderThan) {
			delete(r.byHash, key.Hash)
			delete(r.byID, id)
			removed++
		}
	}
	return removed, nil
}

type fakeUserRepo struct {
	user *user.User
}

func (r *fakeUserRepo) FindByIssuerAndSubject(ctx context.Context, issuer, subject string) (*user.User, error) {
	return nil, nil
}

func (r *fakeUserRepo) FindByID(ctx context.Context, id uint) (*user.User, error) {
	if r.user == nil || r.user.ID != id {
		return nil, nil
	}
	clone := *r.user
	return &clone, nil
}

func (r *fakeUserRepo) FindByEmail(ctx context.Context, email string) (*user.User, error) {
	return nil, nil
}

func (r *fakeUserRepo) List(ctx context.Context, params user.ListParams) (*user.ListResult, error) {
	return nil, nil
}

func (r *fakeUserRepo) Upsert(ctx context.Context, usr *user.User) (*user.User, error) {
	return usr, nil
}

func (r *fakeUserRepo) ProvisionByID(ctx context.Context, usr *user.User) (*user.User, error) {
	return usr, nil
}

func (r *fakeUserRepo) SetAdmin(ctx context.Context, id uint, isAdmin bool) error {
	return nil
}

func (r *fakeUserRepo) SetPoolExcluded(ctx context.Context, id uint, excluded bool) error {
	return nil
}

func (r *fakeUserRepo) UpdateLastLogin(ctx context.Context, id uint) error {
	return nil
}

func (r *fakeUserRepo) CreateAgent(ctx context.Context, u *user.User) (*user.User, error) {
	return u, nil
}

func (r *fakeUserRepo) SetAgentEnabled(ctx context.Context, id uint, enabled bool) error {
	return nil
}

func (r *fakeUserRepo) RenameServicePrincipal(context.Context, uint, string) error { return nil }
