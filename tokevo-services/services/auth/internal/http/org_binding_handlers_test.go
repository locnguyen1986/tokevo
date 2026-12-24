package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"tokevo/auth/internal/application"
	"tokevo/auth/internal/domain/servicetoken"
)

type rejectingServiceTokenRepo struct {
	accept   string
	audience string
}

func (r rejectingServiceTokenRepo) CreateServiceToken(context.Context, servicetoken.Token, string) (servicetoken.Token, error) {
	return servicetoken.Token{}, servicetoken.ErrNotFound
}
func (r rejectingServiceTokenRepo) ListServiceTokens(context.Context, string, string) ([]servicetoken.Token, error) {
	return nil, nil
}
func (r rejectingServiceTokenRepo) RevokeServiceToken(context.Context, string, time.Time) error {
	return servicetoken.ErrNotFound
}
func (r rejectingServiceTokenRepo) ValidateServiceToken(_ context.Context, raw string) (servicetoken.Token, error) {
	if r.accept != "" && raw == r.accept {
		return servicetoken.Token{ID: "st-1", ServiceName: "core", Audience: r.audience, ExpiresAt: time.Now().Add(time.Hour)}, nil
	}
	return servicetoken.Token{}, servicetoken.ErrNotFound
}

func ensureIntentRequestWith(t *testing.T, authorization string) (*gin.Context, *httptest.ResponseRecorder) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/auth/internal/org-provisioning-intents",
		strings.NewReader(`{"owner_user_id": 42}`))
	c.Request.Header.Set("Content-Type", "application/json")
	if authorization != "" {
		c.Request.Header.Set("Authorization", authorization)
	}
	return c, rec
}

func TestEnsureProvisioningIntentRequiresAServiceToken(t *testing.T) {
	tokens := application.NewServiceTokenService(rejectingServiceTokenRepo{accept: "st_good", audience: orgBindingAudience})
	wrongAudience := application.NewServiceTokenService(rejectingServiceTokenRepo{accept: "st_good", audience: "tokevo-billing"})

	for _, tc := range []struct {
		name          string
		authorization string
		tokens        *application.ServiceTokenService
		wantStatus    int
	}{
		{"missing token", "", tokens, http.StatusUnauthorized},
		{"non-bearer scheme", "Basic c3RfZ29vZA==", tokens, http.StatusUnauthorized},
		{"unknown token", "Bearer st_forged", tokens, http.StatusUnauthorized},
		{"wrong audience", "Bearer st_good", wrongAudience, http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, rec := ensureIntentRequestWith(t, tc.authorization)
			if handled := handleProvisioningIntentRoutes(c, nil, tc.tokens); !handled {
				t.Fatal("the route must claim the request rather than fall through")
			}
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d; body %s", rec.Code, tc.wantStatus, rec.Body.String())
			}
		})
	}

	c, rec := ensureIntentRequestWith(t, "Bearer st_good")
	if handled := handleProvisioningIntentRoutes(c, nil, tokens); !handled {
		t.Fatal("the route must claim the request")
	}
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("a valid token got status %d, want 503 from the nil provisioning service; body %s", rec.Code, rec.Body.String())
	}
}

func TestEnsureProvisioningIntentRejectsAMissingOwner(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, body := range []string{`{}`, `{"owner_user_id": 0}`, `{"owner_user_id": -4}`, `{"owner_user_id": "42"}`, `not json`} {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/auth/internal/org-provisioning-intents", strings.NewReader(body))
		c.Request.Header.Set("Content-Type", "application/json")
		handleEnsureProvisioningIntent(c, &application.OrgProvisioningService{})
		if rec.Code != http.StatusBadRequest {
			t.Errorf("body %s: status = %d, want 400", body, rec.Code)
		}
	}
}
