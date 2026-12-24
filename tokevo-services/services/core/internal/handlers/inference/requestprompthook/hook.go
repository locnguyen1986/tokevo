package requestprompthook

import (
	"bytes"
	"time"

	"github.com/gin-gonic/gin"

	"tokevo/core/internal/domain/insights/clientsessions"
	"tokevo/core/internal/domain/insights/requestprompt"
	"tokevo/core/internal/handlers/inference/usagemeta"
	middlewares "tokevo/core/internal/middleware"
)

const serviceKey = "tokevo.requestprompt.service"

func Middleware(svc *requestprompt.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		if svc.Available() {
			c.Set(serviceKey, svc)
		}
		c.Next()
	}
}

func serviceFrom(c *gin.Context) *requestprompt.Service {
	if c == nil {
		return nil
	}
	v, ok := c.Get(serviceKey)
	if !ok {
		return nil
	}
	svc, _ := v.(*requestprompt.Service)
	return svc
}

func Observe(c *gin.Context, orgID, userID uint, body []byte) {
	svc := serviceFrom(c)
	if svc == nil || orgID == 0 || userID == 0 {
		return
	}
	if !middlewares.IsAPIKeyPrincipal(c) || middlewares.AgentAttributionFromContext(c) != nil {
		return
	}
	conv, sessionID := usagemeta.ConversationFor(c)
	if sessionID == "" {
		return
	}
	if !svc.Enabled(c.Request.Context(), orgID) {
		return
	}
	if raw, ok := middlewares.RawBody(c); !ok || !bytes.Equal(raw, body) {
		conv = usagemeta.ConversationFromBody(body)
	}
	rowID := clientsessions.RowID(orgID, userID, sessionID)
	now := time.Now().UTC()
	var captures []requestprompt.Capture
	for _, t := range []*usagemeta.Turn{conv.First, conv.Latest} {
		if t == nil || t.Text == "" || (len(captures) > 0 && t.Index == conv.First.Index) {
			continue
		}
		captures = append(captures, requestprompt.Capture{EventID: requestprompt.EventID(rowID, t.Index, t.Text),
			OrganizationID: orgID, UserID: userID, SessionRowID: rowID, OccurredAt: now, Prompt: t.Text})
	}
	svc.Stage(captures)
}
