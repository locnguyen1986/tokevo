package model

import (
	"context"
	"slices"
	"testing"
	"time"

	"tokevo/core/internal/domain/platform/query"
)

type pausedLookupRepo struct {
	ProviderModelRepository
	rows []*ProviderModel
}

func (r *pausedLookupRepo) FindByFilter(_ context.Context, f ProviderModelFilter, _ *query.Pagination) ([]*ProviderModel, error) {
	out := []*ProviderModel{}
	for _, pm := range r.rows {
		if f.Active != nil && pm.Active != *f.Active {
			continue
		}
		if f.ModelPublicID != nil && pm.ModelPublicID != *f.ModelPublicID {
			continue
		}
		if f.ModelPublicIDs != nil && !slices.Contains(*f.ModelPublicIDs, pm.ModelPublicID) {
			continue
		}
		if f.ProviderOriginalModelID != nil && pm.ProviderOriginalModelID != *f.ProviderOriginalModelID {
			continue
		}
		if f.ProviderIDs != nil && !slices.Contains(*f.ProviderIDs, pm.ProviderID) {
			continue
		}
		cp := *pm
		out = append(out, &cp)
	}
	return out, nil
}

func (r *pausedLookupRepo) ListActiveModelPublicIDs(context.Context) ([]string, error) {
	return []string{"acme/m"}, nil
}

func pausedFixture() *ProviderModelService {
	paused := time.Now()
	rows := []*ProviderModel{
		{ID: 1, ProviderID: 7, ModelPublicID: "acme/m", ProviderOriginalModelID: "m", Active: true},
		{ID: 2, ProviderID: 7, ModelPublicID: "acme/m", ProviderOriginalModelID: "m", Active: true,
			PausedAt: &paused, PausedReason: PausedReasonAdmin},
	}
	return NewProviderModelService(&pausedLookupRepo{rows: rows}, nil)
}

func ids(rows []*ProviderModel) []uint {
	out := []uint{}
	for _, pm := range rows {
		out = append(out, pm.ID)
	}
	return out
}

func TestActiveLookupsDropPausedOfferings(t *testing.T) {
	ctx := context.Background()
	s := pausedFixture()
	byKey, err := s.FindActiveByModelKey(ctx, "acme/m")
	if err != nil || !slices.Equal(ids(byKey), []uint{1}) {
		t.Fatalf("FindActiveByModelKey = %v, %v; want [1]", ids(byKey), err)
	}
	byOriginal, err := s.FindActiveByProviderOriginalModelID(ctx, "m")
	if err != nil || !slices.Equal(ids(byOriginal), []uint{1}) {
		t.Fatalf("FindActiveByProviderOriginalModelID = %v, %v; want [1]", ids(byOriginal), err)
	}
	bare, err := s.FindByBareModelKey(ctx, "m")
	if err != nil || !slices.Equal(ids(bare), []uint{1}) {
		t.Fatalf("FindByBareModelKey = %v, %v; want [1]", ids(bare), err)
	}
	byProviders, err := s.FindActiveByProviderIDsAndKey(ctx, []uint{7}, "acme/m")
	if err != nil || !slices.Equal(ids(byProviders), []uint{1}) {
		t.Fatalf("FindActiveByProviderIDsAndKey = %v, %v; want [1]", ids(byProviders), err)
	}
	listed, err := s.ListActiveProviderByIDs(ctx, []uint{7})
	if err != nil || !slices.Equal(ids(listed), []uint{1}) {
		t.Fatalf("ListActiveProviderByIDs = %v, %v; want [1]", ids(listed), err)
	}
	withCatalogs, _, err := s.ListActiveProviderByIDsWithCatalogs(ctx, []uint{7})
	if err != nil || !slices.Equal(ids(withCatalogs), []uint{1}) {
		t.Fatalf("ListActiveProviderByIDsWithCatalogs = %v, %v; want [1]", ids(withCatalogs), err)
	}
}

func TestInactiveLookupsKeepPausedOfferings(t *testing.T) {
	ctx := context.Background()
	s := pausedFixture()
	byKey, err := s.FindByModelKey(ctx, "acme/m")
	if err != nil || !slices.Equal(ids(byKey), []uint{1, 2}) {
		t.Fatalf("FindByModelKey = %v, %v; want [1 2]", ids(byKey), err)
	}
	byOriginal, err := s.FindByProviderOriginalModelID(ctx, "m")
	if err != nil || !slices.Equal(ids(byOriginal), []uint{1, 2}) {
		t.Fatalf("FindByProviderOriginalModelID = %v, %v; want [1 2]", ids(byOriginal), err)
	}
}

type storageOrderRepo struct{ pausedLookupRepo }

func (r *storageOrderRepo) FindByFilter(ctx context.Context, f ProviderModelFilter, p *query.Pagination) ([]*ProviderModel, error) {
	out, err := r.pausedLookupRepo.FindByFilter(ctx, f, p)
	if err == nil && p != nil && p.Order == "asc" {
		slices.SortFunc(out, func(a, b *ProviderModel) int { return int(a.ID) - int(b.ID) })
	}
	return out, err
}

func TestFindByModelKeyKeepsStorageOrder(t *testing.T) {
	rows := []*ProviderModel{
		{ID: 2, ProviderID: 8, ModelPublicID: "acme/m", ProviderOriginalModelID: "m", Active: true},
		{ID: 1, ProviderID: 7, ModelPublicID: "acme/m", ProviderOriginalModelID: "m", Active: true},
	}
	s := NewProviderModelService(&storageOrderRepo{pausedLookupRepo{rows: rows}}, nil)
	got, err := s.FindByModelKey(context.Background(), "acme/m")
	if err != nil || !slices.Equal(ids(got), []uint{2, 1}) {
		t.Fatalf("FindByModelKey = %v, %v; want the storage order [2 1]", ids(got), err)
	}
}

func TestBareAndExactKeyLookupsBreakTiesInTheGuardsOrder(t *testing.T) {
	ctx := context.Background()
	usd := func(unit PriceUnit, amount MicroUSD) PriceLine {
		return PriceLine{Unit: unit, Amount: amount, Currency: "USD"}
	}
	rows := []*ProviderModel{
		{ID: 2, ProviderID: 8, ModelPublicID: "acme/m", ProviderOriginalModelID: "m", Active: true,
			Pricing: Pricing{Lines: []PriceLine{usd(Per1KPromptTokens, 5)}}},
		{ID: 1, ProviderID: 7, ModelPublicID: "acme/m", ProviderOriginalModelID: "m", Active: true,
			Pricing: Pricing{Lines: []PriceLine{usd(Per1KPromptTokens, 5), usd(Per1KCompletionTokens, 5)}}},
	}
	s := NewProviderModelService(&storageOrderRepo{pausedLookupRepo{rows: rows}}, nil)
	judged := RoutedOffering(rows, map[uint]bool{7: true, 8: true}, "acme/m", 0)
	if judged == nil || judged.ID != 1 {
		t.Fatalf("the guard judges offering %v; want 1", judged)
	}
	exact, err := s.FindActiveByModelKey(ctx, "acme/m")
	if err != nil {
		t.Fatal(err)
	}
	bare, err := s.FindByBareModelKey(ctx, "m")
	if err != nil {
		t.Fatal(err)
	}
	for name, got := range map[string][]*ProviderModel{"exact": exact, "bare": bare} {
		if sel := LegacySelect(got); sel == nil || sel.ID != judged.ID {
			t.Fatalf("%s-key lookup %v selects %v; want offering %d, the one the guard judged", name, ids(got), sel, judged.ID)
		}
	}
}
