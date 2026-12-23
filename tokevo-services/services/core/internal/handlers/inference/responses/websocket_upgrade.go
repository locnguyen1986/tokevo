package responses

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

const websocketNotSupported = "websocket_not_supported"

func WebSocketUpgradeRequired(c *gin.Context) {
	if !isWebSocketUpgrade(c.Request) {
		c.Data(http.StatusNotFound, "text/plain", []byte("404 page not found"))
		return
	}
	c.JSON(http.StatusUpgradeRequired, ErrorResponse{Error: ErrorBody{
		Message: "Tokevo does not serve the Responses API over WebSocket. Send POST /v1/responses " +
			"over HTTPS instead (in Codex, set supports_websockets = false for this provider).",
		Type: "invalid_request_error",
		Code: strPtr(websocketNotSupported),
	}})
}

func isWebSocketUpgrade(r *http.Request) bool {
	if r == nil {
		return false
	}
	for _, v := range r.Header.Values("Upgrade") {
		for _, token := range strings.Split(v, ",") {
			if strings.EqualFold(strings.TrimSpace(token), "websocket") {
				return true
			}
		}
	}
	return false
}

func strPtr(s string) *string { return &s }
