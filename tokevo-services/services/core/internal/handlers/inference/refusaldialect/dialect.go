package refusaldialect

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

type Dialect uint8

const (
	Flat Dialect = iota
	Anthropic
	OpenAI
)

const (
	RouteChat      = "chat"
	RouteMessages  = "messages"
	RouteResponses = "responses"
	RouteAll       = "all"
)

type Routes struct {
	Chat      bool
	Messages  bool
	Responses bool
}

func (r Routes) Any() bool { return r.Chat || r.Messages || r.Responses }

func RoutesFrom(names []string) Routes {
	var r Routes
	for _, name := range names {
		switch strings.ToLower(strings.TrimSpace(name)) {
		case RouteAll:
			r = Routes{Chat: true, Messages: true, Responses: true}
		case RouteChat:
			r.Chat = true
		case RouteMessages:
			r.Messages = true
		case RouteResponses:
			r.Responses = true
		}
	}
	return r
}

const contextKey = "tokevo.refusal_dialect"

func Middleware(routes Routes) gin.HandlerFunc {
	return func(c *gin.Context) {
		if d := ForPath(routes, c.FullPath()); d != Flat {
			c.Set(contextKey, d)
		}
		c.Next()
	}
}

func ForPath(routes Routes, fullPath string) Dialect {
	switch {
	case fullPath == "/v1/chat/completions":
		if routes.Chat {
			return OpenAI
		}
	case fullPath == "/v1/messages" || strings.HasPrefix(fullPath, "/v1/messages/"):
		if routes.Messages {
			return Anthropic
		}
	case fullPath == "/v1/responses" || strings.HasPrefix(fullPath, "/v1/responses/"):
		if routes.Responses {
			return OpenAI
		}
	case strings.HasPrefix(fullPath, "/v1/images/"):
		return OpenAI
	}
	return Flat
}

func Of(c *gin.Context) Dialect {
	if c == nil {
		return Flat
	}
	if v, ok := c.Get(contextKey); ok {
		if d, ok := v.(Dialect); ok {
			return d
		}
	}
	return Flat
}

func Envelope(d Dialect, status int, code, message string, siblings gin.H) gin.H {
	body := gin.H{}
	for k, v := range siblings {
		body[k] = v
	}
	switch d {
	case Anthropic:
		body["type"] = "error"
		body["error"] = gin.H{
			"type":    AnthropicErrorType(status),
			"message": message,
			"code":    code,
		}
	case OpenAI:
		body["error"] = gin.H{
			"message": message,
			"type":    OpenAIErrorType(status),
			"param":   nil,
			"code":    code,
		}
	default:
		body["error"] = code
		body["message"] = message
	}
	return body
}

func AnthropicErrorType(status int) string {
	switch {
	case status == http.StatusUnauthorized:
		return "authentication_error"
	case status == http.StatusPaymentRequired:
		return "billing_error"
	case status == http.StatusForbidden:
		return "permission_error"
	case status == http.StatusNotFound:
		return "not_found_error"
	case status == http.StatusRequestEntityTooLarge:
		return "request_too_large"
	case status == http.StatusTooManyRequests:
		return "rate_limit_error"
	case status == 529:
		return "overloaded_error"
	case status >= 500:
		return "api_error"
	default:
		return "invalid_request_error"
	}
}

func OpenAIErrorType(status int) string {
	switch {
	case status == http.StatusUnauthorized:
		return "authentication_error"
	case status == http.StatusPaymentRequired:
		return "billing_error"
	case status == http.StatusForbidden:
		return "permission_error"
	case status == http.StatusNotFound:
		return "not_found_error"
	case status == http.StatusTooManyRequests:
		return "rate_limit_error"
	case status >= 500:
		return "server_error"
	default:
		return "invalid_request_error"
	}
}
