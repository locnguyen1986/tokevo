package middlewares

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog"

	"tokevo/contract"
	"tokevo/core/internal/domain/people/apikey"
)

// Core takes the caller from the gateway's signed token and from nowhere else:
// a credential sent straight to core opens nothing.
func TestRequireGatewayPrincipalIgnoresCredentialsSentToCore(t *testing.T) {
	for name, headers := range map[string]map[string]string{
		"nothing":     {},
		"API key":     {"X-API-Key": "sk_live_x"},
		"bearer key":  {"Authorization": "Bearer sk_live_x"},
		"session":     {"Authorization": "Bearer aaa.bbb.ccc"},
		"user header": {"X-User-ID": "1"},
	} {
		t.Run(name, func(t *testing.T) {
			reached := false
			engine := gin.New()
			engine.Use(RequireGatewayPrincipal("tokevo"))
			engine.GET("/v1/x", func(*gin.Context) { reached = true })
			req := httptest.NewRequest(http.MethodGet, "/v1/x", nil)
			for k, v := range headers {
				req.Header.Set(k, v)
			}
			rec := httptest.NewRecorder()
			engine.ServeHTTP(rec, req)
			if rec.Code != http.StatusUnauthorized || reached {
				t.Fatalf("status %d, reached %v; want 401 and not reached", rec.Code, reached)
			}
		})
	}
}

func TestRequireGatewayPrincipalReadsTheSignedCaller(t *testing.T) {
	engine := gin.New()
	engine.Use(func(c *gin.Context) {
		contract.SetAuthorizedRequest(c, contract.AuthorizedRequest{Principal: contract.Principal{
			ID: 42, Subject: "42", Type: contract.PrincipalUser, Email: "a@example.com", OrgID: 7,
		}, Permission: contract.PurposeCoreAccess})
	}, RequireGatewayPrincipal("tokevo"))
	engine.GET("/v1/x", func(c *gin.Context) {
		p, ok := PrincipalFromContext(c)
		if !ok || p.ID != "42" || p.Email != "a@example.com" || p.Issuer != "tokevo" {
			t.Errorf("principal = %+v, %v", p, ok)
		}
		c.Status(http.StatusOK)
	})
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/x", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
}

type fakeKeys struct {
	identity *apikey.Identity
	ok       bool
	err      error
}

func (f fakeKeys) ValidateAPIKey(context.Context, string) (*apikey.Identity, bool, error) {
	return f.identity, f.ok, f.err
}

// Auth alone decides about an exporter's key. A key it refuses is a 401; a
// check it cannot make is a 503, which an exporter retries.
func TestOTLPAPIKeyFollowsAuth(t *testing.T) {
	for _, tt := range []struct {
		name string
		key  string
		keys apikey.Validator
		want int
	}{
		{"valid", "sk_live_x", fakeKeys{identity: &apikey.Identity{UserID: "42", KeyID: "k", OrganizationID: 7, TeamID: 3}, ok: true}, http.StatusOK},
		{"refused", "sk_live_x", fakeKeys{}, http.StatusUnauthorized},
		{"auth unreachable", "sk_live_x", fakeKeys{err: errors.New("down")}, http.StatusServiceUnavailable},
		{"no key", "", fakeKeys{ok: true}, http.StatusUnauthorized},
	} {
		t.Run(tt.name, func(t *testing.T) {
			reached := false
			engine := gin.New()
			engine.POST("/v1/logs", OTLPAPIKey(tt.keys, zerolog.Nop()), func(c *gin.Context) {
				reached = true
				ar, _ := contract.AuthorizedRequestFromContext(c)
				if ar.Principal.ID != 42 || ar.Principal.APIKeyID != "k" || ar.Principal.OrgID != 7 || ar.Principal.TeamID != 3 {
					t.Errorf("principal = %+v", ar.Principal)
				}
				if c.GetHeader("X-API-Key") != "" {
					t.Error("the key reached the handler")
				}
			})
			req := httptest.NewRequest(http.MethodPost, "/v1/logs", nil)
			if tt.key != "" {
				req.Header.Set("X-API-Key", tt.key)
			}
			rec := httptest.NewRecorder()
			engine.ServeHTTP(rec, req)
			if rec.Code != tt.want || reached != (tt.want == http.StatusOK) {
				t.Fatalf("status %d, reached %v; want %d", rec.Code, reached, tt.want)
			}
		})
	}
}
