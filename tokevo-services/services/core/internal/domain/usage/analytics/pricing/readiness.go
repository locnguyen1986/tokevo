package pricing

import (
	"context"
	"fmt"
	"sort"

	domainmodel "tokevo/core/internal/domain/catalog/model"
)

type ModelEnumerator interface {
	FindInferenceEligible(ctx context.Context) ([]*domainmodel.ProviderModel, error)
	FindByModelKey(ctx context.Context, modelPublicID string) ([]*domainmodel.ProviderModel, error)
}

type ProviderEnumerator interface {
	FindAllActiveProviders(ctx context.Context) ([]*domainmodel.Provider, error)
}

type ModelDeactivator interface {
	BatchUpdateActive(ctx context.Context, filter domainmodel.ProviderModelFilter, active bool) (int64, error)
}

type UnpricedRow struct {
	ID       uint
	PublicID string
	Model    string
}

type ReadinessReport struct {
	Checked int

	UnpricedRows int

	Unpriced []string

	ToDeactivate []UnpricedRow
}

func (r ReadinessReport) Ready() bool { return len(r.Unpriced) == 0 }

func (r ReadinessReport) CatalogMissing() bool {
	return r.Checked > 0 && r.UnpricedRows == r.Checked
}

func CheckReadiness(
	ctx context.Context,
	providers ProviderEnumerator,
	models ModelEnumerator,
) (ReadinessReport, error) {
	var report ReadinessReport
	if providers == nil || models == nil {
		return report, fmt.Errorf("pricing: readiness check needs both a provider and a model source")
	}

	activeProviders, err := providers.FindAllActiveProviders(ctx)
	if err != nil {
		return report, fmt.Errorf("pricing: list active providers: %w", err)
	}
	if len(activeProviders) == 0 {
		return report, nil
	}
	servingProvider := make(map[uint]bool, len(activeProviders))
	for _, p := range activeProviders {
		if p != nil {
			servingProvider[p.ID] = true
		}
	}

	rows, err := models.FindInferenceEligible(ctx)
	if err != nil {
		return report, fmt.Errorf("pricing: list provider models: %w", err)
	}

	servable := make([]*domainmodel.ProviderModel, 0, len(rows))
	for _, pm := range rows {
		if pm.Eligible() && servingProvider[pm.ProviderID] {
			servable = append(servable, pm)
		}
	}
	report.Checked = len(servable)

	off := projectedOff{byRow: map[*domainmodel.ProviderModel]bool{}, byID: map[uint]bool{}}
	for _, pm := range servable {
		if pm.LegacyBillable() && !domainmodel.AdmissionBillable(pm, nil) {
			off.add(pm)
		}
	}
	keyRows := map[string][]*domainmodel.ProviderModel{}
	for _, pm := range servable {
		if pm.LegacyBillable() {
			continue
		}
		serving, err := modelKeyRows(ctx, models, keyRows, pm)
		if err != nil {
			return report, err
		}
		if !domainmodel.AdmissionBillable(pm, off.remaining(serving)) {
			off.add(pm)
		}
	}

	unpriced := map[string]struct{}{}
	for _, pm := range servable {
		if !off.has(pm) {
			continue
		}
		name := pm.ModelPublicID
		if name == "" {
			name = pm.PublicID
		}
		report.UnpricedRows++
		unpriced[name] = struct{}{}
		report.ToDeactivate = append(report.ToDeactivate,
			UnpricedRow{ID: pm.ID, PublicID: pm.PublicID, Model: name})
	}

	report.Unpriced = sortedKeys(unpriced)
	return report, nil
}

func DeactivateUnpriced(ctx context.Context, models ModelDeactivator, report ReadinessReport) (int64, error) {
	if models == nil || len(report.ToDeactivate) == 0 {
		return 0, nil
	}
	ids := make([]uint, 0, len(report.ToDeactivate))
	for _, row := range report.ToDeactivate {
		if row.ID != 0 {
			ids = append(ids, row.ID)
		}
	}
	if len(ids) == 0 {
		return 0, nil
	}
	active := true
	n, err := models.BatchUpdateActive(ctx, domainmodel.ProviderModelFilter{IDs: &ids, Active: &active}, false)
	if err != nil {
		return 0, fmt.Errorf("pricing: deactivate unpriced provider models: %w", err)
	}
	return n, nil
}

func modelKeyRows(ctx context.Context, models ModelEnumerator, cache map[string][]*domainmodel.ProviderModel, pm *domainmodel.ProviderModel) ([]*domainmodel.ProviderModel, error) {
	if pm.LegacyBillable() {
		return nil, nil
	}
	if rows, ok := cache[pm.ModelPublicID]; ok {
		return rows, nil
	}
	rows, err := models.FindByModelKey(ctx, pm.ModelPublicID)
	if err != nil {
		return nil, fmt.Errorf("pricing: list the rows serving %q: %w", pm.ModelPublicID, err)
	}
	cache[pm.ModelPublicID] = rows
	return rows, nil
}

type projectedOff struct {
	byRow map[*domainmodel.ProviderModel]bool
	byID  map[uint]bool
}

func (o projectedOff) add(pm *domainmodel.ProviderModel) {
	o.byRow[pm] = true
	if pm.ID != 0 {
		o.byID[pm.ID] = true
	}
}

func (o projectedOff) has(pm *domainmodel.ProviderModel) bool {
	return o.byRow[pm] || (pm.ID != 0 && o.byID[pm.ID])
}

func (o projectedOff) remaining(rows []*domainmodel.ProviderModel) []*domainmodel.ProviderModel {
	if len(o.byRow) == 0 || rows == nil {
		return rows
	}
	out := make([]*domainmodel.ProviderModel, 0, len(rows))
	for _, row := range rows {
		if row != nil && !o.has(row) {
			out = append(out, row)
		}
	}
	return out
}

func sortedKeys(m map[string]struct{}) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
