package pricesource

import (
	"context"
	"fmt"
	"sort"
	"strings"

	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/catalog/offeringprice"
)

const (
	ProblemNoModel    = "no model: a sell price needs one (link the offering to a model)"
	ProblemNoSell     = "no sell price version (set a model default or an override)"
	ProblemNoCost     = "no cost version (set a cost)"
	ProblemUnbillable = "the sell price does not price every unit its dialect requires"
)

type Violation struct {
	OfferingID uint
	PublicID   string
	ModelKey   string
	Problems   []string
}

func (v Violation) String() string {
	return fmt.Sprintf("%s (%s, id %d): %s", v.PublicID, v.ModelKey, v.OfferingID, strings.Join(v.Problems, "; "))
}

type Report struct {
	Checked    int
	Violations []Violation
}

func (r Report) Ready() bool { return len(r.Violations) == 0 }

func (r Report) Summary() string {
	parts := make([]string, 0, len(r.Violations))
	for _, v := range r.Violations {
		parts = append(parts, v.String())
	}
	return strings.Join(parts, " | ")
}

type EligibleRows interface {
	FindInferenceEligible(ctx context.Context) ([]*domainmodel.ProviderModel, error)
}

type ActiveProviders interface {
	FindAllActiveProviders(ctx context.Context) ([]*domainmodel.Provider, error)
}

func Preflight(ctx context.Context, providers ActiveProviders, rows EligibleRows, prices domainmodel.OfferingPriceRepository) (Report, error) {
	var report Report
	active, err := providers.FindAllActiveProviders(ctx)
	if err != nil {
		return report, fmt.Errorf("pricesource: list active providers: %w", err)
	}
	serving := map[uint]bool{}
	for _, p := range active {
		if p != nil {
			serving[p.ID] = true
		}
	}
	all, err := rows.FindInferenceEligible(ctx)
	if err != nil {
		return report, fmt.Errorf("pricesource: list routable offerings: %w", err)
	}
	routable := make([]*domainmodel.ProviderModel, 0, len(all))
	for _, pm := range all {
		if pm.Eligible() && serving[pm.ProviderID] {
			routable = append(routable, pm)
		}
	}
	sort.Slice(routable, func(i, j int) bool { return routable[i].ID < routable[j].ID })
	report.Checked = len(routable)
	if len(routable) == 0 {
		return report, nil
	}
	resolved, err := offeringprice.Load(ctx, prices, routable)
	if err != nil {
		return report, fmt.Errorf("pricesource: read the offering price versions: %w", err)
	}
	for _, pm := range routable {
		if v, bad := judge(pm, resolved[pm.ID]); bad {
			report.Violations = append(report.Violations, v)
		}
	}
	return report, nil
}

func Problems(pm *domainmodel.ProviderModel, r offeringprice.Resolved) []string {
	v, _ := judge(pm, r)
	return v.Problems
}

func judge(pm *domainmodel.ProviderModel, r offeringprice.Resolved) (Violation, bool) {
	v := Violation{OfferingID: pm.ID, PublicID: pm.PublicID, ModelKey: pm.ModelPublicID}
	if pm.ModelCatalogID == nil {
		v.Problems = append(v.Problems, ProblemNoModel)
	}
	if !r.SellPriced {
		if pm.ModelCatalogID != nil {
			v.Problems = append(v.Problems, ProblemNoSell)
		}
	} else {
		priced := *pm
		priced.Pricing = r.Sell
		if !domainmodel.AdmissionBillable(&priced, nil) {
			v.Problems = append(v.Problems, ProblemUnbillable)
		}
	}
	if !r.CostPriced {
		v.Problems = append(v.Problems, ProblemNoCost)
	}
	return v, len(v.Problems) > 0
}
