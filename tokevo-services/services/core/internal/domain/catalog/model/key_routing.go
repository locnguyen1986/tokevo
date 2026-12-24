package model

import (
	"cmp"
	"context"
	"errors"
	"slices"

	"tokevo/contract/utils/platformerrors"
)

type KeyRouting struct {
	Rows   map[string][]*ProviderModel
	Active map[uint]bool
	Listed map[uint]bool
}

func RoutingCandidates(rows []*ProviderModel, listed map[uint]bool) []*ProviderModel {
	out := make([]*ProviderModel, 0, len(rows))
	for _, row := range rows {
		if row.ModelCatalogID == nil || listed[*row.ModelCatalogID] {
			out = append(out, row)
		}
	}
	return out
}

func (k *KeyRouting) Candidates(key string) []*ProviderModel {
	return RoutingCandidates(k.Rows[key], k.Listed)
}

func (k *KeyRouting) Candidate(pm *ProviderModel) bool {
	return slices.ContainsFunc(k.Candidates(pm.ModelPublicID), func(row *ProviderModel) bool { return row.ID == pm.ID })
}

func (k *KeyRouting) Routed(key string, except uint) *ProviderModel {
	return RoutedOffering(k.Candidates(key), k.Active, key, except)
}

func (k *KeyRouting) RateRows(key string, deactivated uint) []*ProviderModel {
	rows := make([]*ProviderModel, 0, len(k.Rows[key]))
	for _, row := range k.Rows[key] {
		if row.ID != deactivated {
			rows = append(rows, row)
		}
	}
	return rows
}

func (k *KeyRouting) Adopt(rows []*ProviderModel) {
	byID := make(map[uint]*ProviderModel, len(rows))
	for _, row := range rows {
		byID[row.ID] = row
	}
	for key, keyed := range k.Rows {
		for i, row := range keyed {
			if own := byID[row.ID]; own != nil {
				k.Rows[key][i] = own
			}
		}
	}
}

type ProviderActiveReader interface {
	ActiveForShare(ctx context.Context, ids []uint) (map[uint]bool, error)
}

func ReadKeyRouting(ctx context.Context, offerings ProviderModelRepository, catalogs ModelCatalogRepository, providers ProviderActiveReader, keys []string) (*KeyRouting, error) {
	rt := &KeyRouting{Rows: map[string][]*ProviderModel{}, Active: map[uint]bool{}, Listed: map[uint]bool{}}
	keys = slices.Clone(keys)
	slices.Sort(keys)
	keys = slices.Compact(keys)
	if len(keys) == 0 {
		return rt, nil
	}
	rows, err := offerings.FindByFilter(ctx, ProviderModelFilter{ModelPublicIDs: &keys}, nil)
	if err != nil {
		return nil, platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to read the rows serving the routing names")
	}
	slices.SortStableFunc(rows, func(a, b *ProviderModel) int { return cmp.Compare(a.ID, b.ID) })
	providerIDs, modelIDs := []uint{}, []uint{}
	for _, row := range rows {
		rt.Rows[row.ModelPublicID] = append(rt.Rows[row.ModelPublicID], row)
		providerIDs = append(providerIDs, row.ProviderID)
		if row.ModelCatalogID != nil {
			modelIDs = append(modelIDs, *row.ModelCatalogID)
		}
	}
	slices.Sort(providerIDs)
	providerIDs = slices.Compact(providerIDs)
	if len(providerIDs) > 0 && providers != nil {
		if rt.Active, err = providers.ActiveForShare(ctx, providerIDs); err != nil {
			return nil, platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to read providers")
		}
	}
	slices.Sort(modelIDs)
	modelIDs = slices.Compact(modelIDs)
	if len(modelIDs) > 0 {
		models, err := catalogs.FindByIDs(ctx, modelIDs)
		if err != nil {
			return nil, platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to read the models serving the routing names")
		}
		for _, m := range models {
			if m.Listed() {
				rt.Listed[m.ID] = true
			}
		}
	}
	return rt, nil
}

var ErrKeyModelsChanged = errors.New("another model started serving a routing name while it was being changed")

func ModelsServingKeys(ctx context.Context, offerings ProviderModelRepository, keys []string) ([]uint, error) {
	keys = slices.Clone(keys)
	slices.Sort(keys)
	keys = slices.Compact(keys)
	if len(keys) == 0 {
		return nil, nil
	}
	rows, err := offerings.FindByFilter(ctx, ProviderModelFilter{ModelPublicIDs: &keys}, nil)
	if err != nil {
		return nil, platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to read the models serving the routing names")
	}
	ids := []uint{}
	for _, row := range rows {
		if row.ModelCatalogID != nil {
			ids = append(ids, *row.ModelCatalogID)
		}
	}
	slices.Sort(ids)
	return slices.Compact(ids), nil
}

func LockKeyModels(ctx context.Context, catalogs ModelCatalogRepository, self uint, serving func(context.Context) ([]uint, error)) error {
	want, err := lockSet(ctx, self, serving)
	if err != nil {
		return err
	}
	for _, id := range want {
		if err := catalogs.LockForUpdate(ctx, id); err != nil {
			if id != self && platformerrors.IsErrorType(err, platformerrors.ErrorTypeNotFound) {
				continue
			}
			return err
		}
	}
	got, err := lockSet(ctx, self, serving)
	if err != nil {
		return err
	}
	for _, id := range got {
		if !slices.Contains(want, id) {
			return ErrKeyModelsChanged
		}
	}
	return nil
}

func lockSet(ctx context.Context, self uint, serving func(context.Context) ([]uint, error)) ([]uint, error) {
	ids, err := serving(ctx)
	if err != nil {
		return nil, err
	}
	ids = slices.Clone(ids)
	if self != 0 {
		ids = append(ids, self)
	}
	slices.Sort(ids)
	return slices.Compact(ids), nil
}
