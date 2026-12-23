package pricesource

import (
	"context"
	"strings"
	"sync/atomic"

	"github.com/rs/zerolog/log"

	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/catalog/offeringprice"
	"tokevo/core/internal/domain/catalog/routingcost"
	"tokevo/core/internal/domain/routing/inferencemetrics"
)

type Mode string

const (
	Legacy    Mode = "legacy"
	Shadow    Mode = "shadow"
	Offerings Mode = "offerings"
)

func ParseMode(value string) (Mode, bool) {
	switch Mode(strings.ToLower(strings.TrimSpace(value))) {
	case "", Legacy:
		return Legacy, true
	case Shadow:
		return Shadow, true
	case Offerings:
		return Offerings, true
	default:
		return Legacy, false
	}
}

type Resolver interface {
	ResolveMany(ctx context.Context, offerings []*domainmodel.ProviderModel) (map[uint]offeringprice.Resolved, error)
}

type Source struct {
	mode     Mode
	resolver Resolver
}

func New(mode Mode, resolver Resolver) *Source {
	if resolver == nil {
		mode = Legacy
	}
	return &Source{mode: mode, resolver: resolver}
}

func (s *Source) Mode() Mode {
	if s == nil {
		return Legacy
	}
	return s.mode
}

func (s *Source) Authoritative() bool { return s.Mode() == Offerings }

var current atomic.Pointer[Source]

func Install(s *Source) { current.Store(s) }

func Current() *Source { return current.Load() }

func (s *Source) Annotate(ctx context.Context, candidates []*domainmodel.ProviderModel) ([]*domainmodel.ProviderModel, error) {
	annotated, _, err := s.resolve(ctx, candidates)
	return annotated, err
}

func (s *Source) resolve(ctx context.Context, candidates []*domainmodel.ProviderModel) ([]*domainmodel.ProviderModel, map[uint]offeringprice.Resolved, error) {
	if s.Mode() == Legacy || len(candidates) == 0 {
		return candidates, nil, nil
	}
	resolved, err := s.resolver.ResolveMany(ctx, candidates)
	if err != nil {
		return nil, nil, err
	}
	return Overlay(candidates, resolved, s.Authoritative()), resolved, nil
}

func Fresh(annotated []*domainmodel.ProviderModel, resolved map[uint]offeringprice.Resolved) []*domainmodel.ProviderModel {
	out := make([]*domainmodel.ProviderModel, 0, len(annotated))
	for _, pm := range annotated {
		id := resolved[pm.ID].Identity
		if id == nil {
			out = append(out, pm)
			continue
		}
		if !servesKey(pm, id) {
			log.Info().Uint("offering", pm.ID).Str("model", pm.ModelPublicID).
				Msg("price source: an offering this replica had cached no longer serves its key; skipped")
			continue
		}
		pm.ProviderOriginalModelID = id.Upstream
		pm.Active, pm.PausedAt, pm.RoutePosition = id.Active, id.PausedAt, id.RoutePosition
		out = append(out, pm)
	}
	return out
}

func servesKey(pm *domainmodel.ProviderModel, id *domainmodel.OfferingIdentity) bool {
	return id.Found && id.Active && id.PausedAt == nil && id.ProviderActive &&
		sameLink(pm.ModelCatalogID, id.ModelCatalogID) && strings.EqualFold(pm.ModelPublicID, id.ModelPublicID)
}

func sameProducer(pm *domainmodel.ProviderModel, id *domainmodel.OfferingIdentity) bool {
	return id.Found && strings.TrimSpace(id.Upstream) == strings.TrimSpace(pm.ProviderOriginalModelID) &&
		sameLink(pm.ModelCatalogID, id.ModelCatalogID) && strings.EqualFold(pm.ModelPublicID, id.ModelPublicID)
}

func sameLink(a, b *uint) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func Overlay(rows []*domainmodel.ProviderModel, resolved map[uint]offeringprice.Resolved, authoritative bool) []*domainmodel.ProviderModel {
	out := make([]*domainmodel.ProviderModel, 0, len(rows))
	for _, pm := range rows {
		if pm == nil {
			continue
		}
		cp := *pm
		r := resolved[pm.ID]
		cp.Offering = &domainmodel.OfferingPricing{
			Authoritative: authoritative,
			Legacy:        pm.Pricing,
			Sell:          r.Sell, SellPriced: r.SellPriced, SellVersionID: r.SellVersionID, SellOverride: r.SellOverride,
			Cost: r.Cost, CostPriced: r.CostPriced, CostVersionID: r.CostVersionID, CostSource: r.CostSource,
		}
		if authoritative {
			cp.Pricing = domainmodel.Pricing{}
			if r.SellPriced {
				cp.Pricing = r.Sell
			}
		}
		out = append(out, &cp)
	}
	return out
}

func (s *Source) Select(ctx context.Context, candidates []*domainmodel.ProviderModel) (*domainmodel.ProviderModel, error) {
	switch s.Mode() {
	case Offerings:
		annotated, resolved, err := s.resolve(ctx, candidates)
		if err != nil {
			return nil, err
		}
		return s.selectOfferings(ctx, Fresh(annotated, resolved)), nil
	case Shadow:
		annotated, resolved, err := s.resolve(ctx, candidates)
		if err != nil {
			inferencemetrics.ObservePriceShadow(inferencemetrics.PriceStageRoute, inferencemetrics.PriceResultError)
			log.Warn().Err(err).Msg("price source shadow: could not resolve the offering prices; the legacy price serves the request")
			return routingcost.Select(ctx, candidates), nil
		}
		best := routingcost.Select(ctx, annotated)
		if best == nil {
			return nil, nil
		}
		ordered, priced := routeOrder(s.mode, Fresh(clones(annotated), resolved))
		result := inferencemetrics.PriceResultMatch
		if ordered == nil || ordered.ID != best.ID || len(priced) == 0 ||
			strings.TrimSpace(ordered.ProviderOriginalModelID) != strings.TrimSpace(best.ProviderOriginalModelID) {
			result = inferencemetrics.PriceResultDiffers
			log.Info().Uint("legacy_offering", best.ID).Uint("route_order_offering", idOf(ordered)).
				Str("legacy_upstream", best.ProviderOriginalModelID).Str("route_order_upstream", upstreamOf(ordered)).
				Str("model", best.ModelPublicID).
				Msg("price source shadow: the route order would serve this request from another offering or upstream, or from none priced")
		}
		inferencemetrics.ObservePriceShadow(inferencemetrics.PriceStageRoute, result)
		var route *domainmodel.OfferingHold
		if len(priced) > 0 {
			route = &domainmodel.OfferingHold{OfferingID: ordered.ID, Sell: ordered.Offering.Sell,
				SellPriced: ordered.Offering.SellPriced, TokenLimits: ordered.TokenLimits}
		}
		holds := holdsOf(priced)
		if !Candidate(best) {
			unpricedOffering(best.Offering)
		}
		best.Offering.Holds, best.Offering.Route = holds, route
		if id := resolved[best.ID].Identity; id != nil && !sameProducer(best, id) {
			best.Offering.ProducerChanged = true
			log.Info().Uint("offering", best.ID).Str("legacy_upstream", best.ProviderOriginalModelID).
				Str("read_upstream", id.Upstream).Str("model", best.ModelPublicID).
				Msg("price source shadow: the served offering was remapped, rebound or removed since it was cached; its settle and cost comparisons are unavailable")
		}
		return best, nil
	default:
		return routingcost.Select(ctx, candidates), nil
	}
}

func clones(rows []*domainmodel.ProviderModel) []*domainmodel.ProviderModel {
	out := make([]*domainmodel.ProviderModel, 0, len(rows))
	for _, pm := range rows {
		cp := *pm
		out = append(out, &cp)
	}
	return out
}

func (s *Source) selectOfferings(ctx context.Context, annotated []*domainmodel.ProviderModel) *domainmodel.ProviderModel {
	_ = routingcost.Select(ctx, annotated)
	best, priced := routeOrder(s.mode, annotated)
	if best == nil {
		return nil
	}
	if d := routingcost.FromContext(ctx); d != nil {
		d.Chosen = best.ID
		d.Reason = "route_order"
	}
	if len(priced) == 0 {
		unpriced(best)
		return best
	}
	best.Offering.Holds = holdsOf(priced)
	return best
}

func (s *Source) SelectEach(ctx context.Context, groups [][]*domainmodel.ProviderModel) ([]*domainmodel.ProviderModel, error) {
	out := make([]*domainmodel.ProviderModel, len(groups))
	if s.Mode() != Offerings {
		for i, g := range groups {
			pm, err := s.Select(ctx, g)
			if err != nil {
				return nil, err
			}
			out[i] = pm
		}
		return out, nil
	}
	all := []*domainmodel.ProviderModel{}
	for _, g := range groups {
		for _, pm := range g {
			if pm != nil {
				all = append(all, pm)
			}
		}
	}
	annotated, resolved, err := s.resolve(ctx, all)
	if err != nil {
		return nil, err
	}
	next := 0
	for i, g := range groups {
		n := 0
		for _, pm := range g {
			if pm != nil {
				n++
			}
		}
		out[i] = s.selectOfferings(ctx, Fresh(annotated[next:next+n], resolved))
		next += n
	}
	return out, nil
}

func Candidate(pm *domainmodel.ProviderModel) bool {
	if pm == nil || pm.Offering == nil {
		return false
	}
	return Priced(pm, offeringprice.Resolved{Sell: pm.Offering.Sell, SellPriced: pm.Offering.SellPriced, CostPriced: pm.Offering.CostPriced})
}

func Priced(pm *domainmodel.ProviderModel, r offeringprice.Resolved) bool {
	if pm == nil || !r.SellPriced || !r.CostPriced {
		return false
	}
	sold := *pm
	sold.Pricing = r.Sell
	return domainmodel.AdmissionBillable(&sold, nil)
}

func routeOrder(mode Mode, annotated []*domainmodel.ProviderModel) (*domainmodel.ProviderModel, []*domainmodel.ProviderModel) {
	priced := make([]*domainmodel.ProviderModel, 0, len(annotated))
	var skipped []uint
	for _, pm := range annotated {
		if Candidate(pm) {
			priced = append(priced, pm)
		} else {
			skipped = append(skipped, pm.ID)
		}
	}
	if len(skipped) > 0 {
		inferencemetrics.ObservePriceUnpricedCandidates(string(mode), len(skipped))
		key := ""
		if len(annotated) > 0 {
			key = annotated[0].ModelPublicID
		}
		log.Warn().Str("mode", string(mode)).Str("model", key).Uints("offerings", skipped).
			Msg("price source: offerings without an open sell version billing their dialect and an open cost version are not routing candidates")
	}
	if len(priced) == 0 {
		return domainmodel.RouteOrderSelect(annotated), nil
	}
	return domainmodel.RouteOrderSelect(priced), priced
}

func unpriced(pm *domainmodel.ProviderModel) {
	pm.Pricing = domainmodel.Pricing{}
	unpricedOffering(pm.Offering)
}

func unpricedOffering(o *domainmodel.OfferingPricing) {
	o.Sell, o.SellPriced, o.SellVersionID, o.SellOverride = domainmodel.Pricing{}, false, nil, false
	o.Holds = nil
}

func holdsOf(annotated []*domainmodel.ProviderModel) []domainmodel.OfferingHold {
	out := make([]domainmodel.OfferingHold, 0, len(annotated))
	for _, pm := range annotated {
		if pm.Offering == nil {
			continue
		}
		out = append(out, domainmodel.OfferingHold{
			OfferingID: pm.ID, Sell: pm.Offering.Sell, SellPriced: pm.Offering.SellPriced, TokenLimits: pm.TokenLimits,
		})
	}
	return out
}

func upstreamOf(pm *domainmodel.ProviderModel) string {
	if pm == nil {
		return ""
	}
	return pm.ProviderOriginalModelID
}

func idOf(pm *domainmodel.ProviderModel) uint {
	if pm == nil {
		return 0
	}
	return pm.ID
}
