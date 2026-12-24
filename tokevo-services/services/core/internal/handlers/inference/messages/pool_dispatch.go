package messages

import (
	"context"
	"time"

	"github.com/gin-gonic/gin"

	"tokevo/contract"
	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/limits/usagelimits"
	"tokevo/core/internal/domain/routing/claudepool"
	"tokevo/core/internal/domain/routing/credentialsource"
	"tokevo/core/internal/domain/routing/inferencemetrics"
	"tokevo/core/internal/domain/routing/sessionrouting"
	"tokevo/core/internal/handlers/inference/sessionroute"
	middlewares "tokevo/core/internal/middleware"
	messagesrequests "tokevo/core/internal/requests/messages"
)

const credentialSourceHeader = "X-Tokevo-Credential-Source" //nolint:gosec // G101: header or context key name, not a credential

func poolShapeOf(req messagesrequests.AnthropicMessagesRequest) claudepool.RequestShape {
	first := req.System.Text
	if first == "" && len(req.System.Blocks) > 0 {
		first = req.System.Blocks[0].Text
	}
	return claudepool.RequestShape{
		Model:            req.Model,
		FirstSystemBlock: first,
	}
}

func (h *MessagesHandler) beginPool(
	ctx context.Context,
	c *gin.Context,
	provider *domainmodel.Provider,
	providerModel *domainmodel.ProviderModel,
	req messagesrequests.AnthropicMessagesRequest,
	userID uint,
	subject usagelimits.Subject,
) *claudepool.Session {
	if h.claudePool == nil || provider == nil || !h.claudePool.PlatformEnabled() {
		return nil
	}
	shape := poolShapeOf(req)
	if providerModel != nil {
		shape.UpstreamModel = domainmodel.UpstreamModelID(providerModel)
	}
	orgID := subject.OrganizationID
	if orgID == nil {
		if ar, ok := contract.AuthorizedRequestFromContext(c); ok && ar.Principal.OrgID > 0 {
			id := uint(ar.Principal.OrgID)
			orgID = &id
		}
	}
	var affinity sessionrouting.Key
	if orgID != nil {
		affinity = sessionroute.AffinityKey(c, int64(*orgID), userID, shape.Model) //nolint:gosec // G115: database-issued positive id; the conversion cannot overflow
	}
	poolStart := time.Now()
	defer middlewares.ObserveAdmissionStage(c, inferencemetrics.AdmissionPoolCredential, inferencemetrics.OutcomeOK, poolStart)
	sess := h.claudePool.Begin(ctx, claudepool.BeginRequest{
		OrgID:             orgID,
		UserID:            userID,
		ProviderKind:      string(provider.Kind),
		ProviderEndpoints: providerEndpointURLs(provider),
		Shape:             shape,
		AffinityKey:       affinity,
	})
	if sess == nil {
		return nil
	}
	c.Header(credentialSourceHeader, string(credentialsource.SourceOf(sess.Credential())))
	return sess
}

func providerEndpointURLs(p *domainmodel.Provider) []string {
	out := []string{}
	for _, ep := range p.GetEndpoints() {
		if ep.URL != "" {
			out = append(out, ep.URL)
		}
	}
	if p.BaseURL != "" {
		out = append(out, p.BaseURL)
	}
	return out
}
