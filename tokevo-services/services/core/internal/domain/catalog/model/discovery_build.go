package model

import (
	"encoding/json"
	"strings"

	"tokevo/core/internal/utils/httpclients/chat"
)

func chatModelOf(d DiscoveredModel) chat.Model {
	var m chat.Model
	if len(d.Raw) > 0 {
		if err := json.Unmarshal(d.Raw, &m); err != nil {
			m = chat.Model{}
		}
	}
	if m.Raw == nil {
		m.Raw = map[string]any{}
	}
	m.ID = strings.TrimSpace(d.UpstreamModelID)
	return m
}

func OfferingFromDiscovered(provider *Provider, catalog *ModelCatalog, d DiscoveredModel) *ProviderModel {
	catalogID := catalog.ID
	pm := buildProviderModelFromRaw(provider, &catalogID, chatModelOf(d))
	pm.ModelPublicID = catalog.PublicID
	pm.ProviderOriginalModelID = strings.TrimSpace(d.UpstreamModelID)
	boundListingText(pm, catalog)
	pm.TokenLimits = nil
	if d.ReportedLimits != nil {
		limits := *d.ReportedLimits
		pm.TokenLimits = &limits
	}
	pm.Pricing = Pricing{}
	pm.PricingSource = PricingSourceManual
	pm.Active = false
	return pm
}

func CatalogFromDiscovered(provider *Provider, d DiscoveredModel) *ModelCatalog {
	m := buildModelCatalogFromModel(provider, chatModelOf(d))
	boundCatalogText(m)
	return m
}

const (
	maxCatalogDisplayNameLen = 255
	maxCatalogFamilyLen      = 128
)

func boundCatalogText(m *ModelCatalog) {
	m.ModelDisplayName = storableText(m.ModelDisplayName, maxCatalogDisplayNameLen)
	m.Family = storableText(m.Family, maxCatalogFamilyLen)
	for _, p := range []**string{&m.Notes, &m.Description} {
		if *p == nil {
			continue
		}
		if s := strings.ReplaceAll(strings.ToValidUTF8(**p, ""), "\x00", ""); s != "" {
			*p = &s
		} else {
			*p = nil
		}
	}
	if m.Extras != nil && !jsonbStorable(m.Extras) {
		m.Extras = nil
	}
	if !jsonbStorable(m.Architecture) {
		m.Architecture = Architecture{}
	}
	if !jsonbStorable(m.SupportedParameters) {
		m.SupportedParameters = SupportedParameters{}
	}
}
