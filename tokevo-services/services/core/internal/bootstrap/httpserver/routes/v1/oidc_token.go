package v1

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

const (
	oidcTokenMaxRequestBytes  = 8 << 10
	oidcTokenMaxResponseBytes = 256 << 10
	oidcTokenUpstreamTimeout  = 10 * time.Second
)

var oidcTokenClient = &http.Client{Timeout: oidcTokenUpstreamTimeout}

type oidcTokenRequest struct {
	GrantType    string `json:"grant_type"`
	Code         string `json:"code,omitempty"`
	CodeVerifier string `json:"code_verifier,omitempty"`
	RefreshToken string `json:"refresh_token,omitempty"`
	RedirectURI  string `json:"redirect_uri,omitempty"`
}

func resolveOIDCRedirectURI(requested, deflt string, extra []string) (string, bool) {
	if strings.TrimSpace(requested) == "" {
		return deflt, true
	}
	if requested == deflt {
		return requested, true
	}
	for _, allowed := range extra {
		if requested == strings.TrimSpace(allowed) {
			return requested, true
		}
	}
	return "", false
}

// PostOIDCToken godoc
// @Summary Exchange an OAuth authorization code or refresh token
// @Description Server-side proxy for the Keycloak PKCE token endpoint. Accepts grant_type=authorization_code (code + code_verifier) or grant_type=refresh_token (refresh_token); client_id and redirect_uri are supplied from server configuration. Keycloak's status and body are returned verbatim.
// @Tags Server API
// @Accept json
// @Produce json
// @Param request body object true "grant_type plus code+code_verifier, or refresh_token"
// @Success 200 {object} map[string]any "Keycloak token response"
// @Failure 400 {object} map[string]string "Malformed request or rejected grant"
// @Failure 503 {object} map[string]string "OAuth is not configured on this deployment"
// @Router /v1/auth/oidc/token [post]
func (v1Route *V1Route) PostOIDCToken(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.Header("Pragma", "no-cache")
	if v1Route.cfg == nil || v1Route.cfg.KeycloakBaseURL == "" || v1Route.cfg.KeycloakRealm == "" || v1Route.cfg.KeycloakClientID == "" {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "oauth is not configured on this deployment"})
		return
	}

	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, oidcTokenMaxRequestBytes)
	var req oidcTokenRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid token request payload"})
		return
	}

	form := url.Values{}
	form.Set("client_id", v1Route.cfg.KeycloakClientID)
	switch req.GrantType {
	case "authorization_code":
		if strings.TrimSpace(req.Code) == "" || strings.TrimSpace(req.CodeVerifier) == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "code and code_verifier are required for authorization_code"})
			return
		}
		form.Set("grant_type", "authorization_code")
		form.Set("code", req.Code)
		form.Set("code_verifier", req.CodeVerifier)
		redirectURI, ok := resolveOIDCRedirectURI(
			req.RedirectURI,
			v1Route.cfg.OAuthRedirectURI,
			v1Route.cfg.OAuthRedirectURIsExtra,
		)
		if !ok {
			c.JSON(http.StatusBadRequest, gin.H{"error": "redirect_uri is not allowed"})
			return
		}
		form.Set("redirect_uri", redirectURI)
	case "refresh_token":
		if strings.TrimSpace(req.RefreshToken) == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "refresh_token is required for refresh_token grant"})
			return
		}
		form.Set("grant_type", "refresh_token")
		form.Set("refresh_token", req.RefreshToken)
	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "unsupported grant_type"})
		return
	}

	endpoint := strings.TrimSuffix(v1Route.cfg.KeycloakBaseURL, "/") +
		"/realms/" + url.PathEscape(v1Route.cfg.KeycloakRealm) +
		"/protocol/openid-connect/token"

	upstream, err := http.NewRequestWithContext(c.Request.Context(), http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "failed to build token request"})
		return
	}
	upstream.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	upstream.Header.Set("Accept", "application/json")
	if ip := clientIPForUpstream(c); ip != "" {
		upstream.Header.Set("X-Forwarded-For", ip)
	}

	resp, err := oidcTokenClient.Do(upstream)
	if err != nil {
		status := http.StatusBadGateway
		if errors.Is(err, context.DeadlineExceeded) || isTimeout(err) {
			status = http.StatusGatewayTimeout
		}
		c.JSON(status, gin.H{"error": "identity provider unreachable"})
		return
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, oidcTokenMaxResponseBytes+1))
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "failed to read identity provider response"})
		return
	}
	if len(body) > oidcTokenMaxResponseBytes {
		c.JSON(http.StatusBadGateway, gin.H{"error": "identity provider response too large"})
		return
	}

	contentType := resp.Header.Get("Content-Type")
	if contentType == "" {
		contentType = "application/json"
	}
	c.Data(resp.StatusCode, contentType, body)
}

func clientIPForUpstream(c *gin.Context) string {
	ip := strings.TrimSpace(c.ClientIP())
	if ip == "" {
		return ""
	}
	if net.ParseIP(ip) == nil {
		return ""
	}
	return ip
}

func isTimeout(err error) bool {
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}
