package organization

import (
	"context"

	"tokevo/contract/utils/platformerrors"
)

const (
	FeatureAnalytics               = "analytics"
	FeatureMemberUsageTransparency = "member_usage_transparency"
	FeatureInsights                = "insights"
	FeatureInsightsPromptSummaries = "insights_prompt_summaries"
	FeatureBYOK                    = "byok"
	FeatureDataCapture             = "data_capture"
	FeatureUsageReports            = "usage_reports"
	FeatureGuardrails              = "guardrails"
)

var LegacyFeatureAliases = map[string]string{
	"pulse":                  FeatureInsights,
	"pulse_prompt_summaries": FeatureInsightsPromptSummaries,
}

func CanonicalFeatureKey(key string) string {
	if canonical, ok := LegacyFeatureAliases[key]; ok {
		return canonical
	}
	return key
}

func canonicalFeatures(ctx context.Context, partial map[string]bool) (map[string]bool, error) {
	out := make(map[string]bool, len(partial))
	for k, v := range partial {
		key := CanonicalFeatureKey(k)
		if prev, seen := out[key]; seen && prev != v {
			return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation,
				"feature "+key+" is set to different values under its old and new names", nil, "6b1d3e0a-2c7f-4a58-9d41-0f8e5c2b7a13")
		}
		out[key] = v
	}
	return out, nil
}

func featureDefault(key string) bool {
	key = CanonicalFeatureKey(key)
	return key != FeatureInsights && key != FeatureInsightsPromptSummaries && key != FeatureBYOK && key != FeatureDataCapture &&
		key != FeatureUsageReports && key != FeatureGuardrails
}

const (
	OrgTemplateFullWorkspace = "full_workspace"
	OrgTemplateAPIOnly       = "api_only"
)

func KnownFeatures() []string {
	return []string{
		FeatureAnalytics,
		FeatureMemberUsageTransparency,
		FeatureInsights,
		FeatureInsightsPromptSummaries,
		FeatureBYOK,
		FeatureDataCapture,
		FeatureUsageReports,
		FeatureGuardrails,
	}
}

func IsValidFeatureKey(key string) bool {
	for _, k := range KnownFeatures() {
		if k == key {
			return true
		}
	}
	return false
}

func (o *Organization) FeatureEnabled(key string) bool {
	key = CanonicalFeatureKey(key)
	if o == nil || o.EnabledFeatures == nil {
		return featureDefault(key)
	}
	enabled, ok := o.EnabledFeatures[key]
	if !ok {
		return featureDefault(key)
	}
	return enabled
}

func (o *Organization) ResolvedFeatures() map[string]bool {
	out := make(map[string]bool, len(KnownFeatures())+len(LegacyFeatureAliases))
	for _, key := range KnownFeatures() {
		out[key] = o.FeatureEnabled(key)
	}
	for legacy, key := range LegacyFeatureAliases {
		out[legacy] = out[key]
	}
	return out
}

func featuresForTemplate(ctx context.Context, template string) (map[string]bool, error) {
	switch template {
	case "", OrgTemplateFullWorkspace:
		features := make(map[string]bool, len(KnownFeatures()))
		for _, key := range KnownFeatures() {
			features[key] = featureDefault(key)
		}
		return features, nil
	case OrgTemplateAPIOnly:
		features := make(map[string]bool, len(KnownFeatures()))
		for _, key := range KnownFeatures() {
			features[key] = false
		}
		return features, nil
	default:
		return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation,
			"unknown organization template: "+template, nil, "7d1f4c2a-9b3e-4a85-b6c1-0e2f5a8d3b94")
	}
}

func ValidateFeatureKeys(ctx context.Context, partial map[string]bool) error {
	for k := range partial {
		if !IsValidFeatureKey(k) {
			return platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation,
				"unknown feature key: "+k, nil, "2c8b5e1d-6f4a-4d92-a7b3-9e0c1f6a4d28")
		}
	}
	return nil
}

func MergeFeatures(ctx context.Context, current, partial map[string]bool) (map[string]bool, error) {
	partial, err := canonicalFeatures(ctx, partial)
	if err != nil {
		return nil, err
	}
	if err := ValidateFeatureKeys(ctx, partial); err != nil {
		return nil, err
	}
	merged := make(map[string]bool, len(current)+len(partial))
	for k, v := range current {
		merged[k] = v
	}
	for k, v := range partial {
		merged[k] = v
	}
	return merged, nil
}

func (s *Service) GetOrganizationFeatures(ctx context.Context, orgID uint) (map[string]bool, error) {
	org, err := s.resolveOrgOrDefault(ctx, orgID)
	if err != nil {
		return nil, err
	}
	return org.ResolvedFeatures(), nil
}

func (s *Service) UpdateOrganizationFeatures(ctx context.Context, orgID uint, partial map[string]bool) (map[string]bool, error) {
	partial, err := canonicalFeatures(ctx, partial)
	if err != nil {
		return nil, err
	}
	if err := ValidateFeatureKeys(ctx, partial); err != nil {
		return nil, err
	}
	org, err := s.requireOrg(ctx, orgID)
	if err != nil {
		return nil, err
	}
	if err := s.store.MergeOrganizationFeatures(ctx, org.ID, partial); err != nil {
		return nil, err
	}
	updated, err := s.requireOrg(ctx, org.ID)
	if err != nil {
		return nil, err
	}
	return updated.ResolvedFeatures(), nil
}

func (s *Service) FeatureEnabled(ctx context.Context, orgID uint, key string) (bool, error) {
	org, err := s.resolveOrgOrDefault(ctx, orgID)
	if err != nil {
		return false, err
	}
	return org.FeatureEnabled(key), nil
}
