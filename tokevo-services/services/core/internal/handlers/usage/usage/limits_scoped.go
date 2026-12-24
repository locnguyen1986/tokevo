package usage

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"tokevo/core/internal/responses"

	"github.com/gin-gonic/gin"

	"tokevo/contract"
	"tokevo/core/internal/domain/limits/usagelimits"
)

func activeOrgIDFromContext(c *gin.Context) uint {
	if ar, ok := contract.AuthorizedRequestFromContext(c); ok && ar.Principal.OrgID > 0 {
		return uint(ar.Principal.OrgID)
	}
	return 0
}

func requireActiveOrg(c *gin.Context) (uint, bool) {
	orgID := activeOrgIDFromContext(c)
	if orgID == 0 {
		c.JSON(http.StatusForbidden, gin.H{"error": "no active organization"})
		return 0, false
	}
	if raw := c.Query("expected_organization_id"); raw != "" {
		expected := parseUintQuery(c, "expected_organization_id")
		if expected == nil || *expected != orgID {
			c.JSON(http.StatusConflict, gin.H{"error": "organization changed; reload this budget workspace"})
			return 0, false
		}
	}
	return orgID, true
}

func (h *UsageHandler) policyInOrg(ctx context.Context, policy usagelimits.Policy, orgID uint) (bool, error) {
	if policy.ScopeID == nil || *policy.ScopeID == 0 {
		return false, nil
	}
	switch policy.ScopeKind {
	case usagelimits.ScopeOrganization:
		return *policy.ScopeID == orgID, nil
	case usagelimits.ScopeUser:
		if policy.OrganizationID == nil || *policy.OrganizationID != orgID {
			return false, nil
		}
		return h.limitService.UserInOrg(ctx, *policy.ScopeID, orgID)
	case usagelimits.ScopeTeam:
		if policy.OrganizationID == nil || *policy.OrganizationID != orgID {
			return false, nil
		}
		return h.limitService.TeamInOrg(ctx, *policy.ScopeID, orgID)
	case usagelimits.ScopeAgent:
		if policy.OrganizationID == nil || *policy.OrganizationID != orgID {
			return false, nil
		}
		return h.agentInOrg(ctx, *policy.ScopeID, orgID)
	default:
		return false, nil
	}
}

func (h *UsageHandler) agentInOrg(ctx context.Context, principalUserID, orgID uint) (bool, error) {
	if h.agentDirectory == nil {
		return false, nil
	}
	agentOrg, found, err := h.agentDirectory.AgentOrganization(ctx, principalUserID)
	if err != nil || !found {
		return false, err
	}
	return agentOrg == orgID, nil
}

type policyContainment func(ctx context.Context, policy usagelimits.Policy) (bool, error)

func (h *UsageHandler) orgContainment(orgID uint) policyContainment {
	return func(ctx context.Context, policy usagelimits.Policy) (bool, error) {
		return h.policyInOrg(ctx, policy, orgID)
	}
}

func denyOutOfScope(c *gin.Context) {
	c.JSON(http.StatusForbidden, gin.H{"error": "policy is outside your managed scope"})
}

func (h *UsageHandler) listScopedPolicies(c *gin.Context, list func(ctx context.Context) ([]usagelimits.Policy, error)) {
	policies, err := list(c.Request.Context())
	if err != nil {
		responses.HandleInternalError(c, err, "failed to list usage limit policies")
		return
	}
	if policies == nil {
		policies = []usagelimits.Policy{}
	}
	c.JSON(http.StatusOK, gin.H{"policies": policies})
}

func (h *UsageHandler) createScopedPolicy(c *gin.Context, contains policyContainment) {
	var req usageLimitPolicyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}
	policy := req.toPolicy()
	if policy.ScopeKind == usagelimits.ScopeUser || policy.ScopeKind == usagelimits.ScopeTeam || policy.ScopeKind == usagelimits.ScopeAgent {
		orgID := activeOrgIDFromContext(c)
		policy.OrganizationID = &orgID
	}
	ok, err := contains(c.Request.Context(), *policy)
	if err != nil {
		responses.HandleInternalError(c, err, "failed to verify policy scope")
		return
	}
	if !ok {
		denyOutOfScope(c)
		return
	}
	result, err := h.limitService.CreatePolicy(c.Request.Context(), policy)
	if err != nil {
		writeUsageLimitWriteError(c, err)
		return
	}
	c.JSON(http.StatusCreated, toPolicyResponse(result))
}

func (h *UsageHandler) updateScopedPolicy(c *gin.Context, contains policyContainment) {
	id, ok := parseInt64Path(c, "policyId")
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "policyId is required"})
		return
	}
	req, ok := bindPolicyPatch(c)
	if !ok {
		return
	}
	existing, err := h.limitService.GetPolicy(c.Request.Context(), id)
	if err != nil {
		responses.HandleInternalError(c, err, "failed to load usage limit policy")
		return
	}
	if existing == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "policy not found"})
		return
	}
	update := req.toUpdate()
	merged := *existing
	usagelimits.ApplyPatch(&merged, update)
	for _, candidate := range []usagelimits.Policy{*existing, merged} {
		inScope, err := contains(c.Request.Context(), candidate)
		if err != nil {
			responses.HandleInternalError(c, err, "failed to verify policy scope")
			return
		}
		if !inScope {
			denyOutOfScope(c)
			return
		}
	}
	result, err := h.limitService.UpdatePolicy(c.Request.Context(), id, update)
	if err != nil {
		writeUsageLimitWriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, toPolicyResponse(result))
}

func (h *UsageHandler) deleteScopedPolicy(c *gin.Context, contains policyContainment) {
	id, ok := parseInt64Path(c, "policyId")
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "policyId is required"})
		return
	}
	existing, err := h.limitService.GetPolicy(c.Request.Context(), id)
	if err != nil {
		responses.HandleInternalError(c, err, "failed to load usage limit policy")
		return
	}
	if existing == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "policy not found"})
		return
	}
	inScope, err := contains(c.Request.Context(), *existing)
	if err != nil {
		responses.HandleInternalError(c, err, "failed to verify policy scope")
		return
	}
	if !inScope {
		denyOutOfScope(c)
		return
	}
	if err := h.limitService.DeletePolicy(c.Request.Context(), id); err != nil {
		responses.HandleInternalError(c, err, "failed to delete usage limit policy")
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *UsageHandler) scopedWindow(c *gin.Context, contains policyContainment) (*usagelimits.Window, *usagelimits.Policy, bool) {
	id, ok := parseInt64Path(c, "windowId")
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "windowId is required"})
		return nil, nil, false
	}
	window, err := h.limitService.GetWindow(c.Request.Context(), id)
	if err != nil {
		responses.HandleInternalError(c, err, "failed to load budget window")
		return nil, nil, false
	}
	if window == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "window not found"})
		return nil, nil, false
	}
	policy, err := h.limitService.GetPolicy(c.Request.Context(), window.PolicyID)
	if err != nil {
		responses.HandleInternalError(c, err, "failed to load usage limit policy")
		return nil, nil, false
	}
	if policy == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "policy not found"})
		return nil, nil, false
	}
	inScope, err := contains(c.Request.Context(), *policy)
	if err != nil {
		responses.HandleInternalError(c, err, "failed to verify policy scope")
		return nil, nil, false
	}
	if !inScope {
		denyOutOfScope(c)
		return nil, nil, false
	}
	return window, policy, true
}

func (h *UsageHandler) resetScopedWindow(c *gin.Context, contains policyContainment) {
	window, _, ok := h.scopedWindow(c, contains)
	if !ok {
		return
	}
	var body windowAdjustmentRequest
	if !bindOptionalJSON(c, &body) {
		return
	}
	reset, err := h.limitService.ResetWindowBy(c.Request.Context(), window.ID, body.Note, actorUserID(c))
	if err != nil {
		writeAdjustmentError(c, err, "failed to reset budget window")
		return
	}
	c.JSON(http.StatusOK, reset)
}

func (h *UsageHandler) scopedEffectiveLimits(c *gin.Context, contains policyContainment) {
	kind, scopeID, ok := parseEffectiveScope(c)
	if !ok {
		return
	}
	orgID := activeOrgIDFromContext(c)
	probe := usagelimits.Policy{ScopeKind: kind, ScopeID: scopeID, OrganizationID: &orgID}
	inScope, err := contains(c.Request.Context(), probe)
	if err != nil {
		responses.HandleInternalError(c, err, "failed to verify scope")
		return
	}
	if !inScope {
		denyOutOfScope(c)
		return
	}
	var excludeID int64
	if raw := c.Query("exclude_policy_id"); raw != "" {
		parsed, parseErr := strconv.ParseInt(raw, 10, 64)
		if parseErr != nil || parsed <= 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "exclude_policy_id must be a positive integer"})
			return
		}
		excludeID = parsed
	}
	result, err := h.limitService.PreviewEffectiveLimits(c.Request.Context(), kind, scopeID, orgID, excludeID)
	if err != nil {
		responses.HandleInternalError(c, err, "failed to resolve effective usage limits")
		return
	}
	c.JSON(http.StatusOK, result)
}

func (h *UsageHandler) GetOrgBudgetWorkspace(c *gin.Context) {
	orgID, ok := requireActiveOrg(c)
	if !ok {
		return
	}
	workspace, err := h.limitService.BudgetWorkspace(c.Request.Context(), orgID)
	if err != nil {
		responses.HandleError(c, err, "failed to load budget workspace")
		return
	}
	c.JSON(http.StatusOK, workspace)
}

type budgetSettingsRequest struct {
	BudgetTimeZone string `json:"budget_time_zone"`
}

func (h *UsageHandler) UpdateOrgBudgetSettings(c *gin.Context) {
	orgID, ok := requireActiveOrg(c)
	if !ok {
		return
	}
	var req budgetSettingsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}
	zone, err := h.limitService.SetBudgetTimeZone(c.Request.Context(), orgID, req.BudgetTimeZone)
	if err != nil {
		var validationErr *usagelimits.ValidationError
		if errors.As(err, &validationErr) {
			c.JSON(http.StatusBadRequest, gin.H{"error": validationErr.Message})
			return
		}
		responses.HandleError(c, err, "failed to save budget settings")
		return
	}
	c.JSON(http.StatusOK, gin.H{"budget_time_zone": zone})
}

func (h *UsageHandler) ListOrgUsageLimitPolicies(c *gin.Context) {
	orgID, ok := requireActiveOrg(c)
	if !ok {
		return
	}
	h.listScopedPolicies(c, func(ctx context.Context) ([]usagelimits.Policy, error) {
		return h.limitService.ListPoliciesForOrg(ctx, orgID)
	})
}

func (h *UsageHandler) CreateOrgUsageLimitPolicy(c *gin.Context) {
	orgID, ok := requireActiveOrg(c)
	if !ok {
		return
	}
	h.createScopedPolicy(c, h.orgContainment(orgID))
}

func (h *UsageHandler) UpdateOrgUsageLimitPolicy(c *gin.Context) {
	orgID, ok := requireActiveOrg(c)
	if !ok {
		return
	}
	h.updateScopedPolicy(c, h.orgContainment(orgID))
}

func (h *UsageHandler) DeleteOrgUsageLimitPolicy(c *gin.Context) {
	orgID, ok := requireActiveOrg(c)
	if !ok {
		return
	}
	h.deleteScopedPolicy(c, h.orgContainment(orgID))
}

func (h *UsageHandler) ResetOrgUsageLimitWindow(c *gin.Context) {
	orgID, ok := requireActiveOrg(c)
	if !ok {
		return
	}
	h.resetScopedWindow(c, h.orgContainment(orgID))
}

func (h *UsageHandler) GetOrgEffectiveUsageLimits(c *gin.Context) {
	orgID, ok := requireActiveOrg(c)
	if !ok {
		return
	}
	h.scopedEffectiveLimits(c, h.orgContainment(orgID))
}
