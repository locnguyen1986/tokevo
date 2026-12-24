package model

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/rs/zerolog/log"

	"tokevo/contract/utils/idgen"
	"tokevo/contract/utils/platformerrors"
	"tokevo/core/internal/utils/httpclients/chat"
)

type CatalogSyncMode string

const (
	CatalogSyncLegacy CatalogSyncMode = "legacy"
	CatalogSyncInbox  CatalogSyncMode = "inbox"
)

func ParseCatalogSyncMode(value string) CatalogSyncMode {
	switch v := strings.ToLower(strings.TrimSpace(value)); v {
	case string(CatalogSyncInbox):
		return CatalogSyncInbox
	case "", string(CatalogSyncLegacy):
		return CatalogSyncLegacy
	default:
		log.Error().Str("value", value).Msg("unknown TOKEVO_CORE_CATALOG_SYNC_MODE; provider sync stays in legacy mode")
		return CatalogSyncLegacy
	}
}

type CatalogTx interface {
	Do(ctx context.Context, fn func(ctx context.Context) error) error
}

var ErrCatalogBusy = errors.New("catalog sync transaction timed out waiting for the database; retry")

var ErrCatalogTxIsolation = errors.New("catalog sync needs a READ COMMITTED transaction")

type SyncStamps interface {
	ClaimMissCount(ctx context.Context, providerID uint, minGap time.Duration) (bool, error)
	Stamp(ctx context.Context, providerID uint) error
}

const MissedSyncMinGapFallback = 5 * time.Minute

type InboxSync struct {
	Mode             CatalogSyncMode
	Discovery        DiscoveryRepository
	Prices           OfferingPriceRepository
	Offerings        ProviderModelRepository
	Catalogs         ModelCatalogRepository
	Tx               CatalogTx
	Stamps           SyncStamps
	SyncInterval     time.Duration
	Invalidate       func()
	OfferingProblems func(ctx context.Context, rows []*ProviderModel) (problems map[uint][]string, offerings bool, err error)
	Now              func() time.Time
	NewPublicID      func() (string, error)
}

func (in InboxSync) now() time.Time {
	if in.Now != nil {
		return in.Now().UTC()
	}
	return time.Now().UTC()
}

func (in InboxSync) missedSyncMinGap() time.Duration {
	if in.SyncInterval > 0 {
		return in.SyncInterval / 2
	}
	return MissedSyncMinGapFallback
}

func (in InboxSync) newPublicID() (string, error) {
	if in.NewPublicID != nil {
		return in.NewPublicID()
	}
	return idgen.GenerateSecureID("pmdl", 16)
}

func (s *ProviderService) CatalogSyncMode() CatalogSyncMode {
	if s.inbox.Mode == CatalogSyncInbox {
		return CatalogSyncInbox
	}
	return CatalogSyncLegacy
}

const SyncReasonReported = "reported by provider sync"

const (
	maxDiscoveredUpstreamIDLen = 255
	maxSuggestedModelKeyLen    = 128
)

func PostgresStorableText(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsRune(s, 0)
}

const (
	maxOfferingDisplayNameLen = 255
	maxOfferingCategoryLen    = 128
)

func storableText(s string, n int) string {
	s = strings.TrimSpace(strings.ReplaceAll(strings.ToValidUTF8(s, ""), "\x00", ""))
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	runes := []rune(s)
	return strings.TrimSpace(string(runes[:n]))
}

func jsonbStorable(v any) bool {
	b, err := json.Marshal(v)
	return err == nil && !bytes.Contains(b, []byte(`\u0000`))
}

func boundListingText(pm *ProviderModel, catalog *ModelCatalog) {
	pm.ModelDisplayName = storableText(pm.ModelDisplayName, maxOfferingDisplayNameLen)
	if pm.ModelDisplayName == "" {
		pm.ModelDisplayName = storableText(catalog.ModelDisplayName, maxOfferingDisplayNameLen)
	}
	if pm.ModelDisplayName == "" {
		pm.ModelDisplayName = storableText(pm.ProviderOriginalModelID, maxOfferingDisplayNameLen)
	}
	pm.Category = storableText(pm.Category, maxOfferingCategoryLen)
	if pm.ProviderFlags != nil && !jsonbStorable(pm.ProviderFlags) {
		pm.ProviderFlags = nil
	}
	if pm.ReasoningConfig != nil && !jsonbStorable(pm.ReasoningConfig) {
		pm.ReasoningConfig = nil
	}
}

func truncateBytes(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

func discoveredFromListing(provider *Provider, m chat.Model, now time.Time) DiscoveredModel {
	id := strings.TrimSpace(m.ID)
	raw := make(map[string]any, len(m.Raw)+3)
	for k, v := range m.Raw {
		raw[k] = v
	}
	for k, v := range map[string]string{"id": id, "display_name": m.DisplayName, "canonical_slug": m.CanonicalSlug} {
		if _, ok := raw[k]; !ok && v != "" {
			raw[k] = v
		}
	}
	payload, err := json.Marshal(raw)
	if err != nil {
		payload = nil
	}
	d := DiscoveredModel{ProviderID: provider.ID, UpstreamModelID: id, Raw: payload, FirstSeenAt: now, LastSeenAt: now}
	if price := extractPricing(m.Raw["pricing"]); len(price.Lines) > 0 {
		if jsonbStorable(price) {
			d.ReportedPrice = &price
		} else {
			log.Warn().Uint("provider_id", provider.ID).Str("provider", provider.DisplayName).
				Str("upstream_model_id_escaped", strconv.QuoteToASCII(truncateBytes(id, maxDiscoveredUpstreamIDLen))).
				Msg("model discovery: dropped a reported price holding a NUL character, which PostgreSQL jsonb cannot store; the model is still recorded")
		}
	}
	d.ReportedLimits = extractTokenLimits(m.Raw)
	if key := NormalizeModelKey(provider.Kind, id); key != "" && utf8.RuneCountInString(key) <= maxSuggestedModelKeyLen {
		d.SuggestedModelPublicID = &key
	}
	return d
}

func (s *ProviderService) syncToInbox(ctx context.Context, provider *Provider, listedAt time.Time, models []chat.Model, selected *[]string, countMisses bool) ([]*ProviderModel, error) {
	in := s.inbox
	if in.Discovery == nil || in.Prices == nil || in.Offerings == nil || in.Catalogs == nil || in.Tx == nil || in.Stamps == nil {
		return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeInternal,
			"inbox-mode sync is not wired", nil, "01343249-a4b1-4e37-b4c7-504c9f62584e")
	}
	if listedAt.IsZero() {
		return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeInternal,
			"inbox-mode sync needs the time its listing started", nil, "6b1f0d2e-93a4-4c57-8e21-d4a7c3f95b08")
	}
	full := selected == nil
	models = filterModelsForSelection(provider.Kind, models, selected)
	now := listedAt.UTC()

	listed := map[string]DiscoveredModel{}
	rows := make([]DiscoveredModel, 0, len(models))
	for _, m := range models {
		d := discoveredFromListing(provider, m, now)
		if d.UpstreamModelID == "" {
			continue
		}
		if !PostgresStorableText(d.UpstreamModelID) {
			log.Warn().Uint("provider_id", provider.ID).Str("provider", provider.DisplayName).
				Str("upstream_model_id_escaped", strconv.QuoteToASCII(truncateBytes(d.UpstreamModelID, maxDiscoveredUpstreamIDLen))).
				Msg("model discovery: skipped a listed model whose id holds a NUL byte or invalid UTF-8, which PostgreSQL cannot store")
			continue
		}
		if utf8.RuneCountInString(d.UpstreamModelID) > maxDiscoveredUpstreamIDLen {
			log.Warn().Uint("provider_id", provider.ID).Str("provider", provider.DisplayName).
				Int("length", utf8.RuneCountInString(d.UpstreamModelID)).
				Msg("model discovery: skipped a listed model whose id is longer than 255 characters")
			continue
		}
		if _, dup := listed[d.UpstreamModelID]; dup {
			continue
		}
		listed[d.UpstreamModelID] = d
		rows = append(rows, d)
	}
	if err := in.Discovery.Upsert(ctx, rows); err != nil {
		return nil, err
	}
	discovered, err := in.Discovery.ListByProvider(ctx, provider.ID)
	if err != nil {
		return nil, err
	}
	offerings, err := in.Offerings.FindByFilter(ctx, ProviderModelFilter{ProviderID: &provider.ID}, nil)
	if err != nil {
		return nil, platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to read the provider's offerings")
	}

	created, err := s.linkDiscovered(ctx, provider, discovered, offerings, listed)
	if err != nil {
		return nil, err
	}
	offerings = append(offerings, created...)

	countMisses = countMisses && full && len(rows) > 0
	if countMisses {
		claimed, err := in.Stamps.ClaimMissCount(ctx, provider.ID, in.missedSyncMinGap())
		if err != nil {
			return nil, err
		}
		if !claimed {
			log.Info().Uint("provider_id", provider.ID).Str("provider", provider.DisplayName).Dur("min_gap", in.missedSyncMinGap()).
				Msg("model discovery: the provider was synced moments ago; this sync counts no missed syncs")
		}
		countMisses = claimed
	}
	if !countMisses {
		if err := in.Stamps.Stamp(ctx, provider.ID); err != nil {
			return nil, err
		}
	}
	provider.LastSyncedAt = &now

	if keep := keepUnlisted(provider); keep != nil {
		offerings = withoutKept(offerings, func(pm *ProviderModel) bool {
			_, isListed := listed[strings.TrimSpace(pm.ProviderOriginalModelID)]
			return !isListed && keep(pm)
		})
	}
	work := planOfferingSync(discovered, offerings, listed, countMisses)
	outcome := inboxOutcome{}
	for _, phase := range []bool{false, true} {
		for _, group := range work {
			if err := s.syncModelGroup(ctx, provider.ID, group.only(phase), now, &outcome); err != nil {
				outcome.report(provider, countMisses)
				return nil, err
			}
		}
	}
	outcome.report(provider, countMisses)

	refreshInboxGauge(ctx, in.Discovery)
	log.Info().Str("provider", provider.DisplayName).Int("listed", len(rows)).Int("offerings_created", len(created)).
		Int("costs_appended", outcome.costs).Int("paused", outcome.paused).Int("resumed", outcome.resumed).
		Bool("full", full).Bool("counted_misses", countMisses).Msg("model discovery: inbox sync done")
	return created, nil
}

func (s *ProviderService) linkDiscovered(ctx context.Context, provider *Provider, discovered []DiscoveredModel, offerings []*ProviderModel, listed map[string]DiscoveredModel) ([]*ProviderModel, error) {
	in := s.inbox
	byKey := map[string][]*ProviderModel{}
	byUpstream := map[string]*ProviderModel{}
	for _, pm := range offerings {
		byKey[pm.ModelPublicID] = append(byKey[pm.ModelPublicID], pm)
		upstream := strings.TrimSpace(pm.ProviderOriginalModelID)
		if upstream == "" {
			continue
		}
		if taken := byUpstream[upstream]; taken == nil || (taken.ProviderOriginalModelID != upstream && pm.ProviderOriginalModelID == upstream) {
			byUpstream[upstream] = pm
		}
	}
	mapped := map[uint]bool{}
	for _, d := range discovered {
		if d.ProviderModelID != nil {
			mapped[*d.ProviderModelID] = true
		}
	}
	var pending []int
	keys := []string{}
	for i, d := range discovered {
		if _, ok := listed[d.UpstreamModelID]; !ok || d.ProviderModelID != nil || d.IgnoredAt != nil {
			continue
		}
		key := NormalizeModelKey(provider.Kind, d.UpstreamModelID)
		if pm := byUpstream[d.UpstreamModelID]; pm != nil {
			if mapped[pm.ID] {
				continue
			}
			ok, err := s.linkExisting(ctx, pm, d)
			if err != nil {
				return nil, err
			}
			if !ok {
				continue
			}
			id := pm.ID
			discovered[i].ProviderModelID = &id
			mapped[pm.ID] = true
			continue
		}
		if key == "" || len(byKey[key]) > 0 {
			continue
		}
		pending = append(pending, i)
		keys = append(keys, key)
	}
	if len(pending) == 0 {
		return nil, nil
	}
	catalogs, err := in.Catalogs.FindByPublicIDs(ctx, keys)
	if err != nil {
		return nil, platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to read models for exact matches")
	}
	byPublicID := map[string]*ModelCatalog{}
	for _, c := range catalogs {
		if c != nil {
			byPublicID[c.PublicID] = c
		}
	}
	var created []*ProviderModel
	for n, i := range pending {
		catalog := byPublicID[keys[n]]
		if catalog == nil {
			continue
		}
		pm, err := s.createExactMatch(ctx, provider, catalog, discovered[i])
		if err != nil {
			return nil, err
		}
		if pm == nil {
			continue
		}
		id := pm.ID
		discovered[i].ProviderModelID = &id
		created = append(created, pm)
	}
	return created, nil
}

func (s *ProviderService) linkExisting(ctx context.Context, pm *ProviderModel, d DiscoveredModel) (bool, error) {
	in := s.inbox
	linked := false
	err := in.Tx.Do(ctx, func(ctx context.Context) error {
		linked = false
		if pm.ModelCatalogID != nil {
			if err := in.Catalogs.LockForUpdate(ctx, *pm.ModelCatalogID); err != nil {
				return err
			}
		} else if err := in.Offerings.LockByModelKey(ctx, pm.ModelPublicID); err != nil {
			return err
		}
		ids := []uint{pm.ID}
		rows, err := in.Offerings.FindByFilter(ctx, ProviderModelFilter{IDs: &ids}, nil)
		if err != nil {
			return platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to read the offering")
		}
		if len(rows) == 0 || rows[0] == nil {
			return nil
		}
		current := rows[0]
		if current.ProviderOriginalModelID != pm.ProviderOriginalModelID || strings.TrimSpace(current.ProviderOriginalModelID) != d.UpstreamModelID ||
			current.ModelPublicID != pm.ModelPublicID || !sameModel(current.ModelCatalogID, pm.ModelCatalogID) {
			return nil
		}
		linked, err = in.Discovery.MapIfOpen(ctx, d.ID, pm.ID)
		return err
	})
	if err != nil {
		return false, err
	}
	return linked, nil
}

func sameModel(a, b *uint) bool {
	return (a == nil) == (b == nil) && (a == nil || *a == *b)
}

func (s *ProviderService) createExactMatch(ctx context.Context, provider *Provider, catalog *ModelCatalog, d DiscoveredModel) (*ProviderModel, error) {
	in := s.inbox
	publicID, err := in.newPublicID()
	if err != nil {
		return nil, platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to generate the offering's public id")
	}
	var pm *ProviderModel
	err = in.Tx.Do(ctx, func(ctx context.Context) error {
		if err := in.Catalogs.LockForUpdate(ctx, catalog.ID); err != nil {
			return err
		}
		current, err := in.Catalogs.FindByID(ctx, catalog.ID)
		if err != nil {
			if platformerrors.IsErrorType(err, platformerrors.ErrorTypeNotFound) {
				return nil
			}
			return err
		}
		if current == nil || current.PublicID != catalog.PublicID {
			return nil
		}
		catalog = current
		key := catalog.PublicID
		existing, err := in.Offerings.FindByFilter(ctx, ProviderModelFilter{ProviderID: &provider.ID, ModelPublicID: &key}, nil)
		if err != nil {
			return platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to check the provider's offerings")
		}
		if len(existing) > 0 {
			return nil
		}
		deleted, err := in.Offerings.HasDeletedOffering(ctx, provider.ID, key)
		if err != nil || deleted {
			return err
		}
		next := OfferingFromDiscovered(provider, catalog, d)
		next.PublicID = publicID
		if err := next.Validate(); err != nil {
			return platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation, err.Error(), err, "ec61e33c-bec7-406a-a02f-aece534bc756")
		}
		if err := in.Offerings.Create(ctx, next); err != nil {
			return platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to create the offering")
		}
		ok, err := in.Discovery.MapIfOpen(ctx, d.ID, next.ID)
		if err != nil {
			return err
		}
		if !ok {
			return errDiscoveredTaken
		}
		pm = next
		return nil
	})
	if errors.Is(err, errDiscoveredTaken) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if pm != nil {
		log.Info().Uint("provider_id", provider.ID).Uint("model_id", catalog.ID).Uint("offering_id", pm.ID).
			Str("upstream_model_id", d.UpstreamModelID).Msg("model discovery: created an inactive offering for an exact match")
	}
	return pm, nil
}

var errDiscoveredTaken = errors.New("discovered row mapped or ignored meanwhile")

type offeringSync struct {
	offeringID         uint
	upstream, modelKey string
	listed             bool
	reported           *Pricing
	miss               bool
}

type modelGroup struct {
	modelID  *uint
	modelKey string
	items    []offeringSync
}

func (g modelGroup) only(misses bool) modelGroup {
	out := modelGroup{modelID: g.modelID, modelKey: g.modelKey}
	for _, it := range g.items {
		if it.miss == misses {
			out.items = append(out.items, it)
		}
	}
	return out
}

func planOfferingSync(discovered []DiscoveredModel, offerings []*ProviderModel, listed map[string]DiscoveredModel, countMisses bool) []modelGroup {
	byID := map[uint]*ProviderModel{}
	for _, pm := range offerings {
		byID[pm.ID] = pm
	}
	state := map[uint]*offeringSync{}
	order := []uint{}
	for _, d := range discovered {
		if d.ProviderModelID == nil || byID[*d.ProviderModelID] == nil {
			continue
		}
		id := *d.ProviderModelID
		if d.UpstreamModelID != strings.TrimSpace(byID[id].ProviderOriginalModelID) {
			continue
		}
		st := state[id]
		if st == nil {
			st = &offeringSync{offeringID: id}
			state[id] = st
			order = append(order, id)
		}
		if row, ok := listed[d.UpstreamModelID]; ok {
			st.listed = true
			if st.reported == nil && row.ReportedPrice != nil {
				st.reported = row.ReportedPrice
			}
		}
	}
	if countMisses {
		listedKeys := map[string]bool{}
		for id, row := range listed {
			listedKeys[id] = true
			if row.SuggestedModelPublicID != nil {
				listedKeys[*row.SuggestedModelPublicID] = true
			}
		}
		for _, pm := range offerings {
			if state[pm.ID] != nil {
				continue
			}
			if offeringListed(pm,
				func(upstream string) bool { _, ok := listed[upstream]; return ok },
				func(key string) bool { return listedKeys[key] }) {
				continue
			}
			state[pm.ID] = &offeringSync{offeringID: pm.ID}
			order = append(order, pm.ID)
		}
	}
	sort.Slice(order, func(i, j int) bool { return order[i] < order[j] })
	groups := []modelGroup{}
	index := map[string]int{}
	for _, id := range order {
		st := state[id]
		if !st.listed {
			if !countMisses {
				continue
			}
			st.miss = true
		}
		pm := byID[id]
		st.upstream, st.modelKey = pm.ProviderOriginalModelID, pm.ModelPublicID
		groupKey := "key:" + pm.ModelPublicID
		if pm.ModelCatalogID != nil {
			groupKey = "id:" + strconv.FormatUint(uint64(*pm.ModelCatalogID), 10)
		}
		i, ok := index[groupKey]
		if !ok {
			i = len(groups)
			index[groupKey] = i
			groups = append(groups, modelGroup{modelID: pm.ModelCatalogID, modelKey: pm.ModelPublicID})
		}
		groups[i].items = append(groups[i].items, *st)
	}
	return groups
}

type inboxOutcome struct {
	costs, paused, resumed int
	alerts                 []lastOfferingAlert
	pausedIDs, resumedIDs  []uint
}

type lastOfferingAlert struct {
	modelID    *uint
	modelKey   string
	offeringID uint
	missed     int
	resume     bool
}

func (o *inboxOutcome) report(provider *Provider, countedMisses bool) {
	if countedMisses {
		catalogLastOfferingAtRisk.WithLabelValues(provider.PublicID).Set(float64(len(o.alerts)))
	}
	if o.paused > 0 {
		catalogOfferingPaused.WithLabelValues(PausedReasonMissedSyncs).Add(float64(o.paused))
		log.Warn().Uint("provider_id", provider.ID).Str("provider", provider.DisplayName).Interface("offering_ids", o.pausedIDs).
			Str("reason", PausedReasonMissedSyncs).Msg("model discovery: paused offerings the provider stopped listing")
	}
	if o.resumed > 0 {
		catalogOfferingResumed.Add(float64(o.resumed))
		log.Info().Uint("provider_id", provider.ID).Str("provider", provider.DisplayName).Interface("offering_ids", o.resumedIDs).
			Msg("model discovery: resumed offerings the provider lists again")
	}
	for _, a := range o.alerts {
		catalogLastOfferingGone.Inc()
		ev := log.Error().Uint("provider_id", provider.ID).Str("provider", provider.DisplayName).
			Uint("offering_id", a.offeringID).Str("model_public_id", a.modelKey).Int("missed_syncs", a.missed)
		if a.modelID != nil {
			ev = ev.Uint("model_id", *a.modelID)
		}
		if a.resume {
			ev.Msg("model discovery: the provider lists a paused offering again, but resuming it would route its model key to an offering with no billing price for every unit admission requires; left it paused")
			continue
		}
		ev.Msg("model discovery: the provider stopped listing an offering, but without it routing would send its model key to no offering or one with no billing price for every unit admission requires; left it running instead of pausing it")
	}
}

func (s *ProviderService) syncModelGroup(ctx context.Context, providerID uint, g modelGroup, now time.Time, outcome *inboxOutcome) error {
	in := s.inbox
	if len(g.items) == 0 {
		return nil
	}
	keys := []string{}
	for _, it := range g.items {
		keys = append(keys, it.modelKey)
	}
	slices.Sort(keys)
	keys = slices.Compact(keys)
	var self uint
	if g.modelID != nil {
		self = *g.modelID
	}
	local := inboxOutcome{}
	group := func(ctx context.Context) error {
		local = inboxOutcome{}
		if err := LockKeyModels(ctx, in.Catalogs, self, func(ctx context.Context) ([]uint, error) {
			return ModelsServingKeys(ctx, in.Offerings, keys)
		}); err != nil {
			return err
		}
		filter := ProviderModelFilter{ModelPublicID: &g.modelKey}
		if g.modelID != nil {
			filter = ProviderModelFilter{ModelCatalogID: g.modelID}
		} else if err := in.Offerings.LockByModelKey(ctx, g.modelKey); err != nil {
			return err
		}
		siblings, err := in.Offerings.FindByFilter(ctx, filter, nil)
		if err != nil {
			return platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to read the model's offerings")
		}
		byID := map[uint]*ProviderModel{}
		for _, pm := range siblings {
			byID[pm.ID] = pm
		}
		rt, err := ReadKeyRouting(ctx, in.Offerings, in.Catalogs, s.providerRepo, keys)
		if err != nil {
			return err
		}
		rt.Adopt(siblings)
		priced := []uint{}
		for _, it := range g.items {
			if it.listed && it.reported != nil && byID[it.offeringID] != nil {
				priced = append(priced, it.offeringID)
			}
		}
		open := map[uint][]CostVersion{}
		if len(priced) > 0 {
			if open, err = in.Prices.OpenCosts(ctx, priced); err != nil {
				return err
			}
		}
		var seen []DiscoveredModel
		if len(priced) > 0 || slices.ContainsFunc(g.items, func(it offeringSync) bool {
			pm := byID[it.offeringID]
			return it.miss || (pm != nil && (pm.MissedSyncs != 0 || pm.PausedReason == PausedReasonMissedSyncs))
		}) {
			if q := sightingQuery(g.items, byID); !q.Empty() {
				if seen, err = in.Discovery.ListSightings(ctx, providerID, q); err != nil {
					return err
				}
			}
		}
		counts := map[uint]int{}
		var missed []uint
		for _, it := range g.items {
			pm := byID[it.offeringID]
			if pm == nil || pm.ProviderOriginalModelID != it.upstream || pm.ModelPublicID != it.modelKey {
				continue
			}
			if it.miss && sightedAfter(seen, pm, now) {
				continue
			}
			if !it.miss {
				if it.reported != nil && !sightedAfter(seen, pm, now) && syncedCostDiffers(open[pm.ID], *it.reported) {
					if _, err := in.Prices.AppendCost(ctx, CostVersion{
						ProviderModelID: pm.ID, Price: *it.reported, Source: CostSourceSynced, Reason: SyncReasonReported,
					}); err != nil {
						return err
					}
					local.costs++
				}
				if staleSighting(seen, pm, now) {
					continue
				}
				if pm.MissedSyncs != 0 {
					counts[pm.ID] = 0
					pm.MissedSyncs = 0
				}
				if pm.PausedAt != nil && pm.PausedReason == PausedReasonMissedSyncs {
					keeps, err := in.resumeKeepsPriced(ctx, rt, pm)
					if err != nil {
						return err
					}
					if !keeps {
						local.alerts = append(local.alerts, lastOfferingAlert{modelID: g.modelID, modelKey: g.modelKey, offeringID: pm.ID, resume: true})
						continue
					}
					if err := in.Offerings.Resume(ctx, pm.ID); err != nil {
						return err
					}
					pm.PausedAt, pm.PausedReason = nil, ""
					local.resumed++
					local.resumedIDs = append(local.resumedIDs, pm.ID)
				}
				continue
			}
			pm.MissedSyncs++
			counts[pm.ID] = pm.MissedSyncs
			missed = append(missed, pm.ID)
			if pm.MissedSyncs < GoneAfterMissedSyncs || pm.PausedAt != nil {
				continue
			}
			keeps, err := in.pauseKeepsPriced(ctx, rt, pm)
			if err != nil {
				return err
			}
			if !keeps {
				local.alerts = append(local.alerts, lastOfferingAlert{modelID: g.modelID, modelKey: g.modelKey, offeringID: pm.ID, missed: pm.MissedSyncs})
				continue
			}
			at := now
			if err := in.Offerings.Pause(ctx, pm.ID, PausedReasonMissedSyncs, at); err != nil {
				return err
			}
			pm.PausedAt, pm.PausedReason = &at, PausedReasonMissedSyncs
			local.paused++
			local.pausedIDs = append(local.pausedIDs, pm.ID)
		}
		if len(counts) > 0 {
			if err := in.Offerings.SetMissedSyncs(ctx, counts); err != nil {
				return err
			}
		}
		return in.Offerings.SetMissListedAt(ctx, missed, now)
	}
	var err error
	for attempt := 1; ; attempt++ {
		err = in.Tx.Do(ctx, group)
		if !errors.Is(err, ErrKeyModelsChanged) || attempt == keyModelsAttempts {
			break
		}
	}
	if err != nil {
		return err
	}
	if local.paused > 0 || local.resumed > 0 {
		NoteCatalogWrite()
	}
	if (local.costs > 0 || local.paused > 0 || local.resumed > 0) && in.Invalidate != nil {
		in.Invalidate()
	}
	outcome.costs += local.costs
	outcome.paused += local.paused
	outcome.resumed += local.resumed
	outcome.alerts = append(outcome.alerts, local.alerts...)
	outcome.pausedIDs = append(outcome.pausedIDs, local.pausedIDs...)
	outcome.resumedIDs = append(outcome.resumedIDs, local.resumedIDs...)
	return nil
}

const keyModelsAttempts = 3

func (in InboxSync) resumeKeepsPriced(ctx context.Context, rt *KeyRouting, pm *ProviderModel) (bool, error) {
	if in.OfferingProblems != nil {
		problems, offerings, err := in.OfferingProblems(ctx, []*ProviderModel{pm})
		if err != nil {
			return false, err
		}
		if offerings {
			routable := pm.Active && rt.Active[pm.ProviderID] && rt.Candidate(pm)
			return !routable || len(problems[pm.ID]) == 0, nil
		}
	}
	return resumeKeepsRoutedBillable(rt, pm), nil
}

func (in InboxSync) pauseKeepsPriced(ctx context.Context, rt *KeyRouting, pm *ProviderModel) (bool, error) {
	if in.OfferingProblems != nil {
		key := pm.ModelPublicID
		candidates := rt.Candidates(key)
		problems, offerings, err := in.OfferingProblems(ctx, candidates)
		if err != nil {
			return false, err
		}
		if offerings {
			if !pm.Eligible() || !rt.Active[pm.ProviderID] || !rt.Candidate(pm) {
				return true, nil
			}
			if rt.Routed(key, pm.ID) == nil {
				return false, nil
			}
			priced := func(except uint) bool {
				for _, row := range candidates {
					if row.ID != except && row.Eligible() && rt.Active[row.ProviderID] && len(problems[row.ID]) == 0 {
						return true
					}
				}
				return false
			}
			return !priced(0) || priced(pm.ID), nil
		}
	}
	return pauseKeepsRoutedBillable(rt, pm), nil
}

func pauseKeepsRoutedBillable(rt *KeyRouting, pm *ProviderModel) bool {
	if !pm.Eligible() || !rt.Active[pm.ProviderID] || !rt.Candidate(pm) {
		return true
	}
	return AdmissionBillable(rt.Routed(pm.ModelPublicID, pm.ID), rt.RateRows(pm.ModelPublicID, 0))
}

func resumeKeepsRoutedBillable(rt *KeyRouting, pm *ProviderModel) bool {
	key := pm.ModelPublicID
	rows := rt.RateRows(key, 0)
	if !AdmissionBillable(rt.Routed(key, pm.ID), rows) {
		return true
	}
	resumed := *pm
	resumed.PausedAt, resumed.PausedReason = nil, ""
	candidates := rt.Candidates(key)
	after := make([]*ProviderModel, 0, len(candidates))
	for _, other := range candidates {
		if other.ID == pm.ID {
			other = &resumed
		}
		after = append(after, other)
	}
	return AdmissionBillable(RoutedOffering(after, rt.Active, key, 0), rows)
}

func sightingQuery(items []offeringSync, byID map[uint]*ProviderModel) SightingQuery {
	q := SightingQuery{}
	add := func(list *[]string, v string) {
		if v != "" && !slices.Contains(*list, v) {
			*list = append(*list, v)
		}
	}
	for _, it := range items {
		pm := byID[it.offeringID]
		if pm == nil {
			continue
		}
		q.OfferingIDs = append(q.OfferingIDs, pm.ID)
		offeringListed(pm,
			func(upstream string) bool { add(&q.UpstreamIDs, upstream); return false },
			func(key string) bool { add(&q.UpstreamIDs, key); add(&q.ModelKeys, key); return false })
	}
	sort.Slice(q.OfferingIDs, func(i, j int) bool { return q.OfferingIDs[i] < q.OfferingIDs[j] })
	sort.Strings(q.UpstreamIDs)
	sort.Strings(q.ModelKeys)
	return q
}

func sightedAfter(rows []DiscoveredModel, pm *ProviderModel, since time.Time) bool {
	for _, d := range rows {
		if !d.LastSeenAt.After(since) {
			continue
		}
		if offeringListed(pm,
			func(upstream string) bool { return d.UpstreamModelID == upstream },
			func(key string) bool {
				return d.UpstreamModelID == key || (d.SuggestedModelPublicID != nil && *d.SuggestedModelPublicID == key)
			}) {
			return true
		}
	}
	return false
}

func staleSighting(rows []DiscoveredModel, pm *ProviderModel, now time.Time) bool {
	if pm.LastMissListedAt != nil && pm.LastMissListedAt.After(now) {
		return true
	}
	if pm.PausedAt != nil && pm.PausedReason == PausedReasonMissedSyncs && pm.PausedAt.After(now) {
		return true
	}
	return sightedAfter(rows, pm, now)
}

func syncedCostDiffers(open []CostVersion, reported Pricing) bool {
	for _, v := range open {
		if v.Source == CostSourceSynced {
			return PricingHash(v.Price.Lines) != PricingHash(reported.Lines)
		}
	}
	return true
}
