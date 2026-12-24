package usage

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"

	"tokevo/contract"
	"tokevo/core/internal/domain/limits/usagelimits"
	"tokevo/core/internal/domain/usage/usagetracking"
	"tokevo/core/internal/responses"
)

type usageLimitPolicyRequest struct {
	ScopeKind        usagelimits.ScopeKind        `json:"scope_kind"`
	OrganizationID   *uint                        `json:"organization_id,omitempty"`
	ScopeID          *uint                        `json:"scope_id,omitempty"`
	Allocation       *usagelimits.Allocation      `json:"allocation,omitempty"`
	WindowKind       *usagelimits.WindowKind      `json:"window_kind,omitempty"`
	WindowSeconds    *int                         `json:"window_seconds,omitempty"`
	RollingDays      *int                         `json:"rolling_days,omitempty"`
	StartsAt         *time.Time                   `json:"starts_at,omitempty"`
	EndsAt           *time.Time                   `json:"ends_at,omitempty"`
	TimeZone         string                       `json:"time_zone,omitempty"`
	ModelIDs         []string                     `json:"model_ids,omitempty"`
	ModelPatterns    []string                     `json:"model_patterns,omitempty"`
	Name             *string                      `json:"name,omitempty"`
	AlertThresholds  *[]int64                     `json:"alert_thresholds,omitempty"`
	LimitUSD         *decimal.Decimal             `json:"limit_usd,omitempty"`
	LimitRequests    *int64                       `json:"limit_requests,omitempty"`
	LimitTotalTokens *int64                       `json:"limit_total_tokens,omitempty"`
	Provider         *string                      `json:"provider,omitempty"`
	Model            *string                      `json:"model,omitempty"`
	Source           *string                      `json:"source,omitempty"`
	ExcludeOrgKey    bool                         `json:"exclude_org_key,omitempty"`
	Enabled          *bool                        `json:"enabled,omitempty"`
	EnforcementMode  *usagelimits.EnforcementMode `json:"enforcement_mode,omitempty"`
	Description      *string                      `json:"description,omitempty"`
	TagMatch         *[]string                    `json:"tag_match,omitempty"`
	TagKey           *string                      `json:"tag_key,omitempty"`
}

func (r usageLimitPolicyRequest) toPolicy() *usagelimits.Policy {
	enabled := true
	if r.Enabled != nil {
		enabled = *r.Enabled
	}
	allocation := usagelimits.AllocationShared
	if r.Allocation != nil {
		allocation = *r.Allocation
	}
	mode := usagelimits.EnforcementObserve
	if r.EnforcementMode != nil {
		mode = *r.EnforcementMode
	}
	windowKind := usagelimits.WindowFixed
	if r.WindowKind != nil {
		windowKind = *r.WindowKind
	}
	windowSeconds := usagelimits.DefaultWindowSeconds
	if r.WindowSeconds != nil {
		windowSeconds = *r.WindowSeconds
	}
	thresholds := append([]int64(nil), usagelimits.DefaultAlertThresholds...)
	if r.AlertThresholds != nil {
		thresholds = append([]int64{}, (*r.AlertThresholds)...)
	}
	return &usagelimits.Policy{
		ScopeKind:        r.ScopeKind,
		ScopeID:          r.ScopeID,
		OrganizationID:   r.OrganizationID,
		Allocation:       allocation,
		WindowKind:       windowKind,
		WindowSeconds:    windowSeconds,
		RollingDays:      r.RollingDays,
		StartsAt:         r.StartsAt,
		EndsAt:           r.EndsAt,
		TimeZone:         r.TimeZone,
		ModelIDs:         r.ModelIDs,
		ModelPatterns:    r.ModelPatterns,
		Name:             r.Name,
		AlertThresholds:  thresholds,
		LimitUSD:         r.LimitUSD,
		LimitRequests:    r.LimitRequests,
		LimitTotalTokens: r.LimitTotalTokens,
		Provider:         r.Provider,
		Model:            r.Model,
		Source:           r.Source,
		ExcludeOrgKey:    r.ExcludeOrgKey,
		Enabled:          enabled,
		EnforcementMode:  mode,
		Description:      r.Description,
		TagMatch:         tagMatchOf(r.TagMatch),
		TagKey:           r.TagKey,
	}
}

type usageLimitPolicyPatchRequest struct {
	cleared          map[string]bool
	ScopeKind        *usagelimits.ScopeKind       `json:"scope_kind,omitempty"`
	ScopeID          *uint                        `json:"scope_id,omitempty"`
	Allocation       *usagelimits.Allocation      `json:"allocation,omitempty"`
	WindowKind       *usagelimits.WindowKind      `json:"window_kind,omitempty"`
	WindowSeconds    *int                         `json:"window_seconds,omitempty"`
	RollingDays      *int                         `json:"rolling_days,omitempty"`
	StartsAt         *time.Time                   `json:"starts_at,omitempty"`
	EndsAt           *time.Time                   `json:"ends_at,omitempty"`
	TimeZone         *string                      `json:"time_zone,omitempty"`
	ModelIDs         *[]string                    `json:"model_ids,omitempty"`
	ModelPatterns    *[]string                    `json:"model_patterns,omitempty"`
	Name             *string                      `json:"name,omitempty"`
	AlertThresholds  *[]int64                     `json:"alert_thresholds,omitempty"`
	LimitUSD         *decimal.Decimal             `json:"limit_usd,omitempty"`
	LimitRequests    *int64                       `json:"limit_requests,omitempty"`
	LimitTotalTokens *int64                       `json:"limit_total_tokens,omitempty"`
	Provider         *string                      `json:"provider,omitempty"`
	Model            *string                      `json:"model,omitempty"`
	Source           *string                      `json:"source,omitempty"`
	ExcludeOrgKey    *bool                        `json:"exclude_org_key,omitempty"`
	Enabled          *bool                        `json:"enabled,omitempty"`
	EnforcementMode  *usagelimits.EnforcementMode `json:"enforcement_mode,omitempty"`
	Description      *string                      `json:"description,omitempty"`
	TagMatch         *[]string                    `json:"tag_match,omitempty"`
	TagKey           *string                      `json:"tag_key,omitempty"`
}

var errOrganizationFixed = errors.New("organization_id cannot be changed")

func (r *usageLimitPolicyPatchRequest) UnmarshalJSON(raw []byte) error {
	type wire usageLimitPolicyPatchRequest
	var value wire
	if err := json.Unmarshal(raw, &value); err != nil {
		return err
	}
	*r = usageLimitPolicyPatchRequest(value)
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return err
	}
	if _, sent := fields["organization_id"]; sent {
		return errOrganizationFixed
	}
	r.cleared = make(map[string]bool)
	for key, value := range fields {
		r.cleared[key] = string(value) == "null"
	}
	return nil
}

func bindPolicyPatch(c *gin.Context) (usageLimitPolicyPatchRequest, bool) {
	var req usageLimitPolicyPatchRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		message := "invalid request body"
		if errors.Is(err, errOrganizationFixed) {
			message = err.Error()
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": message})
		return req, false
	}
	return req, true
}

func (r usageLimitPolicyPatchRequest) toUpdate() usagelimits.PolicyPatch {
	update := usagelimits.PolicyPatch{
		ScopeKind:       r.ScopeKind,
		Allocation:      r.Allocation,
		WindowKind:      r.WindowKind,
		WindowSeconds:   r.WindowSeconds,
		ExcludeOrgKey:   r.ExcludeOrgKey,
		Enabled:         r.Enabled,
		EnforcementMode: r.EnforcementMode,
	}
	if r.ScopeID != nil {
		update.ScopeID = &r.ScopeID
	}
	if r.LimitUSD != nil || r.cleared["limit_usd"] {
		update.LimitUSD = &r.LimitUSD
	}
	if r.LimitRequests != nil || r.cleared["limit_requests"] {
		update.LimitRequests = &r.LimitRequests
	}
	if r.LimitTotalTokens != nil || r.cleared["limit_total_tokens"] {
		update.LimitTotalTokens = &r.LimitTotalTokens
	}
	if r.Provider != nil || r.cleared["provider"] {
		update.Provider = &r.Provider
	}
	if r.Model != nil || r.cleared["model"] {
		update.Model = &r.Model
	}
	if r.Source != nil || r.cleared["source"] {
		update.Source = &r.Source
	}
	if r.Description != nil || r.cleared["description"] {
		update.Description = &r.Description
	}
	if r.RollingDays != nil || r.cleared["rolling_days"] {
		update.RollingDays = &r.RollingDays
	}
	if r.StartsAt != nil || r.cleared["starts_at"] {
		update.StartsAt = &r.StartsAt
	}
	if r.EndsAt != nil || r.cleared["ends_at"] {
		update.EndsAt = &r.EndsAt
	}
	update.TimeZone = r.TimeZone
	if r.ModelIDs != nil || r.cleared["model_ids"] {
		ids := []string{}
		if r.ModelIDs != nil {
			ids = *r.ModelIDs
		}
		update.ModelIDs = &ids
	}
	if r.ModelPatterns != nil || r.cleared["model_patterns"] {
		patterns := []string{}
		if r.ModelPatterns != nil {
			patterns = *r.ModelPatterns
		}
		update.ModelPatterns = &patterns
	}
	if r.Name != nil || r.cleared["name"] {
		update.Name = &r.Name
	}
	if r.AlertThresholds != nil || r.cleared["alert_thresholds"] {
		thresholds := []int64{}
		if r.AlertThresholds != nil {
			thresholds = *r.AlertThresholds
		}
		update.AlertThresholds = &thresholds
	}
	if r.TagMatch != nil || r.cleared["tag_match"] {
		tags := tagMatchOf(r.TagMatch)
		update.TagMatch = &tags
	}
	if r.TagKey != nil || r.cleared["tag_key"] {
		update.TagKey = &r.TagKey
	}
	return update
}

func tagMatchOf(tags *[]string) []string {
	if tags == nil {
		return []string{}
	}
	return append([]string{}, (*tags)...)
}

func (h *UsageHandler) ListUsageLimitPolicies(c *gin.Context) {
	if h.limitService == nil {
		c.JSON(http.StatusOK, gin.H{"policies": []usagelimits.Policy{}})
		return
	}
	policies, err := h.limitService.ListPolicies(c.Request.Context())
	if err != nil {
		responses.HandleInternalError(c, err, "failed to list usage limit policies")
		return
	}
	c.JSON(http.StatusOK, gin.H{"policies": policies})
}

type usageLimitPolicyResponse struct {
	usagelimits.Policy
	Warnings *usagelimits.WriteWarnings `json:"warnings,omitempty"`
}

func toPolicyResponse(result *usagelimits.PolicyWriteResult) usageLimitPolicyResponse {
	resp := usageLimitPolicyResponse{}
	if result != nil {
		if result.Policy != nil {
			resp.Policy = *result.Policy
		}
		resp.Warnings = result.Warnings
	}
	return resp
}

func writeUsageLimitWriteError(c *gin.Context, err error) {
	var clampErr *usagelimits.ClampError
	if errors.As(err, &clampErr) {
		c.JSON(http.StatusUnprocessableEntity, gin.H{
			"error":      "limit_exceeds_parent",
			"violations": clampErr.Violations,
		})
		return
	}
	if unknown, ok := usagelimits.IsUnknownModels(err); ok {
		c.JSON(http.StatusUnprocessableEntity, gin.H{
			"error":          "unknown_model",
			"message":        "these models are not in the catalog: " + strings.Join(unknown.Models, ", "),
			"unknown_models": unknown.Models,
		})
		return
	}
	var validationErr *usagelimits.ValidationError
	if errors.As(err, &validationErr) {
		c.JSON(http.StatusBadRequest, gin.H{"error": validationErr.Message})
		return
	}
	if errors.Is(err, usagelimits.ErrPolicyNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"error": "usage limit policy not found"})
		return
	}
	responses.HandleInternalError(c, err, "failed to save usage limit policy")
}

func (h *UsageHandler) CreateUsageLimitPolicy(c *gin.Context) {
	var req usageLimitPolicyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}
	policy := req.toPolicy()
	if !h.platformAgentTargetOK(c, *policy) {
		return
	}
	result, err := h.limitService.CreatePolicy(c.Request.Context(), policy)
	if err != nil {
		writeUsageLimitWriteError(c, err)
		return
	}
	c.JSON(http.StatusCreated, toPolicyResponse(result))
}

func (h *UsageHandler) UpdateUsageLimitPolicy(c *gin.Context) {
	id, ok := parseInt64Path(c, "id")
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "id is required"})
		return
	}
	req, ok := bindPolicyPatch(c)
	if !ok {
		return
	}
	update := req.toUpdate()
	existing, err := h.limitService.GetPolicy(c.Request.Context(), id)
	if err != nil {
		responses.HandleInternalError(c, err, "failed to load usage limit policy")
		return
	}
	if existing == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "policy not found"})
		return
	}
	merged := *existing
	usagelimits.ApplyPatch(&merged, update)
	if !h.platformAgentTargetOK(c, merged) {
		return
	}
	result, err := h.limitService.UpdatePolicy(c.Request.Context(), id, update)
	if err != nil {
		writeUsageLimitWriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, toPolicyResponse(result))
}

func (h *UsageHandler) platformAgentTargetOK(c *gin.Context, policy usagelimits.Policy) bool {
	if policy.ScopeKind != usagelimits.ScopeAgent || policy.ScopeID == nil || policy.OrganizationID == nil {
		return true
	}
	ok, err := h.agentInOrg(c.Request.Context(), *policy.ScopeID, *policy.OrganizationID)
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "failed to verify the budget's agent"})
		return false
	}
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "budget target does not belong to the organization"})
		return false
	}
	return true
}

func (h *UsageHandler) GetEffectiveUsageLimits(c *gin.Context) {
	kind, scopeID, ok := parseEffectiveScope(c)
	if !ok {
		return
	}
	result, err := h.limitService.EffectiveLimitsForScope(c.Request.Context(), kind, scopeID)
	if err != nil {
		responses.HandleInternalError(c, err, "failed to resolve effective usage limits")
		return
	}
	c.JSON(http.StatusOK, result)
}

func parseEffectiveScope(c *gin.Context) (usagelimits.ScopeKind, *uint, bool) {
	kind := usagelimits.ScopeKind(strings.TrimSpace(c.Query("scope_kind")))
	switch kind {
	case usagelimits.ScopePlatform, usagelimits.ScopeOrganization, usagelimits.ScopeUser, usagelimits.ScopeTeam, usagelimits.ScopeAgent:
	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid scope_kind"})
		return "", nil, false
	}
	var scopeID *uint
	if kind != usagelimits.ScopePlatform {
		scopeID = parseUintQuery(c, "scope_id")
		if scopeID == nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "scope_id is required for non-platform scopes"})
			return "", nil, false
		}
	}
	return kind, scopeID, true
}

func parseUintQuery(c *gin.Context, query string) *uint {
	raw := strings.TrimSpace(c.Query(query))
	if raw == "" {
		return nil
	}
	parsed, err := strconv.ParseUint(raw, 10, 64)
	if err != nil || parsed == 0 {
		return nil
	}
	v := uint(parsed)
	return &v
}

func (h *UsageHandler) DeleteUsageLimitPolicy(c *gin.Context) {
	id, ok := parseInt64Path(c, "id")
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "id is required"})
		return
	}
	if err := h.limitService.DeletePolicy(c.Request.Context(), id); err != nil {
		responses.HandleInternalError(c, err, "failed to delete usage limit policy")
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *UsageHandler) ResetUsageLimitWindow(c *gin.Context) {
	id, ok := parseInt64Path(c, "id")
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "id is required"})
		return
	}
	window, err := h.limitService.ResetWindow(c.Request.Context(), id)
	if err != nil {
		responses.HandleInternalError(c, err, "failed to reset usage limit window")
		return
	}
	c.JSON(http.StatusOK, window)
}

func (h *UsageHandler) GetCurrentUsageLimitStatus(c *gin.Context) {
	user, ok := contract.AppUserFromContext(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	if h.limitService == nil {
		c.JSON(http.StatusOK, usagelimits.CheckResult{Allowed: true})
		return
	}
	orgID, ok := h.currentStatusOrg(c, user.ID)
	if !ok {
		return
	}
	var teamID *uint
	if ar, exists := contract.AuthorizedRequestFromContext(c); exists && orgID != nil && uint(ar.Principal.OrgID) == *orgID { //nolint:gosec // G115: database-issued positive id; the conversion cannot overflow
		teamID = usagetracking.PrincipalTeamID(c.Request.Context())
	}
	if raw := strings.TrimSpace(c.Query("budget_team_id")); raw != "" {
		id, valid := parseEntityFilter(c, "budget_team_id", raw)
		if !valid {
			return
		}
		if orgID == nil || h.teamService == nil {
			c.JSON(http.StatusForbidden, gin.H{"error": "team budget preview unavailable"})
			return
		}
		t, err := h.teamService.GetTeam(c.Request.Context(), *orgID, id)
		if err != nil {
			responses.HandleError(c, err, "failed to resolve budget team")
			return
		}
		if t == nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "team not found"})
			return
		}
		member, err := h.teamService.Membership(c.Request.Context(), t.ID, user.ID)
		if err != nil {
			responses.HandleError(c, err, "failed to check budget team membership")
			return
		}
		if member == nil {
			c.JSON(http.StatusForbidden, gin.H{"error": "team budget previews require membership"})
			return
		}
		teamID = &id
	}
	subject := h.limitService.ResolveSubject(c.Request.Context(), user.ID, orgID, teamID)
	status, err := h.limitService.CurrentStatus(c.Request.Context(), usagelimits.CheckRequest{
		Subject: subject,
		Match: usagelimits.Match{
			Provider: c.Query("provider"),
			Model:    c.Query("model"),
			Source:   c.Query("source"),
		},
		Amount: usagelimits.Amount{Requests: 1},
	})
	if err != nil {
		responses.HandleInternalError(c, err, "failed to get usage limit status")
		return
	}
	c.JSON(http.StatusOK, status)
}

func (h *UsageHandler) currentStatusOrg(c *gin.Context, userID uint) (*uint, bool) {
	nominated := parseUintQuery(c, "organization_id")
	active := activeOrgIDFromContext(c)
	if nominated == nil {
		if active == 0 {
			return nil, true
		}
		member, ok := h.currentStatusMember(c, userID, active)
		if !ok {
			return nil, false
		}
		if !member {
			return nil, true
		}
		return &active, true
	}
	member, ok := h.currentStatusMember(c, userID, *nominated)
	if !ok {
		return nil, false
	}
	if !member {
		c.JSON(http.StatusForbidden, gin.H{"error": "organization is outside your access"})
		return nil, false
	}
	return nominated, true
}

func (h *UsageHandler) currentStatusMember(c *gin.Context, userID, orgID uint) (bool, bool) {
	member, err := h.limitService.UserInOrg(c.Request.Context(), userID, orgID)
	if err != nil {
		responses.HandleInternalError(c, err, "failed to verify organization access")
		return false, false
	}
	return member, true
}

func parseInt64Path(c *gin.Context, name string) (int64, bool) {
	raw := strings.TrimSpace(c.Param(name))
	id, err := strconv.ParseInt(raw, 10, 64)
	return id, err == nil && id > 0
}
