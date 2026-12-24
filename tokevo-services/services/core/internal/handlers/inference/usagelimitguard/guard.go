package usagelimitguard

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/shopspring/decimal"

	"github.com/gin-gonic/gin"

	"tokevo/contract"
	"tokevo/core/internal/domain/limits/usagelimits"
	"tokevo/core/internal/domain/usage/usagetracking"
	"tokevo/core/internal/handlers/inference/refusaldialect"
	"tokevo/core/internal/handlers/inference/usagemeta"
)

func ResolveSubject(ctx context.Context, reqCtx *gin.Context, service *usagelimits.Service, userID uint) usagelimits.Subject {
	if service == nil {
		return usagelimits.Subject{UserID: userID}
	}
	var teamID *uint
	if reqCtx != nil && reqCtx.Request != nil {
		teamID = usagetracking.PrincipalTeamID(reqCtx.Request.Context())
	}
	subject := service.ResolveSubject(ctx, userID, principalOrgID(reqCtx), teamID)
	ApplyAgentTags(reqCtx, &subject.Agent, &subject.Tags, &subject.MalformedTagKeys)
	return subject
}

func ApplyAgentTags(reqCtx *gin.Context, agent *bool, tags, malformedKeys *[]string) {
	*agent, *tags, *malformedKeys = false, nil, nil
	if reqCtx == nil || reqCtx.Request == nil {
		return
	}
	ar, ok := contract.AuthorizedRequestFromRequestContext(reqCtx.Request.Context())
	if !ok || ar.Principal.ServiceAccountID == "" {
		return
	}
	*agent = true
	h := reqCtx.Request.Header
	*tags, *malformedKeys = usagelimits.ParseRequestTags(append(append([]string{}, h.Values(usagemeta.TagHeader)...), h.Values(usagemeta.TagHeaderAlias)...))
}

func PrincipalOrgID(reqCtx *gin.Context) *uint { return principalOrgID(reqCtx) }

func principalOrgID(reqCtx *gin.Context) *uint {
	if reqCtx == nil {
		return nil
	}
	value, ok := reqCtx.Get("organization_id")
	if !ok {
		return nil
	}
	if id, ok := value.(uint); ok && id > 0 {
		return &id
	}
	return nil
}

func CancelGroup(ctx context.Context, service *usagelimits.Service, groupID *string) {
	if service == nil || groupID == nil || strings.TrimSpace(*groupID) == "" {
		return
	}
	_ = service.CancelReservationGroup(ctx, *groupID)
}

func FinalizeGroup(ctx context.Context, service *usagelimits.Service, groupID *string, amount usagelimits.Amount) {
	if service == nil || groupID == nil || strings.TrimSpace(*groupID) == "" {
		return
	}
	_ = service.FinalizeReservationGroup(ctx, *groupID, amount)
}

func FinalizeActualGroup(ctx context.Context, service *usagelimits.Service, groupID *string, totalTokens int, costUSD decimal.Decimal) {
	FinalizeGroup(ctx, service, groupID, usagelimits.Amount{
		Requests:    1,
		TotalTokens: int64(totalTokens),
		CostUSD:     costUSD,
	})
}

func WriteLimitExceeded(reqCtx *gin.Context, err error) bool {
	var exceeded *usagelimits.LimitExceededError
	if !errors.As(err, &exceeded) || exceeded == nil || exceeded.Result == nil {
		return false
	}
	result := exceeded.Result
	if result.TagRefusal != nil {
		refusal := result.TagRefusal
		budget := gin.H{"policy_id": refusal.PolicyID, "scope_kind": usagelimits.ScopeAgent, "tag_key": refusal.TagKey, "reason": refusal.Reason}
		if refusal.PolicyName != nil {
			budget["name"] = *refusal.PolicyName
		}
		reqCtx.JSON(http.StatusBadRequest, refusaldialect.Envelope(refusaldialect.Of(reqCtx),
			http.StatusBadRequest, "budget_tag_required", exceeded.Error(), gin.H{"budget": budget}))
		return true
	}
	if result.ResetAt != nil {
		reqCtx.Header("X-RateLimit-Reset", strconv.FormatInt(result.ResetAt.Unix(), 10))
	}
	if result.RetryAfterSeconds > 0 {
		retryAfter := strconv.FormatInt(result.RetryAfterSeconds, 10)
		reqCtx.Header("Retry-After", retryAfter)
		reqCtx.Header("X-RateLimit-Retry-After", retryAfter)
	}
	if len(result.Violations) > 0 {
		v := result.Violations[0]
		reqCtx.Header("X-RateLimit-Scope", string(v.Policy.ScopeKind))
		if v.Policy.LimitUSD != nil {
			reqCtx.Header("X-RateLimit-Limit-Cost-USD", v.Policy.LimitUSD.String())
			reqCtx.Header("X-RateLimit-Remaining-Cost-USD", v.Remaining.CostUSD.String())
		}
		if v.Policy.LimitRequests != nil {
			reqCtx.Header("X-RateLimit-Limit-Requests", strconv.FormatInt(*v.Policy.LimitRequests, 10))
			reqCtx.Header("X-RateLimit-Remaining-Requests", strconv.FormatInt(v.Remaining.Requests, 10))
		}
		if v.Policy.LimitTotalTokens != nil {
			reqCtx.Header("X-RateLimit-Limit-Tokens", strconv.FormatInt(*v.Policy.LimitTotalTokens, 10))
			reqCtx.Header("X-RateLimit-Remaining-Tokens", strconv.FormatInt(v.Remaining.TotalTokens, 10))
		}
	}
	siblings := gin.H{"result": result}
	if len(result.Violations) > 0 {
		v := result.Violations[0]
		budget := gin.H{
			"policy_id":   v.Policy.ID,
			"scope_kind":  v.Policy.ScopeKind,
			"window_kind": usagelimits.NormalizedWindowKind(v.Policy.WindowKind),
			"mode":        v.Policy.EnforcementMode,
		}
		if v.Policy.Name != nil {
			budget["name"] = *v.Policy.Name
		}
		if result.ResetAt != nil {
			budget["resets_at"] = result.ResetAt.UTC()
		}
		if v.Policy.LimitUSD != nil {
			budget["remaining_usd"] = v.Remaining.CostUSD.StringFixed(6)
		}
		siblings["budget"] = budget
	}
	reqCtx.JSON(http.StatusTooManyRequests, refusaldialect.Envelope(refusaldialect.Of(reqCtx),
		http.StatusTooManyRequests, "usage_limit_exceeded", exceeded.Error(), siblings))
	return true
}
