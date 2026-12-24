package orgcredential

import (
	"context"
	"errors"
	"testing"
)

func TestOrgHasNoKeysAgreesWithRoute(t *testing.T) {
	ctx := context.Background()
	svc, repo := newTestService(t)

	if !svc.OrgHasNoKeys(ctx, org) {
		t.Fatal("an organization with no stored key has no keys")
	}
	if !svc.OrgHasNoKeys(ctx, 0) {
		t.Fatal("no organization, no keys")
	}

	repo.creds[1] = &Credential{ID: 1, OrganizationID: org, Kind: "anthropic", Status: StatusActive}
	svc.hasKeys.Delete(org)
	if svc.OrgHasNoKeys(ctx, org) {
		t.Fatal("an organization with a stored key might route")
	}

	svc.hasKeys.Delete(org)
	repo.failCount = errors.New("database down")
	if svc.OrgHasNoKeys(ctx, org) {
		t.Fatal("a failed lookup must read as 'might route'")
	}
	repo.failCount = nil

	off := NewService(repo, fakeCipher{}, fakeProber{}, fakeFeatures{}, Config{})
	if !off.OrgHasNoKeys(ctx, org) {
		t.Fatal("BYOK off means no usable key")
	}
	noCipher := NewService(repo, nil, fakeProber{}, fakeFeatures{org: true}, Config{})
	if !noCipher.OrgHasNoKeys(ctx, org) {
		t.Fatal("without a cipher no key can serve")
	}
}
