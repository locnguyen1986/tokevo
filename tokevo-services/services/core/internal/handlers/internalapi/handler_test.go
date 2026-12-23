package internalapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"tokevo/contract"
)

func init() {
	gin.SetMode(gin.TestMode)
}

func setAR(c *gin.Context, perm string) {
	contract.SetAuthorizedRequest(c, contract.AuthorizedRequest{
		Principal:  contract.Principal{ID: 1, Type: contract.PrincipalUser, Email: "u@example.com"},
		Permission: perm,
		RequestID:  "test-req",
	})
}

func TestRequireCoreAccessPurpose_MissingAR(t *testing.T) {
	gw := gin.New()
	gw.Use(RequireCoreAccessPurpose())
	gw.GET("/x", func(c *gin.Context) { c.Status(http.StatusOK) })

	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	rec := httptest.NewRecorder()
	gw.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d want 401", rec.Code)
	}
}

func TestRequireCoreAccessPurpose_WrongPurpose(t *testing.T) {
	gw := gin.New()
	gw.Use(func(c *gin.Context) { setAR(c, "mcp.connector.outbound"); c.Next() })
	gw.Use(RequireCoreAccessPurpose())
	gw.GET("/x", func(c *gin.Context) { c.Status(http.StatusOK) })

	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	rec := httptest.NewRecorder()
	gw.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d want 403", rec.Code)
	}
	var body errorBody
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if !strings.Contains(body.Error, "core-access") {
		t.Fatalf("error = %q want core-access mention", body.Error)
	}
}

func TestRequireCoreAccessPurpose_HappyPath(t *testing.T) {
	gw := gin.New()
	gw.Use(func(c *gin.Context) { setAR(c, contract.PurposeCoreAccess); c.Next() })
	gw.Use(RequireCoreAccessPurpose())
	gw.GET("/x", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"ok": true}) })

	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	rec := httptest.NewRecorder()
	gw.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d want 200", rec.Code)
	}
}
