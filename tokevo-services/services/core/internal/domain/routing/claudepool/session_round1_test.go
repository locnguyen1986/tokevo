package claudepool

import (
	"context"
	"testing"
	"time"
)

func TestBegin_ReleasesSecretsOnlyToAllowlistedHTTPSHosts(t *testing.T) {
	repo := &fakeRepo{settings: &OrgSettings{OrganizationID: 7, Enabled: true, CredentialOrder: OrderPoolFirst}, rows: []Credential{active(1, "tok")}}
	svc := newSvc(repo, plainCipher{})
	ctx := context.Background()
	for _, bad := range [][]string{
		{"https://evil.example.com/v1"},
		{"http://api.anthropic.com/v1"},
		{"https://api.anthropic.com/v1", "https://other.io/v1"},
		{},
	} {
		if s := svc.Begin(ctx, BeginRequest{OrgID: org(7), UserID: 1, ProviderKind: "anthropic", ProviderEndpoints: bad, Shape: claudeCodeShape}); s != nil {
			t.Fatalf("endpoints %v must not receive a pooled secret", bad)
		}
	}
	if s := svc.Begin(ctx, BeginRequest{OrgID: org(7), UserID: 1, ProviderKind: "anthropic", ProviderEndpoints: []string{"HTTPS://API.ANTHROPIC.COM/v1"}, Shape: claudeCodeShape}); s == nil {
		t.Fatal("host match is case-insensitive")
	}
}

func TestBegin_HaikuExemptionUsesTheUpstreamModelID(t *testing.T) {
	repo := &fakeRepo{settings: &OrgSettings{OrganizationID: 7, Enabled: true, CredentialOrder: OrderPoolFirst}, rows: []Credential{active(1, "tok")}}
	svc := newSvc(repo, plainCipher{})
	alias := RequestShape{Model: "my-haiku-alias", UpstreamModel: "claude-sonnet-4-5-20250929"}
	if s := svc.Begin(context.Background(), BeginRequest{OrgID: org(7), UserID: 1, ProviderKind: "anthropic", ProviderEndpoints: anthropicEndpoints, Shape: alias}); s != nil {
		t.Fatal("the Haiku exemption must be decided on the upstream model id, not the public alias")
	}
	real := RequestShape{Model: "anthropic/fast", UpstreamModel: "claude-haiku-4-5"}
	if s := svc.Begin(context.Background(), BeginRequest{OrgID: org(7), UserID: 1, ProviderKind: "anthropic", ProviderEndpoints: anthropicEndpoints, Shape: real}); s == nil {
		t.Fatal("a real Haiku upstream is exempt whatever the alias says")
	}
}

func TestRequestShape_IdentityMatchIsExact(t *testing.T) {
	if (RequestShape{FirstSystemBlock: " " + ClaudeCodeIdentity}).HasIdentityBlock() {
		t.Fatal("a padded identity block is not the block Anthropic checks for")
	}
	if !(RequestShape{FirstSystemBlock: ClaudeCodeIdentity}).HasIdentityBlock() {
		t.Fatal("exact block must match")
	}
}

func TestSession_RealRateLimitQuarantinesTheWholeAccountInTheSnapshot(t *testing.T) {
	a := active(1, "a")
	a.AccountFingerprint = "acct-1"
	b := active(2, "b")
	b.AccountFingerprint = "acct-1"
	c := active(3, "c")
	c.AccountFingerprint = "acct-2"
	repo := &fakeRepo{settings: &OrgSettings{OrganizationID: 7, Enabled: true, CredentialOrder: OrderPoolFirst}, rows: []Credential{a, b, c}}
	svc := newSvc(repo, plainCipher{})
	ctx := context.Background()
	s := svc.Begin(ctx, BeginRequest{OrgID: org(7), UserID: 1, ProviderKind: "anthropic", ProviderEndpoints: anthropicEndpoints, Shape: claudeCodeShape})
	real429 := Observation{Status: 429, HasRetryAfter: true, RetryAfter: 30 * time.Second}
	s.Observe(ctx, real429)
	next, ok := s.Next(ctx, real429)
	if !ok || next == nil || next.Secret != "c" {
		t.Fatalf("after a real 429 on account acct-1, the retry must skip its sibling b and land on c; got %+v ok=%v", next, ok)
	}
}

func TestSession_RetryCapBoundsTheWalk(t *testing.T) {
	repo := &fakeRepo{settings: &OrgSettings{OrganizationID: 7, Enabled: true, CredentialOrder: OrderPoolFirst},
		rows: []Credential{active(1, "a"), active(2, "b"), active(3, "c"), active(4, "d")}}
	svc := NewService(repo, plainCipher{}, nil, Config{PlatformEnabled: true, MaxRetries: 2})
	ctx := context.Background()
	s := svc.Begin(ctx, BeginRequest{OrgID: org(7), UserID: 1, ProviderKind: "anthropic", ProviderEndpoints: anthropicEndpoints, Shape: claudeCodeShape})
	rej := Observation{Status: 401}
	if _, ok := s.Next(ctx, rej); !ok {
		t.Fatal("first retry allowed")
	}
	if _, ok := s.Next(ctx, rej); !ok {
		t.Fatal("second retry allowed")
	}
	if _, ok := s.Next(ctx, rej); ok {
		t.Fatal("third retry must be refused by the cap even though credentials remain")
	}
}

func TestService_AddCredentialSharedDefaultsAndOwnerRule(t *testing.T) {
	repo := &fakeRepo{}
	svc := newSvc(repo, plainCipher{})
	ctx := context.Background()
	c, err := svc.AddCredential(ctx, 7, AddCredentialInput{Token: "sk-ant-oat01-abcd"}, 1)
	if err != nil || !c.Shared {
		t.Fatalf("shared must default to true: %+v %v", c, err)
	}
	f := false
	if _, err := svc.AddCredential(ctx, 7, AddCredentialInput{Token: "sk-ant-oat01-abcd", Shared: &f}, 1); err == nil {
		t.Fatal("a non-shared credential without an owner must be refused")
	}
	owner := uint(9)
	p, err := svc.AddCredential(ctx, 7, AddCredentialInput{Token: "sk-ant-oat01-abcd", Shared: &f, UserID: &owner}, 1)
	if err != nil || p.Shared || p.UserID == nil || *p.UserID != 9 {
		t.Fatalf("personal credential: %+v %v", p, err)
	}
}

func TestService_RekeyOnlyTouchesDecryptableKeyIDs(t *testing.T) {
	repo := &recordingRekeyRepo{}
	svc := NewService(repo, plainCipher{}, nil, Config{PlatformEnabled: true})
	if _, err := svc.Rekey(context.Background(), 50); err != nil {
		t.Fatal(err)
	}
	if repo.current != "v1" || len(repo.decryptable) != 2 || repo.decryptable[1] != LegacyKeyID {
		t.Fatalf("rekey must select by (current=%q, decryptable=%v)", repo.current, repo.decryptable)
	}
}

type recordingRekeyRepo struct {
	fakeRepo
	current     string
	decryptable []string
}

func (r *recordingRekeyRepo) ListForRekey(_ context.Context, current string, decryptable []string, _ int) ([]Credential, error) {
	r.current, r.decryptable = current, decryptable
	return nil, nil
}
