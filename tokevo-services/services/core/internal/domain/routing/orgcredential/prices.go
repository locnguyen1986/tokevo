package orgcredential

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/catalog/price"
)

type ServedBy struct {
	CredentialID string
	Alias        string
	Kind         string
}

type PriceRow struct {
	ModelPublicID string
	ServedBy      []ServedBy
	List          *Price
	Price         *Price
	Source        string
	DiscountBPS   *int
	Version       string
	EffectiveFrom *time.Time
	UpdatedBy     string
}

type PriceKPIs struct {
	Models          int
	Custom          int
	Discounted      int
	InternalCostUSD string
	ListValueUSD    string
}

func (s *Service) Prices(ctx context.Context, orgID uint) ([]PriceRow, PriceKPIs, error) {
	if err := s.requireEnabled(ctx, orgID); err != nil {
		return nil, PriceKPIs{}, err
	}
	cands, err := s.repo.OrgModels(ctx, orgID)
	if err != nil {
		return nil, PriceKPIs{}, err
	}
	served := map[string][]ServedBy{}
	ids := []string{}
	for _, c := range cands {
		if _, ok := served[c.Model.ModelPublicID]; !ok {
			ids = append(ids, c.Model.ModelPublicID)
		}
		served[c.Model.ModelPublicID] = append(served[c.Model.ModelPublicID],
			ServedBy{CredentialID: c.Credential.PublicID, Alias: c.Credential.Alias, Kind: c.Credential.Kind})
	}
	sort.Strings(ids)
	list, err := s.repo.ListPrices(ctx, ids)
	if err != nil {
		return nil, PriceKPIs{}, err
	}
	overrides, err := s.repo.CurrentPrices(ctx, orgID)
	if err != nil {
		return nil, PriceKPIs{}, err
	}
	byModel := map[string]PriceOverride{}
	userIDs := []uint{}
	for _, o := range overrides {
		byModel[o.ModelPublicID] = o
		if o.CreatedBy != nil {
			userIDs = append(userIDs, *o.CreatedBy)
		}
	}
	emails, err := s.repo.UserEmails(ctx, userIDs)
	if err != nil {
		return nil, PriceKPIs{}, err
	}
	kpis := PriceKPIs{Models: len(ids)}
	var rows []PriceRow
	for _, id := range ids {
		r := PriceRow{ModelPublicID: id, ServedBy: served[id], Source: PriceSourceList}
		if lp, ok := list[id]; ok {
			r.List = PriceOf(&lp.Pricing)
			r.Price = r.List
			r.Version = PricingVersion("list", lp.Pricing)
		}
		if o, ok := byModel[id]; ok {
			r.Price = PriceOf(&o.Lines)
			r.Source = o.Source
			r.DiscountBPS = o.DiscountBPS
			r.Version = o.Version
			at := o.EffectiveFrom
			r.EffectiveFrom = &at
			if o.CreatedBy != nil {
				r.UpdatedBy = emails[*o.CreatedBy]
			}
			if o.Source == PriceSourceCustom {
				kpis.Custom++
			} else {
				kpis.Discounted++
			}
		}
		rows = append(rows, r)
	}
	usage, err := s.Usage(ctx, orgID, 7)
	if err != nil {
		return nil, PriceKPIs{}, err
	}
	kpis.InternalCostUSD = usage.Totals.ViaKeysCostUSD
	kpis.ListValueUSD = usage.Totals.ViaKeysListValueUSD
	return rows, kpis, nil
}

type PriceInput struct {
	ModelPublicID string
	Source        string
	DiscountBPS   *int
	Price         Price
}

func (s *Service) linesFor(ctx context.Context, in PriceInput) (domainmodel.Pricing, error) {
	id := strings.TrimSpace(in.ModelPublicID)
	if id == "" {
		return domainmodel.Pricing{}, invalid("model_public_id is required")
	}
	switch in.Source {
	case PriceSourceDiscount:
		if in.DiscountBPS == nil {
			return domainmodel.Pricing{}, invalid("discount_bps is required for a discount")
		}
		list, err := s.repo.ListPrices(ctx, []string{id})
		if err != nil {
			return domainmodel.Pricing{}, err
		}
		lp, ok := list[id]
		if !ok {
			return domainmodel.Pricing{}, invalid(id + " has no Tokevo list price to discount; set a custom price")
		}
		return DiscountLines(lp.Pricing, *in.DiscountBPS)
	case PriceSourceCustom:
		return LinesFromPrice(in.Price)
	default:
		return domainmodel.Pricing{}, invalid("source must be discount or custom")
	}
}

type Preview struct {
	Requests7d   int64
	ListValueUSD string
	AtPriceUSD   string
	Price        *Price
}

func (s *Service) PreviewPrice(ctx context.Context, orgID uint, in PriceInput) (Preview, error) {
	if err := s.requireEnabled(ctx, orgID); err != nil {
		return Preview{}, err
	}
	var lines domainmodel.Pricing
	if in.Source == PriceSourceList || in.Source == "" {
		list, err := s.repo.ListPrices(ctx, []string{in.ModelPublicID})
		if err != nil {
			return Preview{}, err
		}
		if lp, ok := list[in.ModelPublicID]; ok {
			lines = lp.Pricing
		}
	} else {
		var err error
		if lines, err = s.linesFor(ctx, in); err != nil {
			return Preview{}, err
		}
	}
	requests, listUSD, internalUSD, err := s.repo.ModelCost(ctx, orgID, in.ModelPublicID, s.now().Add(-7*24*time.Hour))
	if err != nil {
		return Preview{}, err
	}
	at := internalUSD
	list, err := s.repo.ListPrices(ctx, []string{in.ModelPublicID})
	if err != nil {
		return Preview{}, err
	}
	if lp, ok := list[in.ModelPublicID]; ok {
		at = scaleByPrice(listUSD, lp.Pricing, lines)
	}
	return Preview{Requests7d: requests, ListValueUSD: listUSD, AtPriceUSD: at, Price: PriceOf(&lines)}, nil
}

func scaleByPrice(listUSD string, list, own domainmodel.Pricing) string {
	lv, err := decimal.NewFromString(listUSD)
	if err != nil {
		return listUSD
	}
	var listSum, priceSum int64
	for _, u := range priceUnits {
		a, _ := price.Rate(list.Lines, u)
		b, _ := price.Rate(own.Lines, u)
		listSum += int64(a)
		priceSum += int64(b)
	}
	if listSum == 0 {
		return lv.String()
	}
	return lv.Mul(decimal.NewFromInt(priceSum)).Div(decimal.NewFromInt(listSum)).Round(6).String()
}

func (s *Service) SetPrice(ctx context.Context, orgID uint, actor *uint, in PriceInput) error {
	if err := s.requireEnabled(ctx, orgID); err != nil {
		return err
	}
	lines, err := s.linesFor(ctx, in)
	if err != nil {
		return err
	}
	exists, err := s.repo.CatalogIDs(ctx, []string{in.ModelPublicID})
	if err != nil {
		return err
	}
	if !exists[in.ModelPublicID] {
		return invalid(in.ModelPublicID + " is not in the Tokevo catalog")
	}
	p := PriceOverride{
		OrganizationID: orgID,
		ModelPublicID:  in.ModelPublicID,
		Source:         in.Source,
		Lines:          lines,
		Version:        PricingVersion("org", lines),
		EffectiveFrom:  s.now(),
		CreatedBy:      actor,
	}
	if in.Source == PriceSourceDiscount {
		p.DiscountBPS = in.DiscountBPS
	}
	return s.repo.SetPrice(ctx, p)
}

func (s *Service) ClearPrice(ctx context.Context, orgID uint, modelPublicID string) error {
	if err := s.requireEnabled(ctx, orgID); err != nil {
		return err
	}
	return s.repo.ClearPrice(ctx, orgID, modelPublicID)
}

func (s *Service) BulkDiscount(ctx context.Context, orgID uint, actor *uint, kind string, bps int) (int, error) {
	if err := s.requireEnabled(ctx, orgID); err != nil {
		return 0, err
	}
	if err := validDiscount(bps); err != nil {
		return 0, err
	}
	cands, err := s.repo.OrgModels(ctx, orgID)
	if err != nil {
		return 0, err
	}
	done := map[string]bool{}
	n := 0
	for _, c := range cands {
		if kind != "" && c.Credential.Kind != kind {
			continue
		}
		id := c.Model.ModelPublicID
		if done[id] {
			continue
		}
		done[id] = true
		b := bps
		err := s.SetPrice(ctx, orgID, actor, PriceInput{ModelPublicID: id, Source: PriceSourceDiscount, DiscountBPS: &b})
		if err != nil {
			if errors.As(err, new(*InputError)) {
				continue
			}
			return n, err
		}
		n++
	}
	return n, nil
}

type MemberModel struct {
	ModelPublicID string
	Alias         string
	Kind          string
	Status        string
	Price         *Price
	ClaudeTier    string
	CodexDefault  bool
	FallsBack     bool
}

func (s *Service) MemberModels(ctx context.Context, orgID uint) (bool, Settings, []MemberModel, error) {
	if !s.Enabled(ctx, orgID) {
		return false, Settings{}, nil, nil
	}
	st, err := s.settings(ctx, orgID)
	if err != nil {
		return true, Settings{}, nil, err
	}
	cands, err := s.repo.OrgModels(ctx, orgID)
	if err != nil {
		return true, st, nil, err
	}
	ids := []string{}
	for _, c := range cands {
		ids = append(ids, c.Model.ModelPublicID)
	}
	list, err := s.repo.ListPrices(ctx, ids)
	if err != nil {
		return true, st, nil, err
	}
	overrides, err := s.repo.CurrentPrices(ctx, orgID)
	if err != nil {
		return true, st, nil, err
	}
	byModel := map[string]PriceOverride{}
	for _, o := range overrides {
		byModel[o.ModelPublicID] = o
	}
	pick := map[string]int{}
	var order []string
	for i, c := range cands {
		id := c.Model.ModelPublicID
		j, ok := pick[id]
		if !ok {
			pick[id] = i
			order = append(order, id)
			continue
		}
		if cands[j].Credential.Status != StatusActive && c.Credential.Status == StatusActive {
			pick[id] = i
		}
	}
	routable, err := s.repo.PlatformRoutable(ctx, order)
	if err != nil {
		return true, st, nil, err
	}
	pinned := map[string]bool{}
	var out []MemberModel
	for _, id := range order {
		c := cands[pick[id]]
		mm := MemberModel{ModelPublicID: id, Alias: c.Credential.Alias, Kind: c.Credential.Kind, Status: c.Credential.Status}
		mm.FallsBack = routable[id] && st.AllowFallback && st.Precedence != PrecedenceOrgOnly && !pinnedKind(ctx, s, orgID, c.Credential.Kind, pinned)
		if o, ok := byModel[id]; ok {
			mm.Price = PriceOf(&o.Lines)
		} else if lp, ok := list[id]; ok {
			mm.Price = PriceOf(&lp.Pricing)
		}
		if t, ok := TemplateFor(c.Credential.Kind); ok {
			if e, ok := t.Entry(id); ok {
				mm.ClaudeTier = e.ClaudeTier
				mm.CodexDefault = e.CodexDefault
			}
		}
		out = append(out, mm)
	}
	return true, st, out, nil
}

func pinnedKind(ctx context.Context, s *Service, orgID uint, kind string, memo map[string]bool) bool {
	v, ok := memo[kind]
	if !ok {
		v = s.PinnedForKind(ctx, orgID, kind)
		memo[kind] = v
	}
	return v
}
