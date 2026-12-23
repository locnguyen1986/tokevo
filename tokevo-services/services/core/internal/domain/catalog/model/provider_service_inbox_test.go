package model

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
	"github.com/stretchr/testify/require"

	"tokevo/core/internal/domain/platform/query"
	"tokevo/core/internal/domain/routing/claudepool"
	"tokevo/core/internal/utils/httpclients/chat"
)

type inboxProviders struct {
	ProviderRepository
	rows map[uint]*Provider
}

func (r *inboxProviders) Update(_ context.Context, p *Provider) error { r.rows[p.ID] = p; return nil }
func (r *inboxProviders) FindByIDs(_ context.Context, ids []uint) ([]*Provider, error) {
	out := []*Provider{}
	for _, id := range ids {
		if p := r.rows[id]; p != nil {
			out = append(out, p)
		}
	}
	return out, nil
}
func (r *inboxProviders) ActiveForShare(_ context.Context, ids []uint) (map[uint]bool, error) {
	active := map[uint]bool{}
	for _, id := range ids {
		if p := r.rows[id]; p != nil {
			active[id] = p.Active
		}
	}
	return active, nil
}

type inboxDiscovery struct {
	DiscoveryRepository
	rows        []*DiscoveredModel
	nextID      uint
	ignoreOnMap string
	listed      int
	sightings   []SightingQuery
}

func (r *inboxDiscovery) Upsert(_ context.Context, rows []DiscoveredModel) error {
	for _, in := range rows {
		in.Raw = CapDiscoveredRaw(in.ProviderID, in.UpstreamModelID, in.Raw, len(in.Raw))
		found := false
		for _, d := range r.rows {
			if d.ProviderID == in.ProviderID && d.UpstreamModelID == in.UpstreamModelID {
				d.Raw, d.ReportedPrice, d.ReportedLimits, d.LastSeenAt = in.Raw, in.ReportedPrice, in.ReportedLimits, in.LastSeenAt
				found = true
			}
		}
		if !found {
			r.nextID++
			row := in
			row.ID = r.nextID
			r.rows = append(r.rows, &row)
		}
	}
	return nil
}
func (r *inboxDiscovery) ListSightings(_ context.Context, providerID uint, q SightingQuery) ([]DiscoveredModel, error) {
	r.sightings = append(r.sightings, q)
	out := []DiscoveredModel{}
	for _, d := range r.rows {
		if d.ProviderID != providerID {
			continue
		}
		if d.ProviderModelID != nil && slices.Contains(q.OfferingIDs, *d.ProviderModelID) ||
			slices.Contains(q.UpstreamIDs, d.UpstreamModelID) ||
			d.SuggestedModelPublicID != nil && slices.Contains(q.ModelKeys, *d.SuggestedModelPublicID) {
			out = append(out, DiscoveredModel{ProviderID: d.ProviderID, ProviderModelID: d.ProviderModelID,
				UpstreamModelID: d.UpstreamModelID, SuggestedModelPublicID: d.SuggestedModelPublicID, LastSeenAt: d.LastSeenAt})
		}
	}
	return out, nil
}
func (r *inboxDiscovery) ListByProvider(_ context.Context, providerID uint) ([]DiscoveredModel, error) {
	r.listed++
	out := []DiscoveredModel{}
	for _, d := range r.rows {
		if d.ProviderID == providerID {
			out = append(out, *d)
		}
	}
	return out, nil
}
func (r *inboxDiscovery) ListView(context.Context, InboxView, *uint) ([]InboxRow, error) {
	return nil, nil
}
func (r *inboxDiscovery) SetMapped(_ context.Context, id, pm uint) (bool, error) {
	for _, d := range r.rows {
		if d.ID == id {
			if d.ProviderModelID != nil {
				return false, nil
			}
			v := pm
			d.ProviderModelID = &v
			return true, nil
		}
	}
	return false, fmt.Errorf("discovered %d not found", id)
}
func (r *inboxDiscovery) MapIfOpen(_ context.Context, id, pm uint) (bool, error) {
	for _, d := range r.rows {
		if d.ID == id {
			if d.UpstreamModelID == r.ignoreOnMap {
				now := time.Now()
				d.IgnoredAt = &now
			}
			if d.ProviderModelID != nil || d.IgnoredAt != nil {
				return false, nil
			}
			v := pm
			d.ProviderModelID = &v
			return true, nil
		}
	}
	return false, fmt.Errorf("discovered %d not found", id)
}
func (r *inboxDiscovery) UnmapOffering(_ context.Context, pm uint) error {
	for _, d := range r.rows {
		if d.ProviderModelID != nil && *d.ProviderModelID == pm {
			d.ProviderModelID = nil
		}
	}
	return nil
}
func (r *inboxDiscovery) byUpstream(id string) *DiscoveredModel {
	for _, d := range r.rows {
		if d.UpstreamModelID == id {
			return d
		}
	}
	return nil
}

type inboxPrices struct {
	OfferingPriceRepository
	costs []CostVersion
}

func (r *inboxPrices) AppendCost(_ context.Context, v CostVersion) (CostVersion, error) {
	for i := range r.costs {
		c := &r.costs[i]
		if c.ProviderModelID == v.ProviderModelID && c.Source == v.Source && c.SupersededAt == nil {
			now := time.Now()
			c.SupersededAt = &now
		}
	}
	v.ID = uint(len(r.costs) + 1)
	r.costs = append(r.costs, v)
	return v, nil
}
func (r *inboxPrices) OpenCosts(_ context.Context, ids []uint) (map[uint][]CostVersion, error) {
	out := map[uint][]CostVersion{}
	for _, id := range ids {
		for _, c := range r.costs {
			if c.ProviderModelID == id && c.SupersededAt == nil {
				out[id] = append(out[id], c)
			}
		}
	}
	return out, nil
}
func (r *inboxPrices) synced(id uint) []CostVersion {
	out := []CostVersion{}
	for _, c := range r.costs {
		if c.ProviderModelID == id && c.Source == CostSourceSynced {
			out = append(out, c)
		}
	}
	return out
}

type inboxOfferings struct {
	ProviderModelRepository
	rows      map[uint]*ProviderModel
	locked    []string
	onKeyLock func()
}

func (r *inboxOfferings) FindByFilter(_ context.Context, f ProviderModelFilter, _ *query.Pagination) ([]*ProviderModel, error) {
	out := []*ProviderModel{}
	for id := uint(1); id <= uint(len(r.rows))+100; id++ {
		pm := r.rows[id]
		if pm == nil {
			continue
		}
		if f.ProviderID != nil && pm.ProviderID != *f.ProviderID ||
			f.ModelCatalogID != nil && (pm.ModelCatalogID == nil || *pm.ModelCatalogID != *f.ModelCatalogID) ||
			f.ModelPublicID != nil && pm.ModelPublicID != *f.ModelPublicID ||
			f.ModelPublicIDs != nil && !slices.Contains(*f.ModelPublicIDs, pm.ModelPublicID) ||
			f.IDs != nil && !slices.Contains(*f.IDs, pm.ID) {
			continue
		}
		c := *pm
		out = append(out, &c)
	}
	return out, nil
}
func (r *inboxOfferings) Create(_ context.Context, pm *ProviderModel) error {
	pm.ID = uint(len(r.rows) + 1)
	c := *pm
	r.rows[pm.ID] = &c
	return nil
}
func (r *inboxOfferings) Pause(_ context.Context, id uint, reason string, at time.Time) error {
	r.rows[id].PausedAt, r.rows[id].PausedReason = &at, reason
	return nil
}
func (r *inboxOfferings) Resume(_ context.Context, id uint) error {
	r.rows[id].PausedAt, r.rows[id].PausedReason = nil, ""
	return nil
}
func (r *inboxOfferings) SetMissedSyncs(_ context.Context, counts map[uint]int) error {
	for id, n := range counts {
		r.rows[id].MissedSyncs = n
	}
	return nil
}
func (r *inboxOfferings) SetMissListedAt(_ context.Context, ids []uint, at time.Time) error {
	for _, id := range ids {
		if prev := r.rows[id].LastMissListedAt; prev == nil || at.After(*prev) {
			v := at
			r.rows[id].LastMissListedAt = &v
		}
	}
	return nil
}
func (r *inboxOfferings) LockByModelKey(_ context.Context, key string) error {
	r.locked = append(r.locked, "key:"+key)
	if r.onKeyLock != nil {
		hook := r.onKeyLock
		r.onKeyLock = nil
		hook()
	}
	return nil
}
func (r *inboxOfferings) HasDeletedOffering(context.Context, uint, string) (bool, error) {
	return false, nil
}

type inboxCatalogs struct {
	ModelCatalogRepository
	rows    map[string]*ModelCatalog
	locked  []uint
	onLock  func(r *inboxCatalogs)
	lockErr map[uint]error
}

func (r *inboxCatalogs) FindByPublicIDs(_ context.Context, ids []string) ([]*ModelCatalog, error) {
	out := []*ModelCatalog{}
	for _, id := range ids {
		if c := r.rows[id]; c != nil {
			out = append(out, c)
		}
	}
	return out, nil
}
func (r *inboxCatalogs) LockForUpdate(_ context.Context, id uint) error {
	r.locked = append(r.locked, id)
	if r.onLock != nil {
		hook := r.onLock
		r.onLock = nil
		hook(r)
	}
	return r.lockErr[id]
}
func (r *inboxCatalogs) FindByIDs(_ context.Context, ids []uint) ([]*ModelCatalog, error) {
	out := []*ModelCatalog{}
	for _, c := range r.rows {
		if slices.Contains(ids, c.ID) {
			cp := *c
			out = append(out, &cp)
		}
	}
	return out, nil
}
func (r *inboxCatalogs) FindByID(_ context.Context, id uint) (*ModelCatalog, error) {
	for _, c := range r.rows {
		if c.ID == id {
			cp := *c
			return &cp, nil
		}
	}
	return nil, nil
}

type inboxStamps struct {
	clock   time.Time
	last    map[uint]time.Time
	counted map[uint]time.Time
	claims  int
}

func (r *inboxStamps) ClaimMissCount(_ context.Context, id uint, gap time.Duration) (bool, error) {
	if r.counted == nil {
		r.counted = map[uint]time.Time{}
	}
	prev, ok := r.counted[id]
	if ok && r.clock.Sub(prev) < gap {
		return false, nil
	}
	r.counted[id], r.last[id] = r.clock, r.clock
	r.claims++
	return true, nil
}
func (r *inboxStamps) Stamp(_ context.Context, id uint) error {
	r.last[id] = r.clock
	return nil
}

type inboxTx struct {
	runs        int
	afterCommit func()
}

func (t *inboxTx) Do(ctx context.Context, fn func(context.Context) error) error {
	t.runs++
	if err := fn(ctx); err != nil {
		return err
	}
	if t.afterCommit != nil {
		t.afterCommit()
	}
	return nil
}

type inboxFixture struct {
	s         *ProviderService
	provider  *Provider
	other     *Provider
	providers *inboxProviders
	discovery *inboxDiscovery
	prices    *inboxPrices
	offerings *inboxOfferings
	catalogs  *inboxCatalogs
	tx        *inboxTx
	stamps    *inboxStamps
	model     *ModelCatalog
}

func newInboxFixture() *inboxFixture {
	active := true
	f := &inboxFixture{
		provider:  &Provider{ID: 1, DisplayName: "Syncing", Kind: ProviderCustom, Active: true},
		other:     &Provider{ID: 2, DisplayName: "Other", Kind: ProviderCustom, Active: true},
		discovery: &inboxDiscovery{},
		prices:    &inboxPrices{},
		offerings: &inboxOfferings{rows: map[uint]*ProviderModel{}},
		tx:        &inboxTx{},
		stamps:    &inboxStamps{clock: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), last: map[uint]time.Time{}},
		model:     &ModelCatalog{ID: 1, PublicID: "acme/alpha", ModelDisplayName: "Alpha", Active: &active, Lifecycle: LifecycleLive},
	}
	f.providers = &inboxProviders{rows: map[uint]*Provider{1: f.provider, 2: f.other}}
	f.catalogs = &inboxCatalogs{rows: map[string]*ModelCatalog{f.model.PublicID: f.model}}
	n := 0
	f.s = NewProviderServiceWithSync(f.providers, NewProviderModelService(f.offerings, f.catalogs), NewModelCatalogService(f.catalogs), nil, InboxSync{
		Mode: CatalogSyncInbox, Discovery: f.discovery, Prices: f.prices, Offerings: f.offerings, Catalogs: f.catalogs, Tx: f.tx,
		Stamps: f.stamps, SyncInterval: time.Hour,
		NewPublicID: func() (string, error) { n++; return fmt.Sprintf("pmdl_test_%d", n), nil },
	})
	return f
}

var legacyPrice = Pricing{Lines: []PriceLine{
	{Unit: Per1KPromptTokens, Amount: 1, Currency: "USD"}, {Unit: Per1KCompletionTokens, Amount: 1, Currency: "USD"}}}

func (f *inboxFixture) offering(provider *Provider, upstream string, active bool) *ProviderModel {
	id := f.model.ID
	pm := &ProviderModel{ProviderID: provider.ID, Kind: provider.Kind, ModelCatalogID: &id, ModelPublicID: f.model.PublicID,
		ModelDisplayName: "Alpha", ProviderOriginalModelID: upstream, Active: active, Pricing: legacyPrice}
	_ = f.offerings.Create(context.Background(), pm)
	return f.offerings.rows[pm.ID]
}

func listing(ids ...string) []chat.Model {
	out := []chat.Model{}
	for _, id := range ids {
		out = append(out, chat.Model{ID: id, Raw: map[string]any{"id": id}})
	}
	return out
}

func pricedListing(id string, prompt float64) chat.Model {
	return chat.Model{ID: id, Raw: map[string]any{"id": id, "pricing": map[string]any{
		"lines": []any{map[string]any{"unit": string(Per1KPromptTokens), "amount": prompt}},
	}}}
}

func (f *inboxFixture) sync(t *testing.T, models []chat.Model) []*ProviderModel {
	t.Helper()
	f.stamps.clock = f.stamps.clock.Add(time.Hour)
	out, err := f.s.SyncProviderModelsWithOptions(context.Background(), f.provider, f.s.ListingStart(), models, true)
	require.NoError(t, err)
	return out
}

func TestInboxSyncPublishesNothing(t *testing.T) {
	f := newInboxFixture()
	created := f.sync(t, []chat.Model{pricedListing("brand-new", 0.5), pricedListing("acme/alpha", 1)})

	require.Len(t, f.catalogs.rows, 1, "sync creates no model")
	require.Len(t, created, 1, "only the exact match gets an offering")
	pm := f.offerings.rows[created[0].ID]
	require.False(t, pm.Active, "the offering is inactive")
	require.Nil(t, pm.RoutePosition, "the offering has no route position")
	require.Empty(t, pm.Pricing.Lines, "sync never writes provider_models.pricing")
	require.Equal(t, "acme/alpha", pm.ModelPublicID)
	require.Equal(t, &pm.ID, f.discovery.byUpstream("acme/alpha").ProviderModelID, "the row is mapped to it")

	fresh := f.discovery.byUpstream("brand-new")
	require.NotNil(t, fresh)
	require.Nil(t, fresh.ProviderModelID, "a row with no matching model stays in New")
	require.NotNil(t, fresh.ReportedPrice)
	require.Equal(t, NormalizeModelKey(ProviderCustom, "brand-new"), *fresh.SuggestedModelPublicID)
	require.NotNil(t, f.provider.LastSyncedAt)
	require.Len(t, f.prices.costs, 1)
	require.Equal(t, CostSourceSynced, f.prices.costs[0].Source)
}

func TestInboxSyncLinksTheProvidersExistingOffering(t *testing.T) {
	f := newInboxFixture()
	pm := f.offering(f.provider, "acme/alpha", true)
	created := f.sync(t, listing("acme/alpha"))
	require.Empty(t, created, "the provider already offers the model")
	require.Equal(t, &pm.ID, f.discovery.byUpstream("acme/alpha").ProviderModelID)
	require.Len(t, f.offerings.rows, 1)
}

func TestInboxSyncLinksOnlyTheExactUpstreamID(t *testing.T) {
	f := newInboxFixture()
	exact := f.offering(f.provider, "acme/alpha", true)
	f.offering(f.other, "old-alpha", true)
	require.Equal(t, NormalizeModelKey(ProviderCustom, "ACME/ALPHA"), NormalizeModelKey(ProviderCustom, "acme/alpha"))

	created := f.sync(t, listing("ACME/ALPHA", "acme/alpha"))
	require.Empty(t, created)
	require.Equal(t, &exact.ID, f.discovery.byUpstream("acme/alpha").ProviderModelID, "the exact upstream id links")
	require.Nil(t, f.discovery.byUpstream("ACME/ALPHA").ProviderModelID, "a key-only match stays in the inbox")
	require.Len(t, f.offerings.rows, 2)
}

func TestInboxSyncLinksTheExactStoredIDOverAPaddedOne(t *testing.T) {
	f := newInboxFixture()
	padded := f.offering(f.provider, " m0 ", true)
	exact := f.offering(f.provider, "m0", true)
	f.sync(t, listing("m0"))
	require.Equal(t, &exact.ID, f.discovery.byUpstream("m0").ProviderModelID, "the exact stored id links")
	require.NotEqual(t, padded.ID, exact.ID)
}

func TestInboxSyncLeavesAReplacementUpstreamIDForExplicitMapping(t *testing.T) {
	f := newInboxFixture()
	old := f.offering(f.provider, "alpha-v1", true)
	old.ModelPublicID = "acme/alpha-v1"
	f.offerings.rows[old.ID].ModelPublicID = "acme/alpha-v1"
	f.offering(f.other, "acme/alpha", true)
	replacement := "ACME/ALPHA-V1"
	require.Equal(t, "acme/alpha-v1", NormalizeModelKey(ProviderCustom, replacement))

	created := f.sync(t, listing(replacement, "other"))
	require.Empty(t, created, "no offering is created for the replacement")
	require.Nil(t, f.discovery.byUpstream(replacement).ProviderModelID, "the replacement waits for an explicit map")

	f.sync(t, listing("alpha-v1", "other"))
	require.Equal(t, &old.ID, f.discovery.byUpstream("alpha-v1").ProviderModelID)
	f.sync(t, listing(replacement, "other"))
	require.Nil(t, f.discovery.byUpstream(replacement).ProviderModelID)
	require.Equal(t, 1, f.offerings.rows[old.ID].MissedSyncs, "the old upstream id is not listed, so the offering misses")
}

func TestInboxSyncSkipsAnExactMatchRenamedBeforeTheLock(t *testing.T) {
	f := newInboxFixture()
	f.catalogs.onLock = func(r *inboxCatalogs) {
		cp := *r.rows["acme/alpha"]
		cp.PublicID = "acme/renamed"
		delete(r.rows, "acme/alpha")
		r.rows[cp.PublicID] = &cp
	}
	created := f.sync(t, listing("acme/alpha"))
	require.Empty(t, created, "the renamed model gets no offering")
	require.Empty(t, f.offerings.rows)
	require.Nil(t, f.discovery.byUpstream("acme/alpha").ProviderModelID, "the row stays in the inbox")
}

func TestInboxSyncDropsAMissANewerSyncSaw(t *testing.T) {
	f := newInboxFixture()
	pm := f.offering(f.provider, "acme/alpha", true)
	f.offering(f.other, "acme/alpha", true)
	f.sync(t, listing("acme/alpha", "other"))
	f.sync(t, listing("other"))
	require.Equal(t, 1, f.offerings.rows[pm.ID].MissedSyncs)

	f.catalogs.onLock = func(*inboxCatalogs) {
		f.discovery.byUpstream("acme/alpha").LastSeenAt = time.Now().UTC().Add(time.Minute)
		f.offerings.rows[pm.ID].MissedSyncs = 0
	}
	f.sync(t, listing("other"))
	row := f.offerings.rows[pm.ID]
	require.Zero(t, row.MissedSyncs, "the stale miss is dropped")
	require.Nil(t, row.PausedAt)
}

func TestReviewInboxNewerSameKeyReplacementDoesNotCancelMiss(t *testing.T) {
	f := newInboxFixture()
	pm := f.offering(f.provider, "alpha-legacy-id", true)
	f.offering(f.other, "acme/alpha", true)
	f.sync(t, listing("other", "acme/alpha"))
	require.Nil(t, f.discovery.byUpstream("acme/alpha").ProviderModelID)
	require.Equal(t, 1, f.offerings.rows[pm.ID].MissedSyncs)

	f.catalogs.onLock = func(*inboxCatalogs) {
		f.discovery.byUpstream("acme/alpha").LastSeenAt = time.Now().UTC().Add(time.Minute)
	}
	f.sync(t, listing("other"))
	require.Equal(t, 2, f.offerings.rows[pm.ID].MissedSyncs, "a same-key replacement is not a sighting of the stored upstream id")

	g := newInboxFixture()
	exact := g.offering(g.provider, "alpha-legacy-id", true)
	g.offering(g.other, "acme/alpha", true)
	g.sync(t, listing("alpha-legacy-id", "other"))
	g.sync(t, listing("other"))
	require.Equal(t, 1, g.offerings.rows[exact.ID].MissedSyncs)
	g.catalogs.onLock = func(*inboxCatalogs) {
		g.discovery.byUpstream("alpha-legacy-id").LastSeenAt = time.Now().UTC().Add(time.Minute)
		g.offerings.rows[exact.ID].MissedSyncs = 0
	}
	g.sync(t, listing("other"))
	require.Zero(t, g.offerings.rows[exact.ID].MissedSyncs, "a newer sighting of the exact upstream id voids the miss")
}

func TestSightingQueryNamesThePresenceRulesInputs(t *testing.T) {
	spaced := &ProviderModel{ID: 1, ProviderOriginalModelID: " m0 ", ModelPublicID: "acme/m"}
	noID := &ProviderModel{ID: 2, ModelPublicID: "acme/M"}
	byID := map[uint]*ProviderModel{1: spaced, 2: noID}
	q := sightingQuery([]offeringSync{{offeringID: 1}, {offeringID: 2}, {offeringID: 3}}, byID)
	require.Equal(t, SightingQuery{OfferingIDs: []uint{1, 2}, UpstreamIDs: []string{"acme/M", "m0"}, ModelKeys: []string{"acme/M"}}, q)

	since := time.Unix(100, 0)
	newer := since.Add(time.Second)
	for _, tc := range []struct {
		pm  *ProviderModel
		row DiscoveredModel
	}{
		{spaced, DiscoveredModel{UpstreamModelID: "m0", LastSeenAt: newer}},
		{noID, DiscoveredModel{UpstreamModelID: "acme/M", SuggestedModelPublicID: new("acme/m"), LastSeenAt: newer}},
	} {
		require.True(t, sightedAfter([]DiscoveredModel{tc.row}, tc.pm, since), "the rule counts the row")
		read := slices.Contains(q.UpstreamIDs, tc.row.UpstreamModelID) ||
			tc.row.SuggestedModelPublicID != nil && slices.Contains(q.ModelKeys, *tc.row.SuggestedModelPublicID)
		require.True(t, read, "the query reads the row %q the rule counts", tc.row.UpstreamModelID)
	}
}

func TestSightedAfterUsesThePresenceRule(t *testing.T) {
	since := time.Now().UTC()
	newer := since.Add(time.Minute)
	id := uint(7)
	key := "acme/alpha"
	pm := &ProviderModel{ID: id, ProviderOriginalModelID: "alpha-v2", ModelPublicID: key}
	if sightedAfter([]DiscoveredModel{{UpstreamModelID: "alpha-v1", ProviderModelID: &id, LastSeenAt: newer}}, pm, since) {
		t.Fatal("a row still mapped to the offering under its old upstream id counts as a sighting")
	}
	if sightedAfter([]DiscoveredModel{{UpstreamModelID: "ACME/ALPHA", SuggestedModelPublicID: &key, LastSeenAt: newer}}, pm, since) {
		t.Fatal("a same-key row of another upstream id counts for an offering with a stored id")
	}
	if !sightedAfter([]DiscoveredModel{{UpstreamModelID: "alpha-v2", LastSeenAt: newer}}, pm, since) {
		t.Fatal("a newer row of the stored upstream id is not a sighting")
	}
	if sightedAfter([]DiscoveredModel{{UpstreamModelID: "alpha-v2", LastSeenAt: since}}, pm, since) {
		t.Fatal("a row not newer than since is a sighting")
	}
	noID := &ProviderModel{ID: 8, ModelPublicID: key}
	if !sightedAfter([]DiscoveredModel{{UpstreamModelID: "ACME/ALPHA", SuggestedModelPublicID: &key, LastSeenAt: newer}}, noID, since) {
		t.Fatal("a newer same-key row is not a sighting of an offering with no stored upstream id")
	}
}

func TestInboxSyncStaleSightingKeepsANewerMissAndPause(t *testing.T) {
	f := newInboxFixture()
	pm := f.offering(f.provider, "acme/alpha", true)
	f.offering(f.other, "acme/alpha", true)
	f.sync(t, listing("acme/alpha", "other"))
	f.sync(t, listing("other"))
	require.Equal(t, 1, f.offerings.rows[pm.ID].MissedSyncs)

	f.catalogs.onLock = func(*inboxCatalogs) {
		at := time.Now().UTC().Add(time.Minute)
		row := f.offerings.rows[pm.ID]
		row.MissedSyncs, row.PausedAt, row.PausedReason = 2, &at, PausedReasonMissedSyncs
		f.catalogs.onLock = nil
	}
	f.sync(t, listing("acme/alpha", "other"))
	row := f.offerings.rows[pm.ID]
	require.Equal(t, 2, row.MissedSyncs, "the stale sighting does not reset the newer miss")
	require.NotNil(t, row.PausedAt, "the stale sighting does not resume the offering")

	past := time.Now().UTC().Add(-time.Minute)
	f.offerings.rows[pm.ID].PausedAt = &past
	f.sync(t, listing("acme/alpha", "other"))
	row = f.offerings.rows[pm.ID]
	require.Zero(t, row.MissedSyncs)
	require.Nil(t, row.PausedAt)
}

func TestInboxSyncStaleSightingLeavesTheCountToANewerSighting(t *testing.T) {
	f := newInboxFixture()
	pm := f.offering(f.provider, "acme/alpha", true)
	f.offering(f.other, "acme/alpha", true)
	f.sync(t, listing("acme/alpha", "other"))
	f.sync(t, listing("other"))
	f.catalogs.onLock = func(*inboxCatalogs) {
		f.discovery.byUpstream("acme/alpha").LastSeenAt = time.Now().UTC().Add(time.Minute)
		f.offerings.rows[pm.ID].MissedSyncs = 3
		f.catalogs.onLock = nil
	}
	f.sync(t, listing("acme/alpha", "other"))
	require.Equal(t, 3, f.offerings.rows[pm.ID].MissedSyncs)
}

func TestInboxSyncDropsAPriceANewerSyncReported(t *testing.T) {
	f := newInboxFixture()
	pm := f.offering(f.provider, "acme/alpha", true)
	f.sync(t, []chat.Model{pricedListing("acme/alpha", 1)})
	require.Len(t, f.prices.synced(pm.ID), 1)

	f.catalogs.onLock = func(*inboxCatalogs) {
		f.discovery.byUpstream("acme/alpha").LastSeenAt = time.Now().UTC().Add(time.Minute)
		newer := Pricing{Lines: []PriceLine{{Unit: Per1KPromptTokens, Amount: 2_000_000, Currency: "USD"}}}
		_, err := f.prices.AppendCost(context.Background(), CostVersion{ProviderModelID: pm.ID, Price: newer, Source: CostSourceSynced, Reason: SyncReasonReported})
		require.NoError(t, err)
	}
	f.sync(t, []chat.Model{pricedListing("acme/alpha", 3)})
	synced := f.prices.synced(pm.ID)
	require.Len(t, synced, 2, "the stale price is not appended")
	require.Equal(t, MicroUSD(2_000_000), synced[1].Price.Lines[0].Amount)
	require.Nil(t, synced[1].SupersededAt, "the newer sync's price stays open")
}

func TestInboxSyncSkipsAnOfferingRemappedBeforeTheLock(t *testing.T) {
	f := newInboxFixture()
	pm := f.offering(f.provider, "acme/alpha", true)
	f.offering(f.other, "acme/alpha", true)
	f.sync(t, []chat.Model{pricedListing("acme/alpha", 1), pricedListing("acme/beta", 5)})
	require.Len(t, f.prices.synced(pm.ID), 1)
	paused := time.Now().UTC().Add(-time.Hour)
	row := f.offerings.rows[pm.ID]
	row.MissedSyncs, row.PausedAt, row.PausedReason = 2, &paused, PausedReasonMissedSyncs

	f.catalogs.onLock = func(*inboxCatalogs) {
		f.offerings.rows[pm.ID].ProviderOriginalModelID = "acme/beta"
		f.catalogs.onLock = nil
	}
	f.sync(t, []chat.Model{pricedListing("acme/alpha", 3), pricedListing("acme/beta", 5)})
	synced := f.prices.synced(pm.ID)
	require.Len(t, synced, 1, "acme/alpha's price is not recorded for the remapped offering")
	require.Equal(t, MicroUSD(1_000_000), synced[0].Price.Lines[0].Amount)
	row = f.offerings.rows[pm.ID]
	require.Equal(t, 2, row.MissedSyncs, "the stale sighting does not reset the count")
	require.NotNil(t, row.PausedAt, "the stale sighting does not resume the offering")
}

func TestInboxSyncNeedsABillableReplacementToPause(t *testing.T) {
	for name, tc := range map[string]struct {
		price Pricing
		pause bool
	}{
		"complete price feeds the rate": {legacyPrice, true},
		"prompt-only price":             {Pricing{Lines: []PriceLine{{Unit: Per1KPromptTokens, Amount: 1, Currency: "USD"}}}, false},
	} {
		t.Run(name, func(t *testing.T) {
			f := newInboxFixture()
			pm := f.offering(f.provider, "acme/alpha", true)
			f.offerings.rows[pm.ID].Pricing = tc.price
			sibling := f.offering(f.other, "acme/alpha", true)
			f.offerings.rows[sibling.ID].Pricing = Pricing{}
			f.sync(t, listing("acme/alpha", "other"))
			f.sync(t, listing("other"))
			f.sync(t, listing("other"))
			row := f.offerings.rows[pm.ID]
			require.Equal(t, 2, row.MissedSyncs)
			if tc.pause {
				require.NotNil(t, row.PausedAt, "the unpriced sibling is billed at the complete model-wide rate: paused")
			} else {
				require.Nil(t, row.PausedAt, "no billable replacement: left running")
			}
		})
	}
}

func TestInboxSyncNeedsEveryRequiredUnitPricedToPause(t *testing.T) {
	f := newInboxFixture()
	pm := f.offering(f.provider, "acme/alpha", true)
	sibling := f.offering(f.other, "acme/alpha", true)
	f.offerings.rows[sibling.ID].Pricing = Pricing{Lines: []PriceLine{{Unit: Per1KPromptTokens, Amount: 1, Currency: "USD"}}}
	f.sync(t, listing("acme/alpha", "other"))
	f.sync(t, listing("other"))
	f.sync(t, listing("other"))
	row := f.offerings.rows[pm.ID]
	require.Equal(t, 2, row.MissedSyncs)
	require.Nil(t, row.PausedAt, "a prompt-only sibling is not billable: left running")
}

func TestInboxSyncAppendsASyncedCostOnlyOnPriceChange(t *testing.T) {
	f := newInboxFixture()
	pm := f.offering(f.provider, "acme/alpha", true)
	f.sync(t, []chat.Model{pricedListing("acme/alpha", 1)})
	f.sync(t, []chat.Model{pricedListing("acme/alpha", 1)})
	require.Len(t, f.prices.synced(pm.ID), 1, "the same price appends nothing")
	f.sync(t, []chat.Model{pricedListing("acme/alpha", 2)})
	synced := f.prices.synced(pm.ID)
	require.Len(t, synced, 2, "a changed price appends a synced version")
	require.Equal(t, MicroUSD(2_000_000), synced[1].Price.Lines[0].Amount)
	require.Equal(t, SyncReasonReported, synced[1].Reason)
	require.NotNil(t, synced[0].SupersededAt)
	require.Equal(t, legacyPrice, f.offerings.rows[pm.ID].Pricing, "the offering's pricing is untouched")
}

func TestInboxSyncCountsMissesOnlyOnAFullNonEmptySync(t *testing.T) {
	f := newInboxFixture()
	pm := f.offering(f.provider, "acme/alpha", true)
	f.offering(f.other, "acme/alpha", true)
	f.sync(t, listing("acme/alpha", "other"))

	f.sync(t, nil)
	require.Zero(t, f.offerings.rows[pm.ID].MissedSyncs, "an empty list is not evidence")

	selected := []string{"other"}
	f.stamps.clock = f.stamps.clock.Add(time.Hour)
	_, err := f.s.SyncProviderModelsWithSelection(context.Background(), f.provider, f.s.ListingStart(), listing("other"), false, &selected)
	require.NoError(t, err)
	require.Zero(t, f.offerings.rows[pm.ID].MissedSyncs, "a selected subset is not evidence")

	f.sync(t, listing("other"))
	require.Equal(t, 1, f.offerings.rows[pm.ID].MissedSyncs)
	require.Nil(t, f.offerings.rows[pm.ID].PausedAt, "one miss does not pause")
}

func TestInboxSyncInvalidatesAfterACommittedCostWhenALaterGroupFails(t *testing.T) {
	f := newInboxFixture()
	invalidations := 0
	f.s.inbox.Invalidate = func() { invalidations++ }
	pm := f.offering(f.provider, "acme/alpha", true)
	active := true
	beta := &ModelCatalog{ID: 2, PublicID: "acme/beta", ModelDisplayName: "Beta", Active: &active, Lifecycle: LifecycleLive}
	f.catalogs.rows[beta.PublicID] = beta
	betaID := beta.ID
	require.NoError(t, f.offerings.Create(context.Background(), &ProviderModel{ProviderID: f.provider.ID, Kind: f.provider.Kind,
		ModelCatalogID: &betaID, ModelPublicID: beta.PublicID, ModelDisplayName: "Beta", ProviderOriginalModelID: "acme/beta",
		Active: true, Pricing: legacyPrice}))
	f.sync(t, listing("acme/alpha", "acme/beta"))
	invalidations = 0

	f.catalogs.lockErr = map[uint]error{beta.ID: errors.New("lock failed")}
	f.stamps.clock = f.stamps.clock.Add(time.Hour)
	_, err := f.s.SyncProviderModelsWithOptions(context.Background(), f.provider, f.s.ListingStart(), []chat.Model{pricedListing("acme/alpha", 1)}, true)
	require.Error(t, err, "the later group fails the sync")
	require.Len(t, f.prices.synced(pm.ID), 1, "the earlier group's cost committed")
	require.Equal(t, 1, invalidations, "the committed cost cleared the caches although the sync failed")
}

func TestInboxSyncInvalidatesRoutingAfterAPauseOrResumeCommits(t *testing.T) {
	f := newInboxFixture()
	invalidations := 0
	f.s.inbox.Invalidate = func() { invalidations++ }
	committedAt := uint64(0)
	f.tx.afterCommit = func() { committedAt = CatalogVersion() }
	pm := f.offering(f.provider, "acme/alpha", true)
	f.offering(f.other, "acme/alpha", true)
	f.sync(t, listing("acme/alpha", "other"))
	f.sync(t, listing("other"))
	require.Zero(t, invalidations, "a miss alone changes no routing")

	f.sync(t, listing("other"))
	require.NotNil(t, f.offerings.rows[pm.ID].PausedAt)
	require.Equal(t, 1, invalidations, "the pause invalidates once committed")
	require.Greater(t, CatalogVersion(), committedAt, "the version moves after the pause commits")

	f.sync(t, listing("acme/alpha", "other"))
	require.Nil(t, f.offerings.rows[pm.ID].PausedAt)
	require.Equal(t, 2, invalidations, "the resume invalidates once committed")
	require.Greater(t, CatalogVersion(), committedAt, "the version moves after the resume commits")
}

func TestInboxSyncPausesAfterTwoMissesAndResumes(t *testing.T) {
	f := newInboxFixture()
	pm := f.offering(f.provider, "acme/alpha", true)
	f.offering(f.other, "acme/alpha", true)
	f.sync(t, listing("acme/alpha", "other"))

	paused := counterValue(catalogOfferingPaused.WithLabelValues(PausedReasonMissedSyncs))
	resumed := counterValue(catalogOfferingResumed)
	f.sync(t, listing("other"))
	require.Nil(t, f.offerings.rows[pm.ID].PausedAt)
	f.sync(t, listing("other"))
	row := f.offerings.rows[pm.ID]
	require.Equal(t, 2, row.MissedSyncs)
	require.NotNil(t, row.PausedAt, "two misses pause")
	require.Equal(t, PausedReasonMissedSyncs, row.PausedReason)
	require.True(t, row.Active, "a pause keeps active")
	require.Equal(t, paused+1, counterValue(catalogOfferingPaused.WithLabelValues(PausedReasonMissedSyncs)))
	require.Contains(t, f.catalogs.locked, f.model.ID, "the pause takes the model's lock")

	f.sync(t, listing("acme/alpha", "other"))
	row = f.offerings.rows[pm.ID]
	require.Nil(t, row.PausedAt, "the model is listed again: resumed")
	require.Zero(t, row.MissedSyncs)
	require.Equal(t, resumed+1, counterValue(catalogOfferingResumed))
}

func TestInboxSyncResumesAnOfferingStoredWithSurroundingSpaces(t *testing.T) {
	f := newInboxFixture()
	pm := f.offering(f.provider, " m0 ", true)
	f.offering(f.other, "acme/alpha", true)
	f.sync(t, listing("m0", "other"))
	row := f.discovery.byUpstream("m0")
	require.NotNil(t, row)
	id := pm.ID
	row.ProviderModelID = &id
	at := time.Now()
	f.offerings.rows[pm.ID].MissedSyncs, f.offerings.rows[pm.ID].PausedAt, f.offerings.rows[pm.ID].PausedReason =
		2, &at, PausedReasonMissedSyncs

	f.sync(t, listing("m0", "other"))
	got := f.offerings.rows[pm.ID]
	require.Zero(t, got.MissedSyncs, "the listed row resets the count")
	require.Nil(t, got.PausedAt, "the listed row resumes the missed-syncs pause")
}

func TestInboxSyncNeverResumesAnAdminPause(t *testing.T) {
	f := newInboxFixture()
	pm := f.offering(f.provider, "acme/alpha", true)
	f.offering(f.other, "acme/alpha", true)
	f.sync(t, listing("acme/alpha"))
	at := time.Now()
	f.offerings.rows[pm.ID].PausedAt, f.offerings.rows[pm.ID].PausedReason = &at, PausedReasonAdmin
	f.offerings.rows[pm.ID].MissedSyncs = 3

	f.sync(t, listing("acme/alpha"))
	row := f.offerings.rows[pm.ID]
	require.NotNil(t, row.PausedAt, "an admin pause stays")
	require.Equal(t, PausedReasonAdmin, row.PausedReason)
	require.Zero(t, row.MissedSyncs, "the count still resets")
}

func TestInboxSyncNeverPausesTheLastEligibleOffering(t *testing.T) {
	f := newInboxFixture()
	pm := f.offering(f.provider, "acme/alpha", true)
	f.offering(f.other, "acme/alpha", false)
	f.sync(t, listing("acme/alpha", "other"))

	alerts := counterValue(catalogLastOfferingGone)
	f.sync(t, listing("other"))
	f.sync(t, listing("other"))
	row := f.offerings.rows[pm.ID]
	require.Nil(t, row.PausedAt, "the last eligible offering keeps serving")
	require.Equal(t, 2, row.MissedSyncs, "it still shows as gone")
	require.Equal(t, alerts+1, counterValue(catalogLastOfferingGone), "an alert instead of a pause")

	f.offerings.rows[2].Active = true
	f.other.Active = false
	f.sync(t, listing("other"))
	require.Nil(t, f.offerings.rows[pm.ID].PausedAt)
	require.Equal(t, alerts+2, counterValue(catalogLastOfferingGone))

	f.other.Active = true
	f.sync(t, listing("other"))
	require.NotNil(t, f.offerings.rows[pm.ID].PausedAt)
}

func TestInboxSyncTruncatesAnOversizedRaw(t *testing.T) {
	f := newInboxFixture()
	big := chat.Model{ID: "huge", Raw: map[string]any{"id": "huge", "blob": strings.Repeat("x", MaxDiscoveredRawBytes+10)}}
	f.sync(t, []chat.Model{big})
	row := f.discovery.byUpstream("huge")
	require.NotNil(t, row)
	var marker map[string]any
	require.NoError(t, json.Unmarshal(row.Raw, &marker))
	require.Equal(t, true, marker["truncated"])
}

func TestInboxSyncNativeFeedBecomesReportedPriceAndSyncedCost(t *testing.T) {
	f := newInboxFixture()
	price := nativePriceFixture()
	key := "anthropic/" + price.ID
	active := true
	f.model.PublicID = key
	f.model.Active = &active
	f.catalogs.rows = map[string]*ModelCatalog{key: f.model}
	f.provider.Kind = ProviderAnthropic
	f.provider.Metadata = map[string]string{NativeModelsMetadata: "configured"}
	sync := func(prices ...NativePrice) {
		natives := []claudepool.NativeModel{}
		for _, p := range prices {
			natives = append(natives, claudepool.NativeModel{ID: p.ID})
		}
		models, err := PricedNativeModels(natives, NativePriceDocument{Version: "v1", Models: prices})
		require.NoError(t, err)
		_, err = f.s.SyncProviderModelsWithOptions(context.Background(), f.provider, f.s.ListingStart(), models, true)
		require.NoError(t, err)
	}
	sync(price)
	row := f.discovery.byUpstream(price.ID)
	require.NotNil(t, row)
	require.NotNil(t, row.ReportedPrice)
	require.Len(t, row.ReportedPrice.Lines, 4)
	require.NotNil(t, row.ProviderModelID, "the exact match is mapped")
	pm := f.offerings.rows[*row.ProviderModelID]
	require.False(t, pm.Active, "auto-enable is ignored")
	require.Empty(t, pm.Pricing.Lines)
	require.Len(t, f.prices.synced(pm.ID), 1)

	price.Output = "30"
	sync(price)
	require.Len(t, f.prices.synced(pm.ID), 2, "a feed change appends a synced cost")
	require.Empty(t, f.offerings.rows[pm.ID].Pricing.Lines)

	f.offerings.rows[pm.ID].Active = true
	f.offering(f.other, price.ID, true)
	other := nativePriceFixture()
	other.ID = "claude-other-test"
	for i := 0; i < 3; i++ {
		f.stamps.clock = f.stamps.clock.Add(time.Hour)
		sync(other)
	}
	require.Zero(t, f.offerings.rows[pm.ID].MissedSyncs)
	require.Nil(t, f.offerings.rows[pm.ID].PausedAt)
	require.NotNil(t, f.discovery.byUpstream(other.ID), "discovery still records the feed")
}

func TestParseCatalogSyncMode(t *testing.T) {
	require.Equal(t, CatalogSyncInbox, ParseCatalogSyncMode(" Inbox "))
	require.Equal(t, CatalogSyncLegacy, ParseCatalogSyncMode(""))
	require.Equal(t, CatalogSyncLegacy, ParseCatalogSyncMode("legacy"))
	require.Equal(t, CatalogSyncLegacy, ParseCatalogSyncMode("bogus"))
	require.Equal(t, CatalogSyncLegacy, NewProviderService(nil, nil, nil, nil).CatalogSyncMode())
}

func TestLegacySyncCreatesLiveModels(t *testing.T) {
	cr := &singleCatalogRepo{nativeCatalogRepo{rows: map[string]*ModelCatalog{}}}
	svc := NewModelCatalogService(cr)
	catalogs, created, err := svc.BatchUpsertCatalogs(context.Background(), &Provider{ID: 1, Kind: ProviderCustom}, listing("fresh"))
	require.NoError(t, err)
	for id, c := range catalogs {
		require.True(t, created[id])
		require.Equal(t, LifecycleLive, c.Lifecycle)
	}
	c, isNew, err := svc.UpsertCatalog(context.Background(), &Provider{ID: 1, Kind: ProviderCustom}, chat.Model{ID: "single", Raw: map[string]any{}})
	require.NoError(t, err)
	require.True(t, isNew)
	require.Equal(t, LifecycleLive, c.Lifecycle)
}

type singleCatalogRepo struct{ nativeCatalogRepo }

func (r *singleCatalogRepo) FindByPublicID(_ context.Context, id string) (*ModelCatalog, error) {
	return r.rows[id], nil
}

func counterValue(c prometheus.Counter) float64 {
	var m dto.Metric
	if err := c.Write(&m); err != nil {
		return -1
	}
	return m.GetCounter().GetValue()
}

func TestInboxSyncCountsOneMissPerGap(t *testing.T) {
	f := newInboxFixture()
	pm := f.offering(f.provider, "acme/alpha", true)
	f.offering(f.other, "acme/alpha", true)
	f.sync(t, listing("acme/alpha", "other"))

	f.sync(t, listing("other"))
	require.Equal(t, 1, f.offerings.rows[pm.ID].MissedSyncs)
	for i := 0; i < 3; i++ {
		f.stamps.clock = f.stamps.clock.Add(time.Minute)
		_, err := f.s.SyncProviderModelsWithOptions(context.Background(), f.provider, f.s.ListingStart(), listing("other"), false)
		require.NoError(t, err)
	}
	require.Equal(t, 1, f.offerings.rows[pm.ID].MissedSyncs)
	require.Nil(t, f.offerings.rows[pm.ID].PausedAt)
	f.stamps.clock = f.stamps.clock.Add(time.Minute)
	_, err := f.s.SyncProviderModelsWithOptions(context.Background(), f.provider, f.s.ListingStart(), listing("acme/alpha", "other"), false)
	require.NoError(t, err)
	require.Zero(t, f.offerings.rows[pm.ID].MissedSyncs)
}

func TestInboxSubsetSyncsDoNotSuppressMissCounting(t *testing.T) {
	f := newInboxFixture()
	pm := f.offering(f.provider, "acme/alpha", true)
	f.offering(f.other, "acme/alpha", true)
	f.sync(t, listing("acme/alpha", "other"))
	selected := []string{"other"}
	for i := 0; i < GoneAfterMissedSyncs; i++ {
		f.stamps.clock = f.stamps.clock.Add(time.Hour)
		_, err := f.s.SyncProviderModelsWithSelection(context.Background(), f.provider, f.s.ListingStart(), listing("other"), false, &selected)
		require.NoError(t, err)
		require.Equal(t, f.stamps.clock, f.stamps.last[f.provider.ID], "the subset sync is still recorded")
		f.stamps.clock = f.stamps.clock.Add(time.Minute)
		_, err = f.s.SyncProviderModelsWithOptions(context.Background(), f.provider, f.s.ListingStart(), listing("other"), false)
		require.NoError(t, err)
	}
	row := f.offerings.rows[pm.ID]
	require.Equal(t, GoneAfterMissedSyncs, row.MissedSyncs)
	require.NotNil(t, row.PausedAt, "paused despite a subset sync before every full sync")
}

func TestInboxSelectionSyncResetsListedCounts(t *testing.T) {
	f := newInboxFixture()
	pm := f.offering(f.provider, "acme/alpha", true)
	f.offering(f.other, "acme/alpha", true)
	f.sync(t, listing("acme/alpha", "other"))
	f.sync(t, listing("other"))
	require.Equal(t, 1, f.offerings.rows[pm.ID].MissedSyncs)
	selected := []string{"acme/alpha"}
	f.stamps.clock = f.stamps.clock.Add(time.Hour)
	_, err := f.s.SyncProviderModelsWithSelection(context.Background(), f.provider, f.s.ListingStart(), listing("acme/alpha", "other"), false, &selected)
	require.NoError(t, err)
	require.Zero(t, f.offerings.rows[pm.ID].MissedSyncs)
}

func TestInboxSyncKeepsAnAdminIgnore(t *testing.T) {
	f := newInboxFixture()
	f.offering(f.provider, "acme/alpha", true)
	f.discovery.ignoreOnMap = "acme/alpha"
	f.sync(t, listing("acme/alpha"))
	row := f.discovery.byUpstream("acme/alpha")
	require.NotNil(t, row.IgnoredAt)
	require.Nil(t, row.ProviderModelID, "the admin's ignore stands")
}

func TestInboxSyncSetsTheAtRiskGauge(t *testing.T) {
	f := newInboxFixture()
	f.provider.PublicID = "prov_at_risk_test"
	pm := f.offering(f.provider, "acme/alpha", true)
	f.sync(t, listing("acme/alpha", "other"))
	gauge := func() float64 {
		var m dto.Metric
		require.NoError(t, catalogLastOfferingAtRisk.WithLabelValues("prov_at_risk_test").Write(&m))
		return m.GetGauge().GetValue()
	}
	require.Zero(t, gauge())
	f.sync(t, listing("other"))
	f.sync(t, listing("other"))
	require.Nil(t, f.offerings.rows[pm.ID].PausedAt)
	require.Equal(t, float64(1), gauge())
	f.sync(t, listing("acme/alpha", "other"))
	require.Zero(t, gauge(), "listed again: no longer at risk")
}

func TestInboxSyncCountsMissesForAnOfferingWithNoDiscoveredRow(t *testing.T) {
	f := newInboxFixture()
	gone := f.offering(f.provider, "acme/alpha", true)
	f.offering(f.other, "acme/alpha", true)

	f.sync(t, listing("other"))
	require.Nil(t, f.discovery.byUpstream("acme/alpha"), "the delisted offering never got a row")
	require.Equal(t, 1, f.offerings.rows[gone.ID].MissedSyncs)

	_, err := f.s.SyncProviderModelsWithOptions(context.Background(), f.provider, f.s.ListingStart(), listing("other"), true)
	require.NoError(t, err)
	require.Equal(t, 1, f.offerings.rows[gone.ID].MissedSyncs, "the debounce still holds")

	f.sync(t, listing("other"))
	row := f.offerings.rows[gone.ID]
	require.Equal(t, 2, row.MissedSyncs)
	require.NotNil(t, row.PausedAt, "two misses pause it")
	require.Equal(t, PausedReasonMissedSyncs, row.PausedReason)

	kept := f.offering(f.provider, "", true)
	remapped := f.offering(f.provider, "alpha-legacy-id", true)
	f.sync(t, listing("other", "acme/alpha"))
	require.Zero(t, f.offerings.rows[kept.ID].MissedSyncs, "no stored upstream id: its listed model key keeps it")
	require.Equal(t, 1, f.offerings.rows[remapped.ID].MissedSyncs, "its stored upstream id is not listed")
}

func TestInboxNativeSyncCountsNoMissForAnOfferingWithNoDiscoveredRow(t *testing.T) {
	f := newInboxFixture()
	gone := f.offering(f.provider, "acme/alpha", true)
	f.stamps.clock = f.stamps.clock.Add(time.Hour)
	_, err := f.s.syncToInbox(context.Background(), f.provider, f.s.ListingStart(), listing("other"), nil, false)
	require.NoError(t, err)
	require.Zero(t, f.offerings.rows[gone.ID].MissedSyncs, "native discovery counts no misses")
}

func TestInboxSyncKeepsTheLastOfferingOfEachModelKey(t *testing.T) {
	f := newInboxFixture()
	pm := f.offering(f.provider, "acme/alpha", true)
	sibling := f.offering(f.other, "acme/alpha-b", true)
	f.offerings.rows[sibling.ID].ModelPublicID = "acme/alpha-b"
	f.sync(t, listing("acme/alpha", "other"))

	f.sync(t, listing("other"))
	f.sync(t, listing("other"))
	row := f.offerings.rows[pm.ID]
	require.Equal(t, 2, row.MissedSyncs)
	require.Nil(t, row.PausedAt, "another key's offering is no replacement")

	f.offering(f.other, "acme/alpha", true)
	f.sync(t, listing("other"))
	require.NotNil(t, f.offerings.rows[pm.ID].PausedAt)
}

func TestInboxSyncPausesOnlyWhenTheNextRoutedOfferingIsBillable(t *testing.T) {
	f := newInboxFixture()
	f.provider.PublicID = "prov_routed_pause_test"
	third := &Provider{ID: 3, DisplayName: "Third", Kind: ProviderCustom, Active: true}
	f.providers.rows[3] = third
	gone := f.offering(f.provider, "acme/alpha", true)
	next := f.offering(f.other, "acme/alpha", true)
	f.offerings.rows[next.ID].Pricing = Pricing{Lines: []PriceLine{{Unit: Per1KPromptTokens, Amount: 2, Currency: "USD"}}}
	backup := f.offering(third, "acme/alpha", true)
	f.offerings.rows[backup.ID].Pricing = Pricing{Lines: []PriceLine{
		{Unit: Per1KPromptTokens, Amount: 3, Currency: "USD"}, {Unit: Per1KCompletionTokens, Amount: 3, Currency: "USD"}}}
	gauge := func() float64 {
		var m dto.Metric
		require.NoError(t, catalogLastOfferingAtRisk.WithLabelValues("prov_routed_pause_test").Write(&m))
		return m.GetGauge().GetValue()
	}
	alerts := counterValue(catalogLastOfferingGone)

	f.sync(t, listing("acme/alpha", "other"))
	f.sync(t, listing("other"))
	f.sync(t, listing("other"))
	row := f.offerings.rows[gone.ID]
	require.Equal(t, 2, row.MissedSyncs)
	require.Nil(t, row.PausedAt, "routing would select the prompt-only offering: left running")
	require.Equal(t, float64(1), gauge())
	require.Equal(t, alerts+1, counterValue(catalogLastOfferingGone))

	f.offerings.rows[next.ID].Pricing = Pricing{Lines: []PriceLine{{Unit: Per1KPromptTokens, Amount: 9, Currency: "USD"}}}
	f.sync(t, listing("other"))
	require.NotNil(t, f.offerings.rows[gone.ID].PausedAt)
	require.Zero(t, gauge())
}

func TestInboxSyncPausesAMissedOfferingThatServesNothing(t *testing.T) {
	f := newInboxFixture()
	f.provider.PublicID = "prov_inactive_pause_test"
	gauge := func() float64 {
		var m dto.Metric
		require.NoError(t, catalogLastOfferingAtRisk.WithLabelValues("prov_inactive_pause_test").Write(&m))
		return m.GetGauge().GetValue()
	}
	pm := f.offering(f.provider, "acme/alpha", false)
	alerts := counterValue(catalogLastOfferingGone)

	f.sync(t, listing("acme/alpha", "other"))
	f.sync(t, listing("other"))
	f.sync(t, listing("other"))
	row := f.offerings.rows[pm.ID]
	require.Equal(t, 2, row.MissedSyncs)
	require.NotNil(t, row.PausedAt, "an inactive offering is not routed: pausing it changes no routing")
	require.Equal(t, PausedReasonMissedSyncs, row.PausedReason)
	require.False(t, row.Active, "sync never activates")
	require.Zero(t, gauge())
	require.Equal(t, alerts, counterValue(catalogLastOfferingGone))
}

func TestInboxSyncResumesOnlyWhenTheRoutedOfferingStaysBillable(t *testing.T) {
	f := newInboxFixture()
	f.provider.PublicID = "prov_routed_resume_test"
	gauge := func() float64 {
		var m dto.Metric
		require.NoError(t, catalogLastOfferingAtRisk.WithLabelValues("prov_routed_resume_test").Write(&m))
		return m.GetGauge().GetValue()
	}
	pm := f.offering(f.provider, "acme/alpha", true)
	sibling := f.offering(f.other, "acme/alpha", true)
	f.offerings.rows[sibling.ID].Pricing = Pricing{Lines: []PriceLine{
		{Unit: Per1KPromptTokens, Amount: 3, Currency: "USD"}, {Unit: Per1KCompletionTokens, Amount: 3, Currency: "USD"}}}
	f.sync(t, listing("acme/alpha"))
	paused := f.stamps.clock.Add(-time.Minute)
	row := f.offerings.rows[pm.ID]
	row.Pricing = Pricing{Lines: []PriceLine{{Unit: Per1KPromptTokens, Amount: 1, Currency: "USD"}}}
	row.MissedSyncs, row.PausedAt, row.PausedReason = 2, &paused, PausedReasonMissedSyncs
	resumed := counterValue(catalogOfferingResumed)
	alerts := counterValue(catalogLastOfferingGone)

	f.sync(t, listing("acme/alpha"))
	row = f.offerings.rows[pm.ID]
	require.NotNil(t, row.PausedAt, "resuming would route the key to the prompt-only offering: left paused")
	require.Equal(t, PausedReasonMissedSyncs, row.PausedReason)
	require.Equal(t, resumed, counterValue(catalogOfferingResumed))
	require.Equal(t, alerts+1, counterValue(catalogLastOfferingGone))
	require.Equal(t, float64(1), gauge())

	f.offerings.rows[sibling.ID].Pricing = Pricing{Lines: []PriceLine{{Unit: Per1KPromptTokens, Amount: 3, Currency: "USD"}}}
	f.sync(t, listing("acme/alpha"))
	require.Nil(t, f.offerings.rows[pm.ID].PausedAt, "already unbillable key: resumed")
	require.Equal(t, resumed+1, counterValue(catalogOfferingResumed))
	require.Zero(t, gauge())
}

func TestInboxSyncSkipsALinkWhenTheRawStoredIDChangedBeforeTheLock(t *testing.T) {
	f := newInboxFixture()
	pm := f.offering(f.provider, " m0 ", true)
	f.catalogs.onLock = func(*inboxCatalogs) {
		f.offerings.rows[pm.ID].ProviderOriginalModelID = "m0"
	}
	f.sync(t, listing("m0"))
	require.Contains(t, f.catalogs.locked, f.model.ID, "the link takes the model's lock")
	require.Nil(t, f.discovery.byUpstream("m0").ProviderModelID, "the raw stored id changed under the lock")
}

func TestInboxSyncSkipsALinkToAnOfferingRemappedBeforeTheLock(t *testing.T) {
	f := newInboxFixture()
	pm := f.offering(f.provider, "acme/alpha", true)
	f.catalogs.onLock = func(*inboxCatalogs) {
		f.offerings.rows[pm.ID].ProviderOriginalModelID = "acme/alpha-v2"
	}
	f.sync(t, listing("acme/alpha"))
	require.Contains(t, f.catalogs.locked, f.model.ID, "the link takes the model's lock")
	require.Nil(t, f.discovery.byUpstream("acme/alpha").ProviderModelID, "the remapped offering no longer forwards the row's id")

	f.offerings.rows[pm.ID].ProviderOriginalModelID = "acme/alpha"
	f.sync(t, listing("acme/alpha"))
	require.Equal(t, &pm.ID, f.discovery.byUpstream("acme/alpha").ProviderModelID)
}

func TestInboxSyncSkipsALinkToAnOfferingMovedBeforeTheLock(t *testing.T) {
	t.Run("model key changed", func(t *testing.T) {
		f := newInboxFixture()
		pm := f.offering(f.provider, "acme/alpha", true)
		f.catalogs.onLock = func(*inboxCatalogs) {
			f.offerings.rows[pm.ID].ModelPublicID = "acme/alpha-renamed"
		}
		f.sync(t, listing("acme/alpha"))
		require.Contains(t, f.catalogs.locked, f.model.ID)
		require.Nil(t, f.discovery.byUpstream("acme/alpha").ProviderModelID, "the offering now serves another key")
	})
	t.Run("model changed", func(t *testing.T) {
		f := newInboxFixture()
		pm := f.offering(f.provider, "acme/alpha", true)
		other := f.model.ID + 1
		f.catalogs.onLock = func(*inboxCatalogs) {
			f.offerings.rows[pm.ID].ModelCatalogID = &other
		}
		f.sync(t, listing("acme/alpha"))
		require.Contains(t, f.catalogs.locked, f.model.ID)
		require.Nil(t, f.discovery.byUpstream("acme/alpha").ProviderModelID, "the offering now belongs to another model")
	})
}

func TestInboxSyncLinksAModelLessOfferingUnderTheKeyLock(t *testing.T) {
	f := newInboxFixture()
	pm := f.offering(f.provider, "acme/alpha", true)
	f.offerings.rows[pm.ID].ModelCatalogID = nil
	f.offerings.onKeyLock = func() {
		f.offerings.rows[pm.ID].ProviderOriginalModelID = "acme/alpha-v2"
	}
	f.sync(t, listing("acme/alpha"))
	require.Contains(t, f.offerings.locked, "key:acme/alpha", "the link takes the model-key lock")
	require.Nil(t, f.discovery.byUpstream("acme/alpha").ProviderModelID, "remapped before the key lock: not linked")

	f.offerings.rows[pm.ID].ProviderOriginalModelID = "acme/alpha"
	f.sync(t, listing("acme/alpha"))
	require.Equal(t, &pm.ID, f.discovery.byUpstream("acme/alpha").ProviderModelID)
}

func TestInboxSyncOlderSightingKeepsANewerFirstMiss(t *testing.T) {
	f := newInboxFixture()
	clock := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	f.s.inbox.Now = func() time.Time { return clock }
	pm := f.offering(f.provider, "acme/alpha", true)
	f.offering(f.other, "acme/alpha", true)
	f.sync(t, listing("acme/alpha", "other"))
	require.Zero(t, f.offerings.rows[pm.ID].MissedSyncs)

	older := clock.Add(time.Hour)
	newer := older.Add(time.Minute)
	clock = older
	f.catalogs.onLock = func(*inboxCatalogs) {
		clock = newer
		f.sync(t, listing("other"))
		row := f.offerings.rows[pm.ID]
		require.Equal(t, 1, row.MissedSyncs, "the newer sync applied the first miss")
		require.NotNil(t, row.LastMissListedAt)
		require.True(t, row.LastMissListedAt.Equal(newer), "the miss records its listing time")
	}
	f.sync(t, listing("acme/alpha", "other"))
	require.Nil(t, f.catalogs.onLock, "the newer sync ran inside the older one's lock")
	require.Equal(t, 1, f.offerings.rows[pm.ID].MissedSyncs, "the older sighting does not reset the newer miss")

	clock = newer.Add(time.Hour)
	f.sync(t, listing("other"))
	row := f.offerings.rows[pm.ID]
	require.Equal(t, 2, row.MissedSyncs)
	require.NotNil(t, row.PausedAt, "the second miss pauses")
	require.Equal(t, PausedReasonMissedSyncs, row.PausedReason)

	clock = clock.Add(time.Hour)
	f.sync(t, listing("acme/alpha", "other"))
	row = f.offerings.rows[pm.ID]
	require.Zero(t, row.MissedSyncs)
	require.Nil(t, row.PausedAt)
}

func TestInboxSyncDelayedOlderListingKeepsNewerMissesAndPause(t *testing.T) {
	f := newInboxFixture()
	clock := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	f.s.inbox.Now = func() time.Time { return clock }
	pm := f.offering(f.provider, "acme/alpha", true)
	f.offering(f.other, "acme/alpha", true)
	f.sync(t, listing("acme/alpha", "other"))

	clock = clock.Add(time.Hour)
	delayedListedAt := f.s.ListingStart()
	for i := 0; i < 2; i++ {
		clock = clock.Add(time.Minute)
		f.sync(t, listing("other"))
	}
	row := f.offerings.rows[pm.ID]
	require.Equal(t, 2, row.MissedSyncs)
	require.NotNil(t, row.PausedAt, "the second newer miss pauses")

	clock = clock.Add(time.Minute)
	f.stamps.clock = f.stamps.clock.Add(time.Hour)
	_, err := f.s.SyncProviderModelsWithOptions(context.Background(), f.provider, delayedListedAt, listing("acme/alpha", "other"), true)
	require.NoError(t, err)
	row = f.offerings.rows[pm.ID]
	require.Equal(t, 2, row.MissedSyncs, "the older listing does not reset the newer misses")
	require.NotNil(t, row.PausedAt, "nor resume the pause")
	require.Equal(t, PausedReasonMissedSyncs, row.PausedReason)
}

func TestInboxSyncRequiresTheListingStart(t *testing.T) {
	f := newInboxFixture()
	_, err := f.s.SyncProviderModelsWithOptions(context.Background(), f.provider, time.Time{}, listing("acme/alpha"), true)
	require.Error(t, err)
	require.Empty(t, f.discovery.rows)
}

func TestInboxSyncSkipsIDsPostgresCannotStore(t *testing.T) {
	require.True(t, PostgresStorableText("acme/alpha"))
	require.False(t, PostgresStorableText("nul\x00id"))
	require.False(t, PostgresStorableText("bad\xffutf8"))

	f := newInboxFixture()
	f.sync(t, listing("nul\x00id", "good-one", "bad\xffutf8", "good-two"))
	got := []string{}
	for _, d := range f.discovery.rows {
		got = append(got, d.UpstreamModelID)
	}
	require.ElementsMatch(t, []string{"good-one", "good-two"}, got)
}

func TestInboxSyncDropsAReportedPriceJSONBCannotStore(t *testing.T) {
	f := newInboxFixture()
	bad := chat.Model{ID: "nul-unit", Raw: map[string]any{"id": "nul-unit", "pricing": map[string]any{
		"lines": []any{map[string]any{"unit": "per_1k_prompt\x00tokens", "amount": 1.0}},
	}}}
	f.sync(t, []chat.Model{bad, pricedListing("good-one", 2)})
	require.Len(t, f.discovery.rows, 2)
	byID := map[string]*DiscoveredModel{}
	for _, d := range f.discovery.rows {
		byID[d.UpstreamModelID] = d
	}
	require.NotNil(t, byID["nul-unit"], "the discovery row is kept")
	require.Nil(t, byID["nul-unit"].ReportedPrice, "the malformed reported price is dropped")
	require.NotEmpty(t, byID["nul-unit"].Raw)
	require.NotNil(t, byID["good-one"].ReportedPrice)
	for _, d := range f.discovery.rows {
		if d.ReportedPrice != nil {
			require.True(t, jsonbStorable(*d.ReportedPrice))
		}
	}
}

func TestInboxSyncStaleSightingQueryIsScopedToTheGroup(t *testing.T) {
	f := newInboxFixture()
	alpha := f.offering(f.provider, "acme/alpha", true)
	f.offering(f.other, "acme/alpha", true)
	betaModel := &ModelCatalog{ID: 2, PublicID: "acme/beta", ModelDisplayName: "Beta", Active: f.model.Active, Lifecycle: LifecycleLive}
	f.catalogs.rows[betaModel.PublicID] = betaModel
	betaID := betaModel.ID
	beta := &ProviderModel{ProviderID: f.provider.ID, Kind: f.provider.Kind, ModelCatalogID: &betaID, ModelPublicID: "acme/beta",
		ProviderOriginalModelID: "beta-up", Active: true, Pricing: legacyPrice}
	require.NoError(t, f.offerings.Create(context.Background(), beta))
	f.sync(t, listing("acme/alpha", "beta-up", "unrelated"))

	f.discovery.listed, f.discovery.sightings = 0, nil
	f.sync(t, listing("unrelated"))
	require.Equal(t, 1, f.offerings.rows[alpha.ID].MissedSyncs)
	require.Equal(t, 1, f.offerings.rows[beta.ID].MissedSyncs)
	require.Equal(t, 1, f.discovery.listed, "the provider's rows are read once per sync, not once per group")
	require.ElementsMatch(t, []SightingQuery{
		{OfferingIDs: []uint{alpha.ID}, UpstreamIDs: []string{"acme/alpha"}},
		{OfferingIDs: []uint{beta.ID}, UpstreamIDs: []string{"beta-up"}},
	}, f.discovery.sightings)
}

func (f *inboxFixture) fallbackKey(rate Pricing) (unpriced, source *ProviderModel) {
	off := &Provider{ID: 3, DisplayName: "Disabled", Kind: ProviderCustom, Active: false}
	f.providers.rows[3] = off
	unpriced = f.offering(f.other, "acme/alpha", true)
	f.offerings.rows[unpriced.ID].Pricing = Pricing{}
	otherModel := uint(2)
	source = &ProviderModel{ProviderID: off.ID, Kind: off.Kind, ModelCatalogID: &otherModel, ModelPublicID: f.model.PublicID,
		ModelDisplayName: "Alpha elsewhere", ProviderOriginalModelID: "alpha-off", Active: true, Pricing: rate}
	_ = f.offerings.Create(context.Background(), source)
	return f.offerings.rows[unpriced.ID], f.offerings.rows[source.ID]
}

func TestInboxSyncResumeJudgesTheModelKeyFallbackRate(t *testing.T) {
	f := newInboxFixture()
	f.provider.PublicID = "prov_fallback_resume_test"
	pm := f.offering(f.provider, "acme/alpha", true)
	_, source := f.fallbackKey(legacyPrice)
	f.sync(t, listing("acme/alpha"))
	paused := f.stamps.clock.Add(-time.Minute)
	row := f.offerings.rows[pm.ID]
	row.Pricing = Pricing{Lines: []PriceLine{{Unit: Per1KPromptTokens, Amount: 1, Currency: "USD"}}}
	row.MissedSyncs, row.PausedAt, row.PausedReason = 2, &paused, PausedReasonMissedSyncs
	resumed := counterValue(catalogOfferingResumed)
	alerts := counterValue(catalogLastOfferingGone)

	f.sync(t, listing("acme/alpha"))
	row = f.offerings.rows[pm.ID]
	require.NotNil(t, row.PausedAt, "resuming would route the key from the fallback-billed offering to the prompt-only one: left paused")
	require.Equal(t, resumed, counterValue(catalogOfferingResumed))
	require.Equal(t, alerts+1, counterValue(catalogLastOfferingGone))

	source.Pricing = Pricing{Lines: []PriceLine{{Unit: Per1KPromptTokens, Amount: 5, Currency: "USD"}}}
	f.sync(t, listing("acme/alpha"))
	require.Nil(t, f.offerings.rows[pm.ID].PausedAt, "no billable routed offering before: resumed")
	require.Equal(t, resumed+1, counterValue(catalogOfferingResumed))
}

func TestInboxSyncPauseJudgesTheModelKeyFallbackRate(t *testing.T) {
	for name, tc := range map[string]struct {
		rate  Pricing
		pause bool
	}{
		"complete fallback":    {legacyPrice, true},
		"prompt-only fallback": {Pricing{Lines: []PriceLine{{Unit: Per1KPromptTokens, Amount: 5, Currency: "USD"}}}, false},
	} {
		t.Run(name, func(t *testing.T) {
			f := newInboxFixture()
			gone := f.offering(f.provider, "acme/alpha", true)
			f.offerings.rows[gone.ID].Pricing = Pricing{Lines: []PriceLine{{Unit: Per1KPromptTokens, Amount: 1, Currency: "USD"}}}
			f.fallbackKey(tc.rate)
			alerts := counterValue(catalogLastOfferingGone)
			f.sync(t, listing("acme/alpha", "other"))
			f.sync(t, listing("other"))
			f.sync(t, listing("other"))
			row := f.offerings.rows[gone.ID]
			require.Equal(t, 2, row.MissedSyncs)
			if tc.pause {
				require.NotNil(t, row.PausedAt, "the unpriced offering left routed is billed at the complete model-wide rate")
				require.Equal(t, alerts, counterValue(catalogLastOfferingGone))
			} else {
				require.Nil(t, row.PausedAt, "the unpriced offering left routed is not billable at a prompt-only rate")
				require.Equal(t, alerts+1, counterValue(catalogLastOfferingGone))
			}
		})
	}
}

func TestInboxSyncBoundsTheExactMatchListingText(t *testing.T) {
	f := newInboxFixture()
	name := strings.Repeat("é", 300)
	category := strings.Repeat("c", 200) + "\x00"
	created := f.sync(t, []chat.Model{{ID: "acme/alpha", DisplayName: name, Raw: map[string]any{
		"id": "acme/alpha", "category": category, "provider_flags": map[string]any{"note": "a\x00b"}}}})
	require.Len(t, created, 1)
	pm := f.offerings.rows[created[0].ID]
	require.Equal(t, strings.Repeat("é", maxOfferingDisplayNameLen), pm.ModelDisplayName, "cut to 255 characters, not bytes")
	require.True(t, utf8.ValidString(pm.ModelDisplayName))
	require.Equal(t, strings.Repeat("c", maxOfferingCategoryLen), pm.Category)
	require.Nil(t, pm.ProviderFlags, "flags holding a NUL are dropped")
	require.False(t, pm.Active)

	require.Empty(t, storableText("\x00 \xff", maxOfferingDisplayNameLen))
	fallback := &ProviderModel{ModelDisplayName: "\x00\xff", ProviderOriginalModelID: "acme/alpha"}
	boundListingText(fallback, f.model)
	require.Equal(t, "Alpha", fallback.ModelDisplayName)
	fallback = &ProviderModel{ModelDisplayName: "\x00", ProviderOriginalModelID: "acme/alpha"}
	boundListingText(fallback, &ModelCatalog{})
	require.Equal(t, "acme/alpha", fallback.ModelDisplayName)
}

func (f *inboxFixture) sharedKeyModel(price Pricing) (*ModelCatalog, *ProviderModel) {
	active := true
	alt := &ModelCatalog{ID: 2, PublicID: "acme/alpha-alt", ModelDisplayName: "Alpha alt", Active: &active, Lifecycle: LifecycleLive}
	f.catalogs.rows[alt.PublicID] = alt
	third := &Provider{ID: 3, DisplayName: "Third", Kind: ProviderCustom, Active: true}
	f.providers.rows[3] = third
	pm := &ProviderModel{ProviderID: third.ID, Kind: third.Kind, ModelCatalogID: &alt.ID, ModelPublicID: f.model.PublicID,
		ModelDisplayName: "Alpha", ProviderOriginalModelID: "alpha-alt", Active: true, Pricing: price}
	_ = f.offerings.Create(context.Background(), pm)
	return alt, f.offerings.rows[pm.ID]
}

func completeAt(amount MicroUSD) Pricing {
	return Pricing{Lines: []PriceLine{{Unit: Per1KPromptTokens, Amount: amount, Currency: "USD"}, {Unit: Per1KCompletionTokens, Amount: amount, Currency: "USD"}}}
}

func TestInboxSyncPauseChecksEveryCatalogServingTheKey(t *testing.T) {
	f := newInboxFixture()
	gone := f.offering(f.provider, "acme/alpha", true)
	f.offerings.rows[gone.ID].Pricing = completeAt(1)
	sibling := f.offering(f.other, "acme/alpha-b", true)
	f.offerings.rows[sibling.ID].Pricing = completeAt(9)
	alt, _ := f.sharedKeyModel(Pricing{Lines: []PriceLine{{Unit: Per1KPromptTokens, Amount: 5, Currency: "USD"}}})
	alerts := counterValue(catalogLastOfferingGone)

	f.sync(t, listing("acme/alpha", "other"))
	f.sync(t, listing("other"))
	f.catalogs.locked = nil
	f.sync(t, listing("other"))
	row := f.offerings.rows[gone.ID]
	require.Equal(t, 2, row.MissedSyncs)
	require.Nil(t, row.PausedAt, "routing would select the other catalog's prompt-only offering: left running")
	require.Equal(t, alerts+1, counterValue(catalogLastOfferingGone))
	require.Equal(t, []uint{f.model.ID, alt.ID}, f.catalogs.locked,
		"both models serving the key are locked, in ascending id")

	off := false
	alt.Active, alt.Lifecycle = &off, LifecycleRetired
	f.sync(t, listing("other"))
	require.NotNil(t, f.offerings.rows[gone.ID].PausedAt, "a retired catalog's offering is no candidate: paused")
}

func TestInboxSyncResumeChecksEveryCatalogServingTheKey(t *testing.T) {
	f := newInboxFixture()
	pm := f.offering(f.provider, "acme/alpha", true)
	f.sharedKeyModel(completeAt(3))
	f.sync(t, listing("acme/alpha"))
	paused := f.stamps.clock.Add(-time.Minute)
	row := f.offerings.rows[pm.ID]
	row.Pricing = Pricing{Lines: []PriceLine{{Unit: Per1KPromptTokens, Amount: 1, Currency: "USD"}}}
	row.MissedSyncs, row.PausedAt, row.PausedReason = 2, &paused, PausedReasonMissedSyncs

	f.sync(t, listing("acme/alpha"))
	require.NotNil(t, f.offerings.rows[pm.ID].PausedAt, "resuming would route the key away from the other catalog's billable offering")
}

func TestInboxSyncRetriesAGroupWhenAModelJoinsTheKey(t *testing.T) {
	f := newInboxFixture()
	gone := f.offering(f.provider, "acme/alpha", true)
	backup := f.offering(f.other, "acme/alpha-b", true)
	f.offerings.rows[backup.ID].Pricing = completeAt(9)
	f.sync(t, listing("acme/alpha", "other"))
	f.sync(t, listing("other"))
	f.catalogs.onLock = func(*inboxCatalogs) {
		f.sharedKeyModel(Pricing{Lines: []PriceLine{{Unit: Per1KPromptTokens, Amount: 5, Currency: "USD"}}})
	}
	runs := f.tx.runs
	f.sync(t, listing("other"))
	require.Nil(t, f.offerings.rows[gone.ID].PausedAt, "the joining catalog's prompt-only offering would be selected: left running")
	require.Greater(t, f.tx.runs-runs, 1, "the group was run again")
}

func TestInboxSyncPausesAMissedOfferingOfARetiredModel(t *testing.T) {
	f := newInboxFixture()
	off := false
	f.model.Active, f.model.Lifecycle = &off, LifecycleRetired
	pm := f.offering(f.provider, "acme/alpha", true)
	alerts := counterValue(catalogLastOfferingGone)

	f.sync(t, listing("acme/alpha", "other"))
	f.sync(t, listing("other"))
	f.sync(t, listing("other"))
	require.NotNil(t, f.offerings.rows[pm.ID].PausedAt, "a retired model's offering serves nothing: paused")
	require.Equal(t, alerts, counterValue(catalogLastOfferingGone))
}

func (f *inboxFixture) offeringsRule(problems map[uint][]string) {
	f.s.inbox.OfferingProblems = func(_ context.Context, rows []*ProviderModel) (map[uint][]string, bool, error) {
		out := map[uint][]string{}
		for _, pm := range rows {
			if p := problems[pm.ID]; len(p) > 0 {
				out[pm.ID] = p
			}
		}
		return out, true, nil
	}
}

func TestInboxSyncUnderOfferingsDoesNotPauseOntoAnUnpricedSibling(t *testing.T) {
	f := newInboxFixture()
	pm := f.offering(f.provider, "acme/alpha", true)
	sibling := f.offering(f.other, "acme/alpha", true)
	f.offeringsRule(map[uint][]string{sibling.ID: {"no cost version (set a cost)"}})
	alerts := counterValue(catalogLastOfferingGone)
	f.sync(t, listing("acme/alpha", "other"))
	f.sync(t, listing("other"))
	f.sync(t, listing("other"))
	require.Nil(t, f.offerings.rows[pm.ID].PausedAt, "the only priced offering is left running")
	require.Greater(t, counterValue(catalogLastOfferingGone), alerts, "and the operator is alerted")

	f.offeringsRule(nil)
	f.sync(t, listing("other"))
	require.NotNil(t, f.offerings.rows[pm.ID].PausedAt, "a priced sibling serves: paused")
}

func TestInboxSyncUnderOfferingsPausesAnUnpricedOfferingBesideAnUnpricedSibling(t *testing.T) {
	f := newInboxFixture()
	pm := f.offering(f.provider, "acme/alpha", true)
	sibling := f.offering(f.other, "acme/alpha", true)
	f.offeringsRule(map[uint][]string{pm.ID: {"no cost version (set a cost)"}, sibling.ID: {"no cost version (set a cost)"}})
	f.sync(t, listing("acme/alpha", "other"))
	f.sync(t, listing("other"))
	f.sync(t, listing("other"))
	require.NotNil(t, f.offerings.rows[pm.ID].PausedAt)
}

func TestInboxSyncUnderOfferingsResumesOnlyAPricedOffering(t *testing.T) {
	for name, tc := range map[string]struct {
		problems []string
		resumed  bool
	}{
		"priced from its versions": {nil, true},
		"no cost version":          {[]string{"no cost version (set a cost)"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			f := newInboxFixture()
			pm := f.offering(f.provider, "acme/alpha", true)
			f.offering(f.other, "acme/alpha", true)
			f.sync(t, listing("acme/alpha", "other"))
			f.sync(t, listing("other"))
			f.sync(t, listing("other"))
			require.NotNil(t, f.offerings.rows[pm.ID].PausedAt)

			f.offeringsRule(map[uint][]string{pm.ID: tc.problems})
			f.sync(t, listing("acme/alpha", "other"))
			require.Equal(t, tc.resumed, f.offerings.rows[pm.ID].PausedAt == nil)
		})
	}
}

func TestInboxSyncUnderOfferingsPausesWithoutReadingTheLegacyColumn(t *testing.T) {
	f := newInboxFixture()
	pm := f.offering(f.provider, "acme/alpha", true)
	sibling := f.offering(f.other, "acme/alpha", true)
	f.offerings.rows[sibling.ID].Pricing = Pricing{Lines: []PriceLine{{Unit: Per1KPromptTokens, Amount: 1, Currency: "USD"}}}
	f.offeringsRule(nil)
	f.sync(t, listing("acme/alpha", "other"))
	f.sync(t, listing("other"))
	f.sync(t, listing("other"))
	require.NotNil(t, f.offerings.rows[pm.ID].PausedAt, "the sibling is routable and priced from its versions")

	alone := newInboxFixture()
	only := alone.offering(alone.provider, "acme/alpha", true)
	alone.offeringsRule(nil)
	alone.sync(t, listing("acme/alpha"))
	alone.sync(t, listing("other"))
	alone.sync(t, listing("other"))
	require.Nil(t, alone.offerings.rows[only.ID].PausedAt, "the last routable offering is left running")
}
