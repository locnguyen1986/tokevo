package sessionroute

import (
	"strings"

	"github.com/gin-gonic/gin"

	"tokevo/contract"
	"tokevo/core/internal/domain/insights/clientidentity"
	"tokevo/core/internal/domain/routing/inferencemetrics"
	"tokevo/core/internal/domain/routing/sessionrouting"
	"tokevo/core/internal/handlers/inference/usagemeta"
	middlewares "tokevo/core/internal/middleware"
)

const rawKey = "tokevo.sessionroute.raw"

const PromptIDHeader = "X-Claude-Code-Prompt-Id"

const maxPromptIDLength = 128

func Raw(c *gin.Context) string {
	if c == nil {
		return ""
	}
	if v, ok := c.Get(rawKey); ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	s := derive(c)
	c.Set(rawKey, s)
	return s
}

func derive(c *gin.Context) string {
	if raw, ok := middlewares.RawBody(c); ok {
		if s := usagemeta.BodySession(c, raw); s != "" {
			return s
		}
	}
	if s := usagemeta.HeaderSession(c); s != "" {
		return s
	}
	if s, ok := usagemeta.Label(c.GetHeader(usagemeta.LaunchHeader), usagemeta.MaxLaunchIDLength); ok {
		return s
	}
	return ""
}

func OrgID(c *gin.Context) int64 {
	if ar, ok := contract.AuthorizedRequestFromContext(c); ok {
		return ar.Principal.OrgID
	}
	return 0
}

func EndpointKey(c *gin.Context) sessionrouting.Key {
	return sessionrouting.Default().Endpoint(OrgID(c), Raw(c))
}

func AffinityKey(c *gin.Context, orgID int64, userID uint, model string) sessionrouting.Key {
	return sessionrouting.Default().Affinity(orgID, userID, model, Raw(c))
}

var repeats = sessionrouting.NewRepeatDetector(sessionrouting.RepeatCapacity, sessionrouting.RepeatWindow)

var repeatPaths = map[string]bool{
	"/v1/chat/completions": true,
	"/v1/messages":         true,
	"/v1/responses":        true,
}

func RepeatMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Method == "POST" && repeatPaths[c.FullPath()] {
			ObserveRepeat(c, repeats)
		}
		c.Next()
	}
}

func ObserveRepeat(c *gin.Context, d *sessionrouting.RepeatDetector) bool {
	session := EndpointKey(c)
	if session.IsZero() {
		return false
	}
	var promptID []byte
	if h := strings.TrimSpace(c.GetHeader(PromptIDHeader)); h != "" && len(h) <= maxPromptIDLength {
		promptID = append([]byte("h:"), h...)
	} else if raw, ok := middlewares.RawBody(c); ok {
		digest, ok := sessionrouting.PromptDigest(raw)
		if !ok {
			return false
		}
		promptID = append([]byte("b:"), digest...)
	} else {
		return false
	}
	if !d.Seen(sessionrouting.RepeatKey(session, promptID)) {
		return false
	}
	inferencemetrics.ObserveRepeatPrompt(ClientLabel(c))
	return true
}

func ClientLabel(c *gin.Context) string {
	name := "unknown"
	if cn := c.GetHeader("X-Client-Name"); cn != "" {
		name = clientidentity.Normalize(cn)
	}
	if name == "unknown" {
		name = clientidentity.FromUserAgent(c.GetHeader("User-Agent"))
	}
	switch name {
	case "claude-code", "claude-cowork":
		return inferencemetrics.RepeatClientClaude
	case "codex-cli", "codex-app":
		return inferencemetrics.RepeatClientCodex
	case "oh-my-pi":
		return inferencemetrics.RepeatClientOmp
	default:
		return inferencemetrics.Other
	}
}
