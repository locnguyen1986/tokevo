package catalogadmin

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"tokevo/contract/utils/idgen"
	"tokevo/contract/utils/platformerrors"
	"tokevo/core/internal/domain/billing/billingceiling"
	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/catalog/offeringprice"
	"tokevo/core/internal/domain/catalog/pricesource"
)

const (
	ResourceModel      = "model"
	ResourceOffering   = "model_offering"
	ResourceDiscovered = "discovered_model"

	ActionModelCreate       = "model.create"
	ActionModelUpdate       = "model.update"
	ActionModelLifecycle    = "model.lifecycle"
	ActionOfferingMap       = "model.offering.map"
	ActionOfferingRemap     = "model.offering.remap"
	ActionOfferingUpdate    = "model.offering.update"
	ActionOfferingReorder   = "model.offering.reorder"
	ActionSellPriceAppend   = "model.sell_price.append"
	ActionSellOverrideClose = "model.sell_price.close_override"
	ActionOfferingPriceSet  = "model.offering.price.set"
	ActionCostAppend        = "model.offering.cost.append"
	ActionCostRevert        = "model.offering.cost.revert_to_synced"
	ActionDiscoveredIgnore  = "model.discovered.ignore"
	ActionCostDecision      = "model.discovered.cost_decision"
)

const maxPublicIDLength = 64

type Deps struct {
	Repos            Repos
	UnitOfWork       UnitOfWork
	Audit            AuditSink
	Invalidate       Invalidate
	Providers        ProviderReader
	Aliases          AliasResolver
	Previewer        *offeringprice.Previewer
	CostEditsAllowed func() bool
	Now              func() time.Time
	NewPublicID      func() (string, error)
}

type Service struct {
	repos            Repos
	uow              UnitOfWork
	audit            AuditSink
	invalidate       Invalidate
	providers        ProviderReader
	aliases          AliasResolver
	previewer        *offeringprice.Previewer
	costEditsAllowed func() bool
	now              func() time.Time
	newPublicID      func() (string, error)
}

func NewService(d Deps) *Service {
	s := &Service{
		repos: d.Repos, uow: d.UnitOfWork, audit: d.Audit, invalidate: d.Invalidate,
		providers: d.Providers, aliases: d.Aliases, previewer: d.Previewer,
		costEditsAllowed: d.CostEditsAllowed, now: d.Now, newPublicID: d.NewPublicID,
	}
	if s.costEditsAllowed == nil {
		s.costEditsAllowed = func() bool { return false }
	}
	if s.now == nil {
		s.now = time.Now
	}
	if s.newPublicID == nil {
		s.newPublicID = func() (string, error) { return idgen.GenerateSecureID("pmdl", 16) }
	}
	return s
}

type ModelAttributes struct {
	PublicID            *string
	DisplayName         *string
	Family              *string
	Description         *string
	ContextLength       *int
	MaxCompletionTokens *int
	SupportsImages      *bool
	SupportsEmbeddings  *bool
	SupportsReasoning   *bool
	SupportsInstruct    *bool
	SupportsAudio       *bool
	SupportsVideo       *bool
	SupportsTools       *bool
	SupportsBrowser     *bool
}

type CreateModelInput struct {
	ModelAttributes
	DiscoveredModelID *uint
	DefaultPrice      *domainmodel.Pricing
	Reason            string
}

type OfferingChange struct {
	Active                  *bool
	Paused                  *bool
	TokenLimits             *domainmodel.TokenLimits
	ExpectedUpstreamModelID *string
}

const MaxCompletionTokensExtra = "max_completion_tokens"

func actorUserID(actorID string) *uint {
	v, err := strconv.ParseUint(strings.TrimSpace(actorID), 10, 64)
	if err != nil || v == 0 {
		return nil
	}
	u := uint(v)
	return &u
}

func requireReason(ctx context.Context, reason string) error {
	if strings.TrimSpace(reason) == "" {
		return platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation, "a reason is required", nil, "ca9ef9df-eb2a-409a-9f1a-8ad64e6ba347")
	}
	return nil
}

func ValidatePrice(ctx context.Context, p domainmodel.Pricing) error {
	if len(p.Lines) == 0 {
		return platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation, "a price needs at least one line", nil, "5137580f-0d14-48a7-9920-8af05600863b")
	}
	for _, l := range p.Lines {
		if l.Currency != "" && !strings.EqualFold(l.Currency, "USD") {
			return platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation, "prices are in USD only", nil, "bb3f305f-3bf1-4c77-8f08-5bdd4b59db60")
		}
	}
	if _, err := billingceiling.RateLines(p.Lines, billingceiling.Observed{}); err != nil {
		return platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation, "a price line has a unit that cannot be priced or a negative amount", err, "0c38da26-e161-4288-8fd4-cab76fa9cbf9")
	}
	return nil
}

func normalizedPrice(p domainmodel.Pricing) domainmodel.Pricing {
	out := domainmodel.Pricing{Lines: make([]domainmodel.PriceLine, len(p.Lines))}
	for i, l := range p.Lines {
		l.Currency = "USD"
		out.Lines[i] = l
	}
	return out
}

func notFound(ctx context.Context, what, uuid string) error {
	return platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeNotFound, what+" not found", nil, uuid)
}

func conflict(ctx context.Context, msg, uuid string) error {
	return platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeConflict, msg, nil, uuid)
}

func (s *Service) committed(ctx context.Context, actorID, action, resource string, resourceID uint, payload map[string]any) {
	domainmodel.NoteCatalogWrite()
	if s.invalidate != nil {
		s.invalidate()
	}
	if s.audit != nil {
		s.audit.Log(ctx, Entry{ActorID: actorID, Action: action, Resource: resource,
			ResourceID: strconv.FormatUint(uint64(resourceID), 10), Payload: payload})
	}
}

func loadModel(ctx context.Context, r Repos, id uint) (*domainmodel.ModelCatalog, error) {
	m, err := r.Catalogs.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if m == nil {
		return nil, notFound(ctx, "model", "e26752b9-88e3-4f32-bab1-f8a988628e52")
	}
	return m, nil
}

func loadOffering(ctx context.Context, r Repos, id uint) (*domainmodel.ProviderModel, error) {
	ids := []uint{id}
	rows, err := r.Offerings.FindByFilter(ctx, domainmodel.ProviderModelFilter{IDs: &ids}, nil)
	if err != nil {
		return nil, platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to read offering")
	}
	if len(rows) == 0 || rows[0] == nil {
		return nil, notFound(ctx, "offering", "9c6c1326-315b-4f10-97a5-c1ee81c5719b")
	}
	return rows[0], nil
}

func loadDiscovered(ctx context.Context, r Repos, id uint) (*domainmodel.DiscoveredModel, error) {
	d, err := r.Discovery.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if d == nil {
		return nil, notFound(ctx, "discovered model", "f68b6ef0-db68-426b-95d2-7b8de48d5b99")
	}
	return d, nil
}

func offeringsOf(ctx context.Context, r Repos, modelID uint) ([]*domainmodel.ProviderModel, error) {
	rows, err := r.Offerings.FindByFilter(ctx, domainmodel.ProviderModelFilter{ModelCatalogID: &modelID}, nil)
	if err != nil {
		return nil, platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to read the model's offerings")
	}
	SortByRoute(rows)
	return rows, nil
}

func SortByRoute(rows []*domainmodel.ProviderModel) {
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		switch {
		case a.RoutePosition != nil && b.RoutePosition != nil && *a.RoutePosition != *b.RoutePosition:
			return *a.RoutePosition < *b.RoutePosition
		case a.RoutePosition != nil && b.RoutePosition == nil:
			return true
		case a.RoutePosition == nil && b.RoutePosition != nil:
			return false
		}
		return a.ID < b.ID
	})
}

func (s *Service) providerActive(ctx context.Context, offerings []*domainmodel.ProviderModel) (map[uint]*domainmodel.Provider, map[uint]bool, error) {
	ids := []uint{}
	seen := map[uint]bool{}
	for _, pm := range offerings {
		if !seen[pm.ProviderID] {
			seen[pm.ProviderID] = true
			ids = append(ids, pm.ProviderID)
		}
	}
	providers := map[uint]*domainmodel.Provider{}
	if len(ids) > 0 && s.providers != nil {
		var err error
		if providers, err = s.providers.GetByIDs(ctx, ids); err != nil {
			return nil, nil, platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to read providers")
		}
	}
	active := map[uint]bool{}
	for id, p := range providers {
		active[id] = p != nil && p.Active
	}
	return providers, active, nil
}

func modelServed(m *domainmodel.ModelCatalog) bool {
	return m.Lifecycle == domainmodel.LifecycleLive || (m.Active != nil && *m.Active)
}

func (s *Service) publicIDTaken(ctx context.Context, r Repos, publicID string, self uint) error {
	existing, err := r.Catalogs.FindByPublicID(ctx, publicID)
	switch {
	case err == nil && existing != nil && existing.ID != self:
		return conflict(ctx, fmt.Sprintf("the public id %q is already a model", publicID), "7aa8e952-8d2c-4f75-b90f-1708229c4a13")
	case err != nil && !platformerrors.IsErrorType(err, platformerrors.ErrorTypeNotFound):
		return err
	}
	if s.aliases != nil {
		_, isAlias, err := s.aliases.Resolve(ctx, publicID)
		if err != nil {
			return err
		}
		if isAlias {
			return conflict(ctx, fmt.Sprintf("the public id %q is already an alias of a model", publicID), "a9e70c5c-096b-4fd9-a87b-586db2c03748")
		}
	}
	return refuseTakenRoute(ctx, r, publicID, self)
}

func routeTaken(ctx context.Context, r Repos, key string, self uint) (bool, error) {
	rows, err := r.Offerings.FindByFilter(ctx, domainmodel.ProviderModelFilter{ModelPublicID: &key}, nil)
	if err != nil {
		return false, platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to check the offerings serving the public id")
	}
	for _, pm := range rows {
		if pm.ModelCatalogID == nil || *pm.ModelCatalogID != self {
			return true, nil
		}
	}
	return false, nil
}

func refuseTakenRoute(ctx context.Context, r Repos, publicID string, self uint) error {
	taken, err := routeTaken(ctx, r, publicID, self)
	if err != nil {
		return err
	}
	if taken {
		return conflict(ctx, fmt.Sprintf("the public id %q already routes to an offering of another model", publicID), "3f6b9d27-81c4-4e5a-b0d3-c92a7e14f685")
	}
	return nil
}

func validatePublicID(ctx context.Context, id string) error {
	if id == "" || len(id) > maxPublicIDLength || strings.ContainsAny(id, " \t\r\n") {
		return platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation,
			fmt.Sprintf("a public id is 1 to %d characters with no whitespace", maxPublicIDLength), nil, "7ad669b0-5c9b-4149-a9cb-b844027141c2")
	}
	return nil
}

func applyAttributes(m *domainmodel.ModelCatalog, a ModelAttributes) {
	if a.DisplayName != nil {
		if name := strings.TrimSpace(*a.DisplayName); name != "" {
			m.ModelDisplayName = name
		}
	}
	if a.Family != nil {
		m.Family = strings.TrimSpace(*a.Family)
	}
	if a.Description != nil {
		m.Description = a.Description
	}
	if a.ContextLength != nil {
		m.ContextLength = a.ContextLength
	}
	if a.MaxCompletionTokens != nil {
		extras := map[string]any{}
		for k, v := range m.Extras {
			extras[k] = v
		}
		extras[MaxCompletionTokensExtra] = *a.MaxCompletionTokens
		m.Extras = extras
	}
	for _, f := range []struct {
		in  *bool
		out *bool
	}{
		{a.SupportsImages, &m.SupportsImages}, {a.SupportsEmbeddings, &m.SupportsEmbeddings},
		{a.SupportsReasoning, &m.SupportsReasoning}, {a.SupportsInstruct, &m.SupportsInstruct},
		{a.SupportsAudio, &m.SupportsAudio}, {a.SupportsVideo, &m.SupportsVideo},
		{a.SupportsTools, &m.SupportsTools}, {a.SupportsBrowser, &m.SupportsBrowser},
	} {
		if f.in != nil {
			*f.out = *f.in
		}
	}
}

func attributeColumns(a ModelAttributes) []string {
	cols := []string{}
	add := func(set bool, col string) {
		if set {
			cols = append(cols, col)
		}
	}
	add(a.DisplayName != nil && strings.TrimSpace(*a.DisplayName) != "", domainmodel.ModelCatalogColumnDisplayName)
	add(a.Family != nil, domainmodel.ModelCatalogColumnFamily)
	add(a.Description != nil, domainmodel.ModelCatalogColumnDescription)
	add(a.ContextLength != nil, domainmodel.ModelCatalogColumnContextLength)
	add(a.MaxCompletionTokens != nil, domainmodel.ModelCatalogColumnExtras)
	add(a.SupportsImages != nil, domainmodel.ModelCatalogColumnSupportsImages)
	add(a.SupportsEmbeddings != nil, domainmodel.ModelCatalogColumnSupportsEmbeddings)
	add(a.SupportsReasoning != nil, domainmodel.ModelCatalogColumnSupportsReasoning)
	add(a.SupportsInstruct != nil, domainmodel.ModelCatalogColumnSupportsInstruct)
	add(a.SupportsAudio != nil, domainmodel.ModelCatalogColumnSupportsAudio)
	add(a.SupportsVideo != nil, domainmodel.ModelCatalogColumnSupportsVideo)
	add(a.SupportsTools != nil, domainmodel.ModelCatalogColumnSupportsTools)
	add(a.SupportsBrowser != nil, domainmodel.ModelCatalogColumnSupportsBrowser)
	return cols
}

func validateAttributes(ctx context.Context, a ModelAttributes) error {
	for _, n := range []*int{a.ContextLength, a.MaxCompletionTokens} {
		if n != nil && *n < 0 {
			return platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation, "token limits cannot be negative", nil, "91838963-5848-4679-8c7d-a0b4d3c1f836")
		}
	}
	return nil
}

func lockModel(ctx context.Context, r Repos, id uint) (*domainmodel.ModelCatalog, error) {
	if err := lockKeyModels(ctx, r, id); err != nil {
		return nil, err
	}
	return loadModel(ctx, r, id)
}

func lockKeyModels(ctx context.Context, r Repos, id uint) error {
	return keyModelsConflict(ctx, domainmodel.LockKeyModels(ctx, r.Catalogs, id, func(ctx context.Context) ([]uint, error) {
		return keyModels(ctx, r, id)
	}))
}

func lockModelsOfKey(ctx context.Context, r Repos, key string) error {
	return keyModelsConflict(ctx, domainmodel.LockKeyModels(ctx, r.Catalogs, 0, func(ctx context.Context) ([]uint, error) {
		return domainmodel.ModelsServingKeys(ctx, r.Offerings, []string{key})
	}))
}

func keyModelsConflict(ctx context.Context, err error) error {
	if errors.Is(err, domainmodel.ErrKeyModelsChanged) {
		return conflict(ctx, "another model started serving a routing name of this model while it was being changed; retry", "4e7b2c19-a8d3-4f60-9b15-c2e8d7a03f64")
	}
	return err
}

func keyModels(ctx context.Context, r Repos, id uint) ([]uint, error) {
	offerings, err := offeringsOf(ctx, r, id)
	if err != nil {
		return nil, err
	}
	return domainmodel.ModelsServingKeys(ctx, r.Offerings, keysOf(offerings))
}

func keysOf(offerings []*domainmodel.ProviderModel) []string {
	keys := []string{}
	for _, pm := range offerings {
		keys = append(keys, pm.ModelPublicID)
	}
	slices.Sort(keys)
	return slices.Compact(keys)
}

func lockOffering(ctx context.Context, r Repos, id uint) (*domainmodel.ProviderModel, error) {
	pm, err := loadOffering(ctx, r, id)
	if err != nil {
		return nil, err
	}
	if pm.ModelCatalogID == nil {
		if err := lockModelsOfKey(ctx, r, pm.ModelPublicID); err != nil {
			return nil, err
		}
		if err := r.Offerings.LockByModelKey(ctx, pm.ModelPublicID); err != nil {
			return nil, err
		}
		if pm, err = loadOffering(ctx, r, id); err != nil {
			return nil, err
		}
		if pm.ModelCatalogID != nil {
			return nil, conflict(ctx, "the offering gained a model while it was being changed; retry", "b4e1c7a2-5d93-4f08-a6c1-2e7f9d03b158")
		}
		return pm, nil
	}
	modelID := *pm.ModelCatalogID
	if err := lockKeyModels(ctx, r, modelID); err != nil {
		return nil, err
	}
	if pm, err = loadOffering(ctx, r, id); err != nil {
		return nil, err
	}
	if pm.ModelCatalogID == nil || *pm.ModelCatalogID != modelID {
		return nil, conflict(ctx, "the offering moved to another model while it was being changed; retry", "810b817b-978e-4674-96cb-28d55653a27a")
	}
	return pm, nil
}

type mirrorScope struct {
	targets    []uint
	inheritors bool
	projection bool
}

func sellEditScope(offeringID *uint, projection bool) mirrorScope {
	if offeringID != nil {
		return mirrorScope{targets: []uint{*offeringID}, projection: projection}
	}
	return mirrorScope{inheritors: true, projection: projection}
}

func (sc mirrorScope) includes(pm *domainmodel.ProviderModel, res offeringprice.Resolved) bool {
	for _, id := range sc.targets {
		if pm.ID == id {
			return true
		}
	}
	return sc.inheritors && !res.SellOverride && (sc.projection || pm.LegacyBillable())
}

func (s *Service) mirror(ctx context.Context, r Repos, m *domainmodel.ModelCatalog, createdBy *uint, reason string, scope mirrorScope, guard ...uint) ([]string, error) {
	all, err := offeringsOf(ctx, r, m.ID)
	if err != nil || len(all) == 0 {
		return nil, err
	}
	resolved, err := offeringprice.Load(ctx, r.Prices, all)
	if err != nil {
		return nil, err
	}
	for _, pm := range all {
		for _, id := range guard {
			if pm.ID == id && pm.Active && modelServed(m) && !resolved[pm.ID].SellPriced {
				return nil, conflict(ctx, "this would leave an active offering of a live model with no sell price; set a model default or an override first", "0fe0ac55-7e38-40de-90b1-f223cd4fc82c")
			}
		}
	}
	offerings := make([]*domainmodel.ProviderModel, 0, len(all))
	for _, pm := range all {
		if scope.includes(pm, resolved[pm.ID]) {
			offerings = append(offerings, pm)
		}
	}
	if len(offerings) == 0 {
		return nil, nil
	}
	ids := make([]uint, 0, len(offerings))
	for _, pm := range offerings {
		ids = append(ids, pm.ID)
	}
	openCosts, err := s.legacyOpenCosts(ctx, r, ids)
	if err != nil {
		return nil, err
	}
	var repriced []string
	for _, pm := range offerings {
		res := resolved[pm.ID]
		if !res.SellPriced {
			continue
		}
		changed, err := s.mirrorOffering(ctx, r, pm, res.Sell, openCosts[pm.ID], createdBy, reason)
		if err != nil {
			return nil, err
		}
		if changed {
			repriced = append(repriced, pm.ModelPublicID)
		}
	}
	return repriced, nil
}

func (s *Service) legacyOpenCosts(ctx context.Context, r Repos, ids []uint) (map[uint][]domainmodel.CostVersion, error) {
	if s.costEditsAllowed() || len(ids) == 0 {
		return nil, nil
	}
	return r.Prices.OpenCosts(ctx, ids)
}

func (s *Service) mirrorOffering(ctx context.Context, r Repos, pm *domainmodel.ProviderModel, sell domainmodel.Pricing, openCosts []domainmodel.CostVersion, createdBy *uint, reason string) (bool, error) {
	changed := domainmodel.PricingHash(pm.Pricing.Lines) != domainmodel.PricingHash(sell.Lines)
	if pm.PricingSource != domainmodel.PricingSourceManual || changed {
		if err := r.Offerings.SetPricingMirror(ctx, pm.ID, sell); err != nil {
			return false, err
		}
	}
	if s.costEditsAllowed() {
		return changed, nil
	}
	var legacy *domainmodel.CostVersion
	for i := range openCosts {
		if openCosts[i].Source == domainmodel.CostSourceLegacy {
			legacy = &openCosts[i]
		}
	}
	if legacy != nil && domainmodel.PricingHash(legacy.Price.Lines) == domainmodel.PricingHash(sell.Lines) {
		return changed, nil
	}
	if _, err := r.Prices.AppendCost(ctx, domainmodel.CostVersion{
		ProviderModelID: pm.ID, Price: sell, Source: domainmodel.CostSourceLegacy,
		CreatedBy: createdBy, Reason: reason,
	}); err != nil {
		return false, err
	}
	return changed, nil
}

func (s *Service) CreateModel(ctx context.Context, actorID string, in CreateModelInput) (*domainmodel.ModelCatalog, error) {
	if err := requireReason(ctx, in.Reason); err != nil {
		return nil, err
	}
	if in.PublicID == nil {
		return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation, "public_id is required", nil, "858138d7-a0cf-432e-913d-8e3ea0369541")
	}
	publicID := strings.TrimSpace(*in.PublicID)
	if err := validatePublicID(ctx, publicID); err != nil {
		return nil, err
	}
	if err := validateAttributes(ctx, in.ModelAttributes); err != nil {
		return nil, err
	}
	if in.DefaultPrice != nil {
		if err := ValidatePrice(ctx, *in.DefaultPrice); err != nil {
			return nil, err
		}
	}

	m := &domainmodel.ModelCatalog{}
	if in.DiscoveredModelID != nil {
		d, err := loadDiscovered(ctx, s.repos, *in.DiscoveredModelID)
		if err != nil {
			return nil, err
		}
		providers, err := s.providers.GetByIDs(ctx, []uint{d.ProviderID})
		if err != nil {
			return nil, platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to read the discovered row's provider")
		}
		m = domainmodel.CatalogFromDiscovered(providers[d.ProviderID], *d)
	}
	applyAttributes(m, in.ModelAttributes)
	m.PublicID = publicID
	if m.ModelDisplayName == "" {
		m.ModelDisplayName = publicID
	}
	m.OrganizationID = 0
	m.Status = domainmodel.ModelCatalogStatusUpdated
	inactive := false
	m.Active = &inactive

	createdBy := actorUserID(actorID)
	err := s.uow.Do(ctx, func(ctx context.Context, r Repos) error {
		if err := s.publicIDTaken(ctx, r, publicID, 0); err != nil {
			return err
		}
		if err := r.Catalogs.Create(ctx, m); err != nil {
			return err
		}
		if err := r.Catalogs.SetLifecycle(ctx, m.ID, domainmodel.LifecycleDraft); err != nil {
			return err
		}
		if in.DefaultPrice != nil {
			if _, err := r.Prices.AppendSell(ctx, domainmodel.SellPriceVersion{
				ModelCatalogID: m.ID, Price: normalizedPrice(*in.DefaultPrice), CreatedBy: createdBy, Reason: in.Reason,
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	m.Lifecycle = domainmodel.LifecycleDraft
	s.committed(ctx, actorID, ActionModelCreate, ResourceModel, m.ID, map[string]any{
		"public_id": publicID, "discovered_model_id": in.DiscoveredModelID, "default_price": in.DefaultPrice, "reason": in.Reason,
	})
	return m, nil
}

func (s *Service) UpdateModel(ctx context.Context, actorID string, modelID uint, a ModelAttributes, reason string) (*domainmodel.ModelCatalog, error) {
	if err := requireReason(ctx, reason); err != nil {
		return nil, err
	}
	if err := validateAttributes(ctx, a); err != nil {
		return nil, err
	}
	var newID string
	if a.PublicID != nil {
		newID = strings.TrimSpace(*a.PublicID)
		if err := validatePublicID(ctx, newID); err != nil {
			return nil, err
		}
	}
	var updated *domainmodel.ModelCatalog
	var oldID string
	err := s.uow.Do(ctx, func(ctx context.Context, r Repos) error {
		m, err := lockModel(ctx, r, modelID)
		if err != nil {
			return err
		}
		oldID = m.PublicID
		if a.PublicID != nil && newID != m.PublicID {
			if m.Lifecycle != domainmodel.LifecycleDraft {
				return conflict(ctx, "a model's public id cannot change once it has left draft", "b7672b7d-936d-45a3-88fb-77ac31784719")
			}
			if err := s.publicIDTaken(ctx, r, newID, m.ID); err != nil {
				return err
			}
			before, err := s.readRouting(ctx, r, m)
			if err != nil {
				return err
			}
			offerings := before.offerings
			if err := refuseCollidingKeys(ctx, offerings, newID); err != nil {
				return err
			}
			ids := make([]uint, 0, len(offerings))
			for _, pm := range offerings {
				ids = append(ids, pm.ID)
			}
			if err := r.Offerings.SetModelKey(ctx, ids, newID); err != nil {
				return platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to re-key the model's offerings")
			}
			if err := s.keepSurvivingRoutesBillable(ctx, r, before, keysOf(offerings), "renaming this model"); err != nil {
				return err
			}
			m.PublicID = newID
			if err := r.Catalogs.SetPublicID(ctx, m.ID, newID); err != nil {
				return platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to rename the model")
			}
		}
		applyAttributes(m, a)
		m.Status = domainmodel.ModelCatalogStatusUpdated
		cols := append(attributeColumns(a), domainmodel.ModelCatalogColumnStatus)
		if err := r.Catalogs.UpdateEditableColumns(ctx, m, cols); err != nil {
			return platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to update the model")
		}
		if slices.Contains(cols, domainmodel.ModelCatalogColumnDisplayName) {
			if _, err := r.Offerings.BatchUpdateModelDisplayName(ctx, domainmodel.ProviderModelFilter{ModelCatalogID: &m.ID}, m.ModelDisplayName); err != nil {
				return platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to rename the model's offerings")
			}
		}
		updated = m
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.committed(ctx, actorID, ActionModelUpdate, ResourceModel, modelID, map[string]any{
		"public_id": updated.PublicID, "previous_public_id": oldID, "reason": reason,
	})
	return updated, nil
}

func refuseCollidingKeys(ctx context.Context, offerings []*domainmodel.ProviderModel, newID string) error {
	byProvider := make(map[uint]*domainmodel.ProviderModel, len(offerings))
	for _, pm := range offerings {
		if prior, seen := byProvider[pm.ProviderID]; seen {
			return conflict(ctx, fmt.Sprintf(
				"offerings %d (%s) and %d (%s) of this model both come from provider %d, which can carry the model id %q once: delete one of them before renaming the model",
				prior.ID, prior.ModelPublicID, pm.ID, pm.ModelPublicID, pm.ProviderID, newID), "5d0e3c1a-8f27-4b6e-9a41-c2d7e8f0b315")
		}
		byProvider[pm.ProviderID] = pm
	}
	return nil
}

type GoLiveError struct {
	Blocks   []string
	Warnings []string
}

func (e *GoLiveError) Error() string {
	return "the model cannot go live: " + strings.Join(e.Blocks, "; ")
}

func (s *Service) ChangeLifecycle(ctx context.Context, actorID string, modelID uint, to domainmodel.Lifecycle, reason string) (*domainmodel.ModelCatalog, []string, error) {
	if err := requireReason(ctx, reason); err != nil {
		return nil, nil, err
	}
	if to != domainmodel.LifecycleLive && to != domainmodel.LifecycleRetired {
		return nil, nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation, "a model moves to live or retired", nil, "d88e8063-b3ec-4dee-95fd-1586a1648251")
	}
	var warnings []string
	var m *domainmodel.ModelCatalog
	var from domainmodel.Lifecycle
	err := s.uow.Do(ctx, func(ctx context.Context, r Repos) error {
		var err error
		if m, err = lockModel(ctx, r, modelID); err != nil {
			return err
		}
		from = m.Lifecycle
		if !domainmodel.CanTransition(from, to) {
			return conflict(ctx, fmt.Sprintf("a model cannot move from %s to %s", from, to), "1e667cf5-24bd-446c-bc64-195edf2fcf46")
		}
		if to == domainmodel.LifecycleLive {
			in, err := s.goLiveInput(ctx, r, m)
			if err != nil {
				return err
			}
			var blocks []string
			blocks, warnings = CheckGoLive(in)
			if len(blocks) > 0 {
				gl := &GoLiveError{Blocks: blocks, Warnings: warnings}
				return platformerrors.NewErrorWithContext(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeConflict,
					gl.Error(), gl, "f7c84e4e-7eb0-4279-8950-22f52ea79a46", map[string]any{"blocks": blocks, "warnings": warnings})
			}
			if s.offeringsMode() {
				ids := make([]uint, 0, len(in.Offerings))
				for _, pm := range in.Offerings {
					ids = append(ids, pm.ID)
				}
				if _, err := s.mirror(ctx, r, m, actorUserID(actorID), reason, mirrorScope{targets: ids, projection: true}); err != nil {
					return err
				}
			}
			return r.Catalogs.SetLifecycle(ctx, m.ID, to)
		}
		before, err := s.readRouting(ctx, r, m)
		if err != nil {
			return err
		}
		if err := r.Catalogs.SetLifecycle(ctx, m.ID, to); err != nil {
			return err
		}
		return s.keepSurvivingRoutesBillable(ctx, r, before, keysOf(before.offerings), "retiring this model")
	})
	if err != nil {
		return nil, nil, err
	}
	m.Lifecycle = to
	active := to == domainmodel.LifecycleLive
	m.Active = &active
	s.committed(ctx, actorID, ActionModelLifecycle, ResourceModel, modelID, map[string]any{
		"from": from, "to": to, "warnings": warnings, "reason": reason,
	})
	return m, warnings, nil
}

func (s *Service) goLiveInput(ctx context.Context, r Repos, m *domainmodel.ModelCatalog) (GoLiveInput, error) {
	offerings, err := offeringsOf(ctx, r, m.ID)
	if err != nil {
		return GoLiveInput{}, err
	}
	kr, err := s.readKeys(ctx, r, keysOf(offerings))
	if err != nil {
		return GoLiveInput{}, err
	}
	resolved, err := offeringprice.Load(ctx, r.Prices, offerings)
	if err != nil {
		return GoLiveInput{}, err
	}
	sells, err := r.Prices.OpenSells(ctx, []uint{m.ID})
	if err != nil {
		return GoLiveInput{}, err
	}
	hasDefault := false
	for _, v := range sells[m.ID] {
		if v.ProviderModelID == nil {
			hasDefault = true
		}
	}
	aliasTaken := false
	if s.aliases != nil {
		if _, aliasTaken, err = s.aliases.Resolve(ctx, m.PublicID); err != nil {
			return GoLiveInput{}, err
		}
	}
	routeTakenBy, err := routeTaken(ctx, r, m.PublicID, m.ID)
	if err != nil {
		return GoLiveInput{}, err
	}
	return GoLiveInput{Model: m, HasDefaultSell: hasDefault, Offerings: offerings, ProviderActive: kr.Active,
		Resolved: resolved, AliasTaken: aliasTaken, RouteTaken: routeTakenBy, LegacyAdmission: !s.costEditsAllowed(),
		KeyRows: kr.Rows, Listed: kr.Listed}, nil
}

func (s *Service) MapDiscovered(ctx context.Context, actorID string, modelID, discoveredID uint, active bool, reason string) (*domainmodel.ProviderModel, error) {
	if err := requireReason(ctx, reason); err != nil {
		return nil, err
	}
	publicID, err := s.newPublicID()
	if err != nil {
		return nil, platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to generate the offering's public id")
	}
	createdBy := actorUserID(actorID)
	var pm *domainmodel.ProviderModel
	err = s.uow.Do(ctx, func(ctx context.Context, r Repos) error {
		m, err := lockModel(ctx, r, modelID)
		if err != nil {
			return err
		}
		d, err := loadDiscovered(ctx, r, discoveredID)
		if err != nil {
			return err
		}
		if d.ProviderModelID != nil {
			return conflict(ctx, "the discovered model is already mapped", "0eb2a93b-cfbe-4da1-8009-545fb4d943f6")
		}
		providers, err := s.providers.GetByIDs(ctx, []uint{d.ProviderID})
		if err != nil {
			return platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to read the provider")
		}
		provider := providers[d.ProviderID]
		if provider == nil {
			return notFound(ctx, "provider", "9438cb53-b6b9-4b6a-9b27-486f35e5bbbc")
		}
		key := m.PublicID
		if err := refuseTakenRoute(ctx, r, key, m.ID); err != nil {
			return err
		}
		existing, err := r.Offerings.FindByFilter(ctx, domainmodel.ProviderModelFilter{ProviderID: &d.ProviderID, ModelPublicID: &key}, nil)
		if err != nil {
			return platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to check the provider's offerings")
		}
		if len(existing) > 0 {
			return conflict(ctx, "the provider already offers this model", "287d10bb-210a-4b7f-b514-0f8c0776af54")
		}
		deleted, err := r.Offerings.HasDeletedOffering(ctx, d.ProviderID, key)
		if err != nil {
			return err
		}
		if deleted {
			return conflict(ctx, "a deleted offering of this model on this provider still holds its place; it cannot be mapped again until that row is removed", "7cc29ec8-714f-4d4a-b2bd-cec4cb4b8dc7")
		}
		siblings, err := offeringsOf(ctx, r, m.ID)
		if err != nil {
			return err
		}
		var before *routing
		if active {
			if before, err = s.readRouting(ctx, r, m); err != nil {
				return err
			}
		}
		pm = domainmodel.OfferingFromDiscovered(provider, m, *d)
		pm.PublicID = publicID
		pm.Active = active
		if err := pm.Validate(); err != nil {
			return platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation, err.Error(), err, "9ae6270b-c0a7-467e-b1ab-81250b881bf0")
		}
		if err := r.Offerings.Create(ctx, pm); err != nil {
			return platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to create the offering")
		}
		if pos := lastPosition(siblings); pos != nil {
			if err := r.Offerings.SetRoutePositions(ctx, map[uint]*int{pm.ID: pos}); err != nil {
				return err
			}
			pm.RoutePosition = pos
		}
		claimed, err := r.Discovery.SetMapped(ctx, d.ID, pm.ID)
		if err != nil {
			return err
		}
		if !claimed {
			return conflict(ctx, "the discovered model was mapped meanwhile", "c5d0f6a9-3e41-4b7c-9a2e-6f81d4b0e7c3")
		}
		var guard []uint
		if active {
			guard = append(guard, pm.ID)
		}
		if _, err := s.mirror(ctx, r, m, createdBy, reason, mirrorScope{targets: []uint{pm.ID}}, guard...); err != nil {
			return err
		}
		return s.keepRoutedBillable(ctx, r, before, []string{key}, "mapping this offering as active")
	})
	if err != nil {
		return nil, err
	}
	s.committed(ctx, actorID, ActionOfferingMap, ResourceOffering, pm.ID, map[string]any{
		"model_id": modelID, "discovered_model_id": discoveredID, "active": active, "reason": reason,
	})
	return pm, nil
}

func (s *Service) RemapDiscovered(ctx context.Context, actorID string, modelID, discoveredID, offeringID uint, reason string) (*domainmodel.ProviderModel, error) {
	if err := requireReason(ctx, reason); err != nil {
		return nil, err
	}
	var pm *domainmodel.ProviderModel
	var previous string
	err := s.uow.Do(ctx, func(ctx context.Context, r Repos) error {
		m, err := lockModel(ctx, r, modelID)
		if err != nil {
			return err
		}
		d, err := loadDiscovered(ctx, r, discoveredID)
		if err != nil {
			return err
		}
		if d.ProviderModelID != nil {
			return conflict(ctx, "the discovered model is already mapped", "3f0b6c2e-9a47-4d18-b5e3-71c8d2a6f094")
		}
		if pm, err = loadOffering(ctx, r, offeringID); err != nil {
			return err
		}
		if pm.ModelCatalogID == nil || *pm.ModelCatalogID != modelID {
			return notFound(ctx, "offering of this model", "a8e51d3c-6b20-4f97-8c14-d0b7e2f9a635")
		}
		if pm.ProviderID != d.ProviderID {
			return platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation,
				"the discovered model and the offering are on different providers", nil, "c27e9f41-5d83-4a06-b1f8-6e3a9d0c47b2")
		}
		before, err := s.readRouting(ctx, r, m)
		if err != nil {
			return err
		}
		previous = pm.ProviderOriginalModelID
		if err := r.Offerings.SetUpstreamModelID(ctx, pm.ID, d.UpstreamModelID); err != nil {
			return err
		}
		pm.ProviderOriginalModelID = d.UpstreamModelID
		if pm.MissedSyncs != 0 {
			if err := r.Offerings.SetMissedSyncs(ctx, map[uint]int{pm.ID: 0}); err != nil {
				return err
			}
			pm.MissedSyncs = 0
		}
		if err := r.Discovery.UnmapOffering(ctx, pm.ID); err != nil {
			return err
		}
		claimed, err := r.Discovery.SetMapped(ctx, d.ID, pm.ID)
		if err != nil {
			return err
		}
		if !claimed {
			return conflict(ctx, "the discovered model was mapped meanwhile", "5e9a2d07-c4b1-4836-9f2e-a07d3c6b18e5")
		}
		return s.keepRoutedBillable(ctx, r, before, []string{pm.ModelPublicID}, "remapping this offering")
	})
	if err != nil {
		return nil, err
	}
	s.committed(ctx, actorID, ActionOfferingRemap, ResourceOffering, pm.ID, map[string]any{
		"model_id": modelID, "discovered_model_id": discoveredID, "from_upstream_model_id": previous,
		"to_upstream_model_id": pm.ProviderOriginalModelID, "reason": reason,
	})
	return pm, nil
}

func lastPosition(siblings []*domainmodel.ProviderModel) *int {
	highest := 0
	for _, pm := range siblings {
		if pm.RoutePosition == nil {
			return nil
		}
		if *pm.RoutePosition > highest {
			highest = *pm.RoutePosition
		}
	}
	next := highest + 1
	return &next
}

func (s *Service) UpdateOffering(ctx context.Context, actorID string, offeringID uint, ch OfferingChange, reason string) (*domainmodel.ProviderModel, error) {
	if err := requireReason(ctx, reason); err != nil {
		return nil, err
	}
	if ch.Active == nil && ch.Paused == nil && ch.TokenLimits == nil {
		return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation, "nothing to change: set active, paused or token_limits", nil, "a6922928-88e4-4556-95d8-ee586c3d310f")
	}
	if ch.TokenLimits != nil && (ch.TokenLimits.ContextLength < 0 || ch.TokenLimits.MaxCompletionTokens < 0) {
		return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation, "token limits cannot be negative", nil, "d3ae51be-5a7e-4c76-8855-fdcb6f598b1c")
	}
	createdBy := actorUserID(actorID)
	var pm *domainmodel.ProviderModel
	var before domainmodel.ProviderModel
	err := s.uow.Do(ctx, func(ctx context.Context, r Repos) error {
		var err error
		if pm, err = lockOffering(ctx, r, offeringID); err != nil {
			return err
		}
		if err := requireUpstream(ctx, pm, ch.ExpectedUpstreamModelID); err != nil {
			return err
		}
		before = *pm
		deactivates := ch.Active != nil && !*ch.Active && pm.Active
		pauses := ch.Paused != nil && *ch.Paused && pm.PausedAt == nil
		if deactivates || pauses {
			rt, err := s.offeringRouting(ctx, r, pm)
			if err != nil {
				return err
			}
			var deactivated uint
			if deactivates {
				deactivated = pm.ID
			}
			key := pm.ModelPublicID
			if rt != nil && s.offeringsMode() {
				if rt.Routed(key, 0) != nil && rt.Routed(key, pm.ID) == nil {
					return conflict(ctx, "no other eligible offering serves this routing name on a live model; retire the model or make another offering eligible first", "5f39c777-03e1-4b41-ac57-065a1834ddc5")
				}
				if rt.pricedRoutable(key, 0) && !rt.pricedRoutable(key, pm.ID) {
					return conflict(ctx, "no other eligible offering of this routing name has the sell and cost versions PRICE_SOURCE=offerings routes by; price another offering or make one eligible first", "2c8e5f17-9a43-4d6b-b0e1-7f3a6d92c5e8")
				}
			} else if rt != nil && domainmodel.AdmissionBillable(rt.Routed(key, 0), rt.RateRows(key, 0)) {
				if next := rt.Routed(key, pm.ID); next == nil {
					return conflict(ctx, fmt.Sprintf("no other eligible offering serves this routing name on a live model with a billing price (%s); retire the model or make another such offering eligible first", pm.ServedDialect().RequiredUnits()), "ea4580dd-d3b5-493d-8902-e33a20637e0a")
				} else if !domainmodel.AdmissionBillable(next, rt.RateRows(key, deactivated)) {
					return conflict(ctx, fmt.Sprintf("without this offering, routing would send this routing name on a live model to offering %d (%s), which has no billing price for every unit admission requires (%s); price that offering or pause it first", next.ID, next.ProviderOriginalModelID, next.ServedDialect().RequiredUnits()), "b7e0c4d2-58a1-4f9e-a316-2c8d9e47f0b5")
				}
			}
		}

		activates := ch.Active != nil && *ch.Active && !pm.Active
		resumes := ch.Paused != nil && !*ch.Paused && pm.PausedAt != nil
		var served *domainmodel.ModelCatalog
		var routedBefore *routing
		if (activates || resumes) && pm.ModelCatalogID != nil {
			if served, err = loadModel(ctx, r, *pm.ModelCatalogID); err != nil {
				return err
			}
			if routedBefore, err = s.readRouting(ctx, r, served); err != nil {
				return err
			}
		} else if activates || resumes {
			if routedBefore, err = s.readUnlinkedRouting(ctx, r, pm.ID); err != nil {
				return err
			}
		}
		if ch.Active != nil && *ch.Active != pm.Active {
			if err := r.Offerings.SetActive(ctx, pm.ID, *ch.Active); err != nil {
				return err
			}
			pm.Active = *ch.Active
		}
		if ch.TokenLimits != nil {
			limits := *ch.TokenLimits
			pm.TokenLimits = &limits
			if err := r.Offerings.UpdateEditableColumns(ctx, pm, []string{domainmodel.ProviderModelColumnTokenLimits}); err != nil {
				return platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to update the offering")
			}
		}
		if ch.Paused != nil {
			switch {
			case *ch.Paused && pm.PausedAt == nil:
				at := s.now().UTC()
				if err := r.Offerings.Pause(ctx, pm.ID, domainmodel.PausedReasonAdmin, at); err != nil {
					return err
				}
				pm.PausedAt, pm.PausedReason = &at, domainmodel.PausedReasonAdmin
			case *ch.Paused && pm.PausedReason != domainmodel.PausedReasonAdmin:
				if err := r.Offerings.Pause(ctx, pm.ID, domainmodel.PausedReasonAdmin, *pm.PausedAt); err != nil {
					return err
				}
				pm.PausedReason = domainmodel.PausedReasonAdmin
			case !*ch.Paused && pm.PausedAt != nil:
				if err := r.Offerings.Resume(ctx, pm.ID); err != nil {
					return err
				}
				pm.PausedAt, pm.PausedReason = nil, ""
				if pm.MissedSyncs != 0 {
					if err := r.Offerings.SetMissedSyncs(ctx, map[uint]int{pm.ID: 0}); err != nil {
						return err
					}
					pm.MissedSyncs = 0
				}
			}
		}
		if activates && served != nil {
			if _, err := s.mirror(ctx, r, served, createdBy, reason, mirrorScope{targets: []uint{pm.ID}}, pm.ID); err != nil {
				return err
			}
		}
		if routedBefore != nil {
			change := "resuming this offering"
			if activates {
				change = "activating this offering"
			}
			if err := s.keepRoutedBillable(ctx, r, routedBefore, []string{pm.ModelPublicID}, change); err != nil {
				return err
			}
		}
		pm, err = loadOffering(ctx, r, offeringID)
		return err
	})
	if err != nil {
		return nil, err
	}
	s.committed(ctx, actorID, ActionOfferingUpdate, ResourceOffering, offeringID, map[string]any{
		"active": ch.Active, "paused": ch.Paused, "token_limits": ch.TokenLimits,
		"was_active": before.Active, "was_paused": before.PausedAt != nil, "reason": reason,
	})
	return pm, nil
}

type FirstOffering struct {
	OfferingID uint
	Sell       domainmodel.Pricing
	SellPriced bool
}

type ReorderResult struct {
	Offerings []*domainmodel.ProviderModel
	Before    *FirstOffering
	After     *FirstOffering
}

func firstEligible(offerings []*domainmodel.ProviderModel, active map[uint]bool, resolved map[uint]offeringprice.Resolved) *FirstOffering {
	ordered := append([]*domainmodel.ProviderModel{}, offerings...)
	SortByRoute(ordered)
	for _, pm := range ordered {
		if pm.Eligible() && active[pm.ProviderID] {
			r := resolved[pm.ID]
			return &FirstOffering{OfferingID: pm.ID, Sell: r.Sell, SellPriced: r.SellPriced}
		}
	}
	return nil
}

func (s *Service) Reorder(ctx context.Context, actorID string, modelID uint, offeringIDs []uint, reason string) (*ReorderResult, error) {
	if err := requireReason(ctx, reason); err != nil {
		return nil, err
	}
	var res ReorderResult
	err := s.uow.Do(ctx, func(ctx context.Context, r Repos) error {
		m, err := lockModel(ctx, r, modelID)
		if err != nil {
			return err
		}
		offerings, err := offeringsOf(ctx, r, m.ID)
		if err != nil {
			return err
		}
		if !isPermutation(offerings, offeringIDs) {
			return platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation,
				"offering_ids must list every offering of the model exactly once", nil, "253161d4-a11b-420a-8ed1-0024d874507d")
		}
		_, active, err := s.providerActive(ctx, offerings)
		if err != nil {
			return err
		}
		resolved, err := offeringprice.Load(ctx, r.Prices, offerings)
		if err != nil {
			return err
		}
		res.Before = firstEligible(offerings, active, resolved)
		positions := make(map[uint]*int, len(offeringIDs))
		for i, id := range offeringIDs {
			pos := i + 1
			positions[id] = &pos
		}
		if err := r.Offerings.SetRoutePositions(ctx, positions); err != nil {
			return err
		}
		for _, pm := range offerings {
			pm.RoutePosition = positions[pm.ID]
		}
		SortByRoute(offerings)
		res.Offerings = offerings
		res.After = firstEligible(offerings, active, resolved)
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.committed(ctx, actorID, ActionOfferingReorder, ResourceModel, modelID, map[string]any{
		"offering_ids": offeringIDs, "reason": reason,
	})
	return &res, nil
}

func isPermutation(offerings []*domainmodel.ProviderModel, ids []uint) bool {
	if len(ids) != len(offerings) {
		return false
	}
	want := map[uint]bool{}
	for _, pm := range offerings {
		want[pm.ID] = true
	}
	for _, id := range ids {
		if !want[id] {
			return false
		}
		delete(want, id)
	}
	return len(want) == 0
}

func (s *Service) AppendSellPrice(ctx context.Context, actorID string, modelID uint, offeringID *uint, price domainmodel.Pricing, reason string) (*domainmodel.SellPriceVersion, error) {
	return s.AppendSellPriceIfOpen(ctx, actorID, modelID, offeringID, nil, nil, price, reason)
}

func (s *Service) AppendSellPriceIfOpen(ctx context.Context, actorID string, modelID uint, offeringID, expectedOpenVersionID *uint, expectedUpstream *string, price domainmodel.Pricing, reason string) (*domainmodel.SellPriceVersion, error) {
	if err := requireReason(ctx, reason); err != nil {
		return nil, err
	}
	if expectedUpstream != nil && offeringID == nil {
		return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation,
			"expected_upstream_model_id needs offering_id: a model default has no upstream model", nil, "7a2f9c51-e0d4-4b83-96a1-c5d8e3b20f47")
	}
	if err := ValidatePrice(ctx, price); err != nil {
		return nil, err
	}
	createdBy := actorUserID(actorID)
	var v domainmodel.SellPriceVersion
	err := s.uow.Do(ctx, func(ctx context.Context, r Repos) error {
		m, err := lockModel(ctx, r, modelID)
		if err != nil {
			return err
		}
		if offeringID != nil {
			pm, err := loadOffering(ctx, r, *offeringID)
			if err != nil {
				return err
			}
			if pm.ModelCatalogID == nil || *pm.ModelCatalogID != m.ID {
				return notFound(ctx, "offering of this model", "149c4024-bbdb-46ef-addd-3203509c3704")
			}
			if err := requireUpstream(ctx, pm, expectedUpstream); err != nil {
				return err
			}
		}
		if err := requireOpenSellVersion(ctx, r, m.ID, offeringID, expectedOpenVersionID); err != nil {
			return err
		}
		before, err := s.readRouting(ctx, r, m)
		if err != nil {
			return err
		}
		if v, err = r.Prices.AppendSell(ctx, domainmodel.SellPriceVersion{
			ModelCatalogID: m.ID, ProviderModelID: offeringID, Price: normalizedPrice(price), CreatedBy: createdBy, Reason: reason,
		}); err != nil {
			return err
		}
		repriced, err := s.mirror(ctx, r, m, createdBy, reason, sellEditScope(offeringID, s.offeringsMode()))
		if err != nil {
			return err
		}
		return s.keepRoutedBillable(ctx, r, before, repriced, "this price")
	})
	if err != nil {
		return nil, err
	}
	s.committed(ctx, actorID, ActionSellPriceAppend, ResourceModel, modelID, map[string]any{
		"offering_id": offeringID, "price": price, "version_id": v.ID, "reason": reason,
	})
	return &v, nil
}

type routing struct {
	offerings []*domainmodel.ProviderModel
	*domainmodel.KeyRouting
	model   *domainmodel.ModelCatalog
	noModel uint
	prices  map[uint]offeringprice.Resolved
}

func (s *Service) offeringsMode() bool { return s.costEditsAllowed() }

func (s *Service) withPrices(ctx context.Context, r Repos, rt *routing) (*routing, error) {
	if !s.offeringsMode() || rt == nil {
		return rt, nil
	}
	rows := []*domainmodel.ProviderModel{}
	seen := map[uint]bool{}
	for _, keyed := range rt.Rows {
		for _, row := range keyed {
			if !seen[row.ID] {
				seen[row.ID] = true
				rows = append(rows, row)
			}
		}
	}
	prices, err := offeringprice.Load(ctx, r.Prices, rows)
	if err != nil {
		return nil, err
	}
	rt.prices = prices
	return rt, nil
}

func (rt *routing) routable(key string) []*domainmodel.ProviderModel {
	out := []*domainmodel.ProviderModel{}
	for _, row := range rt.Candidates(key) {
		if row.Eligible() && rt.Active[row.ProviderID] {
			out = append(out, row)
		}
	}
	return out
}

func (rt *routing) pricedRoutable(key string, except uint) bool {
	for _, row := range rt.routable(key) {
		if row.ID != except && pricesource.Priced(row, rt.prices[row.ID]) {
			return true
		}
	}
	return false
}

func (s *Service) checkOfferingsPriced(ctx context.Context, prior, after *routing, priorPrices map[uint]offeringprice.Resolved, keys []string, change string) error {
	for _, key := range keys {
		now := after.routable(key)
		bad := map[uint]bool{}
		for _, row := range prior.routable(key) {
			if len(pricesource.Problems(row, priorPrices[row.ID])) > 0 {
				bad[row.ID] = true
			}
		}
		for _, row := range now {
			problems := pricesource.Problems(row, after.prices[row.ID])
			if len(problems) > 0 && !bad[row.ID] {
				return conflict(ctx, fmt.Sprintf("%s would leave offering %d (%s) routable for %q without the prices PRICE_SOURCE=offerings charges and costs it at: %s", change, row.ID, row.ProviderOriginalModelID, key, strings.Join(problems, "; ")), "9e41b6a3-2f07-4c8d-a5e2-71d3c0b8f946")
			}
		}
	}
	return nil
}

func (rt *routing) own(into map[uint]bool) map[uint]bool {
	for _, pm := range rt.offerings {
		into[pm.ID] = true
	}
	return into
}

func (s *Service) readRouting(ctx context.Context, r Repos, m *domainmodel.ModelCatalog, also ...string) (*routing, error) {
	offerings, err := offeringsOf(ctx, r, m.ID)
	if err != nil {
		return nil, err
	}
	keys := append(keysOf(offerings), also...)
	slices.Sort(keys)
	kr, err := s.readKeys(ctx, r, slices.Compact(keys))
	if err != nil {
		return nil, err
	}
	return s.withPrices(ctx, r, &routing{offerings: offerings, KeyRouting: kr, model: m})
}

func (s *Service) readUnlinkedRouting(ctx context.Context, r Repos, id uint) (*routing, error) {
	pm, err := loadOffering(ctx, r, id)
	if err != nil {
		return nil, err
	}
	kr, err := s.readKeys(ctx, r, []string{pm.ModelPublicID})
	if err != nil {
		return nil, err
	}
	return s.withPrices(ctx, r, &routing{offerings: []*domainmodel.ProviderModel{pm}, KeyRouting: kr, noModel: id})
}

func (s *Service) offeringRouting(ctx context.Context, r Repos, pm *domainmodel.ProviderModel) (*routing, error) {
	if pm.ModelCatalogID == nil {
		return s.readUnlinkedRouting(ctx, r, pm.ID)
	}
	m, err := loadModel(ctx, r, *pm.ModelCatalogID)
	if err != nil {
		return nil, err
	}
	return s.readRouting(ctx, r, m)
}

func (s *Service) reread(ctx context.Context, r Repos, rt *routing, keys []string) (*routing, error) {
	if rt.model == nil {
		return s.readUnlinkedRouting(ctx, r, rt.noModel)
	}
	return s.readRouting(ctx, r, rt.model, keys...)
}

func (s *Service) readKeys(ctx context.Context, r Repos, keys []string) (*domainmodel.KeyRouting, error) {
	var providers domainmodel.ProviderActiveReader
	if s.providers != nil {
		providers = s.providers
	}
	return domainmodel.ReadKeyRouting(ctx, r.Offerings, r.Catalogs, providers, keys)
}

func beforeView(before, after *routing, own map[uint]bool) *routing {
	kr := &domainmodel.KeyRouting{Rows: map[string][]*domainmodel.ProviderModel{}, Active: map[uint]bool{}, Listed: map[uint]bool{}}
	view := &routing{offerings: before.offerings, KeyRouting: kr, model: before.model, noModel: before.noModel}
	for _, src := range []*routing{before, after} {
		for id, on := range src.Active {
			kr.Active[id] = on
		}
		for id, on := range src.Listed {
			kr.Listed[id] = on
		}
	}
	for key, rows := range before.Rows {
		for _, row := range rows {
			if own[row.ID] {
				kr.Rows[key] = append(kr.Rows[key], row)
			}
		}
	}
	for key, rows := range after.Rows {
		for _, row := range rows {
			if !own[row.ID] {
				kr.Rows[key] = append(kr.Rows[key], row)
			}
		}
	}
	return view
}

func (s *Service) keepRoutedBillable(ctx context.Context, r Repos, before *routing, keys []string, change string) error {
	return s.checkRoutedBillable(ctx, r, before, keys, change, false)
}

func (s *Service) keepSurvivingRoutesBillable(ctx context.Context, r Repos, before *routing, keys []string, change string) error {
	return s.checkRoutedBillable(ctx, r, before, keys, change, true)
}

func (s *Service) checkRoutedBillable(ctx context.Context, r Repos, before *routing, keys []string, change string, withdrawn bool) error {
	if before == nil {
		return nil
	}
	keys = slices.Clone(keys)
	if s.offeringsMode() {
		keys = append(keys, keysOf(before.offerings)...)
	}
	if len(keys) == 0 {
		return nil
	}
	after, err := s.reread(ctx, r, before, keys)
	if err != nil || after == nil {
		return err
	}
	own := after.own(before.own(map[uint]bool{}))
	prior := beforeView(before, after, own)
	slices.Sort(keys)
	keys = slices.Compact(keys)
	if s.offeringsMode() {
		priorPrices := map[uint]offeringprice.Resolved{}
		for id, res := range after.prices {
			if !own[id] {
				priorPrices[id] = res
			}
		}
		for id, res := range before.prices {
			if own[id] {
				priorPrices[id] = res
			}
		}
		return s.checkOfferingsPriced(ctx, prior, after, priorPrices, keys, change)
	}
	for _, key := range keys {
		prev := prior.Routed(key, 0)
		if !domainmodel.AdmissionBillable(prev, prior.RateRows(key, 0)) {
			continue
		}
		routed := after.Routed(key, 0)
		if routed == nil && withdrawn {
			continue
		}
		if routed == nil {
			return conflict(ctx, fmt.Sprintf("%s would leave no eligible offering of the live model that prices every unit admission requires for %q (%s); price those units or make another such offering eligible first", change, key, prev.ServedDialect().RequiredUnits()), "e6b2a9d4-1f73-4c58-9b0e-3d7a5c81f246")
		}
		if !domainmodel.AdmissionBillable(routed, after.RateRows(key, 0)) {
			return conflict(ctx, fmt.Sprintf("%s would route %q on the live model to offering %d (%s), which then has no billing price for every unit admission requires (%s), neither its own nor, when it has none, the model-wide rate of %q; price those units or pause that offering first", change, key, routed.ID, routed.ProviderOriginalModelID, routed.ServedDialect().RequiredUnits(), key), "3c9a7e15-d0b4-4a62-8f17-6e2b5d9c04a8")
		}
	}
	return nil
}

func openSellVersionID(ctx context.Context, r Repos, modelID uint, offeringID *uint) (uint, error) {
	sells, err := r.Prices.OpenSells(ctx, []uint{modelID})
	if err != nil {
		return 0, err
	}
	for _, v := range sells[modelID] {
		if offeringID == nil && v.ProviderModelID == nil {
			return v.ID, nil
		}
		if offeringID != nil && v.ProviderModelID != nil && *v.ProviderModelID == *offeringID {
			return v.ID, nil
		}
	}
	return 0, nil
}

func requireOpenSellVersion(ctx context.Context, r Repos, modelID uint, offeringID, expected *uint) error {
	if expected == nil {
		return nil
	}
	open, err := openSellVersionID(ctx, r, modelID, offeringID)
	if err != nil {
		return err
	}
	if open != *expected {
		return errStaleSellPrice(ctx)
	}
	return nil
}

func errStaleSellPrice(ctx context.Context) error {
	return conflict(ctx, "the sell price changed since it was read; reload and try again", "5d0f8a3e-7c41-4b9e-a2d6-91e3f0b4c8a7")
}

const ErrStaleUpstreamCode = "e1c7a4f2-9b38-4d65-8a0e-3f52d6b9c871"

func requireUpstream(ctx context.Context, pm *domainmodel.ProviderModel, expected *string) error {
	if expected == nil || pm.ProviderOriginalModelID == *expected {
		return nil
	}
	return conflict(ctx, fmt.Sprintf("offering %d now forwards to upstream model %q, not %q; reload and try again",
		pm.ID, pm.ProviderOriginalModelID, *expected), ErrStaleUpstreamCode)
}

func (s *Service) CloseSellOverride(ctx context.Context, actorID string, offeringID uint, reason string) (*domainmodel.ProviderModel, error) {
	return s.CloseSellOverrideIfOpen(ctx, actorID, offeringID, nil, reason)
}

func (s *Service) CloseSellOverrideIfOpen(ctx context.Context, actorID string, offeringID uint, expectedOpenVersionID *uint, reason string) (*domainmodel.ProviderModel, error) {
	if err := requireReason(ctx, reason); err != nil {
		return nil, err
	}
	createdBy := actorUserID(actorID)
	var pm *domainmodel.ProviderModel
	err := s.uow.Do(ctx, func(ctx context.Context, r Repos) error {
		var err error
		if pm, err = lockOffering(ctx, r, offeringID); err != nil {
			return err
		}
		if pm.ModelCatalogID == nil {
			return conflict(ctx, "the offering has no sell price override", "6485f2eb-5e85-4205-9a6d-481fba30f93a")
		}
		m, err := loadModel(ctx, r, *pm.ModelCatalogID)
		if err != nil {
			return err
		}
		id := pm.ID
		if err := requireOpenSellVersion(ctx, r, m.ID, &id, expectedOpenVersionID); err != nil {
			return err
		}
		before, err := s.readRouting(ctx, r, m)
		if err != nil {
			return err
		}
		if err := r.Prices.CloseSell(ctx, *pm.ModelCatalogID, &id, createdBy, reason); err != nil {
			if errors.Is(err, domainmodel.ErrNoOpenVersion) {
				return conflict(ctx, "the offering has no sell price override", "23408756-b937-4208-a8f1-6abd584c96c0")
			}
			return err
		}
		repriced, err := s.mirror(ctx, r, m, createdBy, reason, mirrorScope{targets: []uint{pm.ID}}, pm.ID)
		if err != nil {
			return err
		}
		if err := s.keepRoutedBillable(ctx, r, before, repriced, "this price"); err != nil {
			return err
		}
		pm, err = loadOffering(ctx, r, offeringID)
		return err
	})
	if err != nil {
		return nil, err
	}
	s.committed(ctx, actorID, ActionSellOverrideClose, ResourceOffering, offeringID, map[string]any{"reason": reason})
	return pm, nil
}

func (s *Service) SetUnlinkedOfferingPrice(ctx context.Context, actorID string, offeringID uint, expected domainmodel.Pricing, expectedUpstream *string, price domainmodel.Pricing, reason string) (*domainmodel.ProviderModel, error) {
	if err := requireReason(ctx, reason); err != nil {
		return nil, err
	}
	if err := ValidatePrice(ctx, price); err != nil {
		return nil, err
	}
	createdBy := actorUserID(actorID)
	var pm *domainmodel.ProviderModel
	err := s.uow.Do(ctx, func(ctx context.Context, r Repos) error {
		var err error
		if pm, err = lockOffering(ctx, r, offeringID); err != nil {
			return err
		}
		if pm.ModelCatalogID != nil {
			return conflict(ctx, fmt.Sprintf("the offering belongs to model %d: set its price there, as the model's sell price or an override", *pm.ModelCatalogID), "c2d84f61-3a7e-4b95-8e10-5f9a6b7d2c43")
		}
		if err := requireUpstream(ctx, pm, expectedUpstream); err != nil {
			return err
		}
		if domainmodel.PricingHash(pm.Pricing.Lines) != domainmodel.PricingHash(expected.Lines) {
			return errStaleSellPrice(ctx)
		}
		before, err := s.readUnlinkedRouting(ctx, r, pm.ID)
		if err != nil {
			return err
		}
		openCosts, err := s.legacyOpenCosts(ctx, r, []uint{pm.ID})
		if err != nil {
			return err
		}
		changed, err := s.mirrorOffering(ctx, r, pm, normalizedPrice(price), openCosts[pm.ID], createdBy, reason)
		if err != nil {
			return err
		}
		if changed {
			if err := s.keepRoutedBillable(ctx, r, before, []string{pm.ModelPublicID}, "this price"); err != nil {
				return err
			}
		}
		pm, err = loadOffering(ctx, r, offeringID)
		return err
	})
	if err != nil {
		return nil, err
	}
	s.committed(ctx, actorID, ActionOfferingPriceSet, ResourceOffering, offeringID, map[string]any{"price": price, "reason": reason})
	return pm, nil
}

func priceChangedRow(ctx context.Context, r Repos, providerID, discoveredID uint) (*domainmodel.InboxRow, error) {
	rows, err := r.Discovery.ListView(ctx, domainmodel.InboxViewPriceChanged, &providerID)
	if err != nil {
		return nil, err
	}
	for i := range rows {
		if rows[i].ID == discoveredID {
			return &rows[i], nil
		}
	}
	return nil, nil
}

func openManualCostID(row *domainmodel.InboxRow) *uint {
	if row.EffectiveCost == nil || row.EffectiveCost.Source != domainmodel.CostSourceManual {
		return nil
	}
	return &row.EffectiveCost.ID
}

type SeenCosts struct {
	SyncedCostID    *uint
	EffectiveCostID *uint
}

func (seen SeenCosts) matches(row *domainmodel.InboxRow) bool {
	if seen.SyncedCostID != nil && (row.NewestSyncedCost == nil || row.NewestSyncedCost.ID != *seen.SyncedCostID) {
		return false
	}
	if seen.EffectiveCostID != nil && (row.EffectiveCost == nil || row.EffectiveCost.ID != *seen.EffectiveCostID) {
		return false
	}
	return true
}

func sameUintPtr(a, b *uint) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}

func (s *Service) refuseBeforeCutover(ctx context.Context) error {
	if !s.costEditsAllowed() {
		return conflict(ctx, "costs are edited separately only once prices come from offerings (PRICE_SOURCE=offerings); until then cost follows the sell price", "8b10a12b-e348-4b6c-b940-bf51342117ea")
	}
	return nil
}

func (s *Service) AppendManualCost(ctx context.Context, actorID string, offeringID uint, price domainmodel.Pricing, reason string) (*domainmodel.CostVersion, error) {
	if err := requireReason(ctx, reason); err != nil {
		return nil, err
	}
	if err := ValidatePrice(ctx, price); err != nil {
		return nil, err
	}
	if _, err := loadOffering(ctx, s.repos, offeringID); err != nil {
		return nil, err
	}
	if err := s.refuseBeforeCutover(ctx); err != nil {
		return nil, err
	}
	var v domainmodel.CostVersion
	err := s.uow.Do(ctx, func(ctx context.Context, r Repos) error {
		if _, err := lockOffering(ctx, r, offeringID); err != nil {
			return err
		}
		var err error
		v, err = r.Prices.AppendCost(ctx, domainmodel.CostVersion{
			ProviderModelID: offeringID, Price: normalizedPrice(price), Source: domainmodel.CostSourceManual,
			CreatedBy: actorUserID(actorID), Reason: reason,
		})
		return err
	})
	if err != nil {
		return nil, err
	}
	s.committed(ctx, actorID, ActionCostAppend, ResourceOffering, offeringID, map[string]any{"price": price, "version_id": v.ID, "reason": reason})
	return &v, nil
}

func (s *Service) RevertCostToSynced(ctx context.Context, actorID string, offeringID uint, reason string) (*domainmodel.ProviderModel, error) {
	if err := requireReason(ctx, reason); err != nil {
		return nil, err
	}
	pm, err := loadOffering(ctx, s.repos, offeringID)
	if err != nil {
		return nil, err
	}
	if err := s.refuseBeforeCutover(ctx); err != nil {
		return nil, err
	}
	err = s.uow.Do(ctx, func(ctx context.Context, r Repos) error {
		locked, err := lockOffering(ctx, r, offeringID)
		if err != nil {
			return err
		}
		before, err := s.offeringRouting(ctx, r, locked)
		if err != nil {
			return err
		}
		if err := r.Prices.CloseCost(ctx, offeringID, domainmodel.CostSourceManual, actorUserID(actorID), reason); err != nil {
			if errors.Is(err, domainmodel.ErrNoOpenVersion) {
				return conflict(ctx, "the offering has no manual cost", "8b279558-3c79-47f2-8c6c-04529cf0b292")
			}
			return err
		}
		return s.keepRoutedBillable(ctx, r, before, []string{locked.ModelPublicID}, "reverting this cost")
	})
	if err != nil {
		return nil, err
	}
	s.committed(ctx, actorID, ActionCostRevert, ResourceOffering, offeringID, map[string]any{"reason": reason})
	return pm, nil
}

func (s *Service) IgnoreDiscovered(ctx context.Context, actorID string, discoveredID uint, reason string) (*domainmodel.DiscoveredModel, error) {
	if err := requireReason(ctx, reason); err != nil {
		return nil, err
	}
	var d *domainmodel.DiscoveredModel
	already := false
	err := s.uow.Do(ctx, func(ctx context.Context, r Repos) error {
		changed, err := r.Discovery.SetIgnored(ctx, discoveredID)
		if err != nil {
			return err
		}
		already = !changed
		d, err = loadDiscovered(ctx, r, discoveredID)
		return err
	})
	if err != nil {
		return nil, err
	}
	if already {
		return d, nil
	}
	s.committed(ctx, actorID, ActionDiscoveredIgnore, ResourceDiscovered, discoveredID, map[string]any{"reason": reason})
	return d, nil
}

func (s *Service) DecideCost(ctx context.Context, actorID string, discoveredID uint, accept bool, seen SeenCosts, reason string) (*domainmodel.DiscoveredModel, error) {
	if err := requireReason(ctx, reason); err != nil {
		return nil, err
	}
	d, err := loadDiscovered(ctx, s.repos, discoveredID)
	if err != nil {
		return nil, err
	}
	row, err := priceChangedRow(ctx, s.repos, d.ProviderID, discoveredID)
	if err != nil {
		return nil, err
	}
	if row == nil || row.NewestSyncedCost == nil || row.ProviderModelID == nil {
		return nil, conflict(ctx, "there is no price change to decide on", "6687c171-ed97-46ce-bf0e-3aff4b526f24")
	}
	if accept {
		if err := s.refuseBeforeCutover(ctx); err != nil {
			return nil, err
		}
	}
	err = s.uow.Do(ctx, func(ctx context.Context, r Repos) error {
		if _, err := lockOffering(ctx, r, *row.ProviderModelID); err != nil {
			return err
		}
		cur, err := priceChangedRow(ctx, r, d.ProviderID, discoveredID)
		if err != nil {
			return err
		}
		if cur == nil || cur.NewestSyncedCost == nil || cur.ProviderModelID == nil ||
			*cur.ProviderModelID != *row.ProviderModelID ||
			cur.NewestSyncedCost.ID != row.NewestSyncedCost.ID ||
			!sameUintPtr(openManualCostID(cur), openManualCostID(row)) {
			return conflict(ctx, "the offering's prices changed since this price change was read; reload and decide again", "3f0c2a5e-8d41-4b7a-9e62-c5a1d7f40b93")
		}
		if !seen.matches(cur) {
			return conflict(ctx, "the prices changed since you looked; reload and decide again", "e7b4a2d9-16c3-4f85-9a0e-5d3c8b71f264")
		}
		if accept {
			if err := r.Prices.CloseCost(ctx, *row.ProviderModelID, domainmodel.CostSourceManual, actorUserID(actorID), reason); err != nil &&
				!errors.Is(err, domainmodel.ErrNoOpenVersion) {
				return err
			}
		}
		if err := r.Discovery.SetAcknowledgedCost(ctx, discoveredID, row.NewestSyncedCost.ID); err != nil {
			return err
		}
		d, err = loadDiscovered(ctx, r, discoveredID)
		return err
	})
	if err != nil {
		return nil, err
	}
	s.committed(ctx, actorID, ActionCostDecision, ResourceDiscovered, discoveredID, map[string]any{
		"accept": accept, "synced_cost_version_id": row.NewestSyncedCost.ID, "reason": reason,
	})
	return d, nil
}
