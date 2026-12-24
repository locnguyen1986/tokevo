package organization

import (
	"context"
	"errors"
	"strings"
	"testing"

	"tokevo/contract/utils/platformerrors"
)

func newInternalModelService() (*Service, *fakeStore) {
	store := &fakeStore{orgs: map[uint]*Organization{
		5: {ID: 5, PublicID: "org_5", Name: "Acme", Slug: "acme"},
	}}
	return NewService(store), store
}

func TestUpdateAndResolveInternalModel(t *testing.T) {
	svc, store := newInternalModelService()
	ctx := context.Background()

	got, err := svc.UpdateOrganizationInternalModel(ctx, 5, "anthropic/claude-haiku-4-5")
	if err != nil {
		t.Fatalf("update failed: %v", err)
	}
	if got != "anthropic/claude-haiku-4-5" {
		t.Fatalf("unexpected stored model %q", got)
	}
	if store.orgs[5].InternalModel != "anthropic/claude-haiku-4-5" {
		t.Fatalf("model not persisted: %q", store.orgs[5].InternalModel)
	}

	id := uint(5)
	if resolved := svc.ResolveInternalModel(ctx, &id); resolved != "anthropic/claude-haiku-4-5" {
		t.Fatalf("resolve mismatch: %q", resolved)
	}
}

func TestUpdateInternalModelClears(t *testing.T) {
	svc, store := newInternalModelService()
	store.orgs[5].InternalModel = "minimaxai/minimax-m2.5"

	got, err := svc.UpdateOrganizationInternalModel(context.Background(), 5, "  ")
	if err != nil {
		t.Fatalf("clear failed: %v", err)
	}
	if got != "" || store.orgs[5].InternalModel != "" {
		t.Fatalf("model not cleared: dto=%q stored=%q", got, store.orgs[5].InternalModel)
	}
}

func TestUpdateInternalModelRejectsJunk(t *testing.T) {
	svc, _ := newInternalModelService()
	for _, model := range []string{"bad model with spaces", strings.Repeat("a", maxInternalModelLen+1)} {
		_, err := svc.UpdateOrganizationInternalModel(context.Background(), 5, model)
		var pe *platformerrors.PlatformError
		if !errors.As(err, &pe) || pe.Type != platformerrors.ErrorTypeValidation {
			t.Fatalf("%.20q: err = %v, want a validation error", model, err)
		}
	}
}

func TestResolveInternalModelNilAndMissing(t *testing.T) {
	svc, _ := newInternalModelService()
	ctx := context.Background()
	if got := svc.ResolveInternalModel(ctx, nil); got != "" {
		t.Fatalf("nil orgID must resolve to empty, got %q", got)
	}
	missing := uint(999)
	if got := svc.ResolveInternalModel(ctx, &missing); got != "" {
		t.Fatalf("missing org must resolve to empty, got %q", got)
	}
}
