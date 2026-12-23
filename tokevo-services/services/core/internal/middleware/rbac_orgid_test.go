package middlewares

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"tokevo/contract"
)

func TestAPIKeyOrganizationID_ReadsBothSourcesInOrder(t *testing.T) {
	gin.SetMode(gin.TestMode)
	newCtx := func() *gin.Context {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
		return c
	}

	c := newCtx()
	if got := apiKeyOrganizationID(c); got != 0 {
		t.Errorf("nothing set: %d", got)
	}

	c = newCtx()
	c.Set("organization_id", uint(6))
	if got := apiKeyOrganizationID(c); got != 6 {
		t.Errorf("directly-validated key: %d, want 6", got)
	}

	c = newCtx()
	c.Set("organization_id", int64(8))
	if got := apiKeyOrganizationID(c); got != 8 {
		t.Errorf("int64 form: %d, want 8", got)
	}

	c = newCtx()
	c.Set("organization_id", uint(6))
	contract.SetAuthorizedRequest(c, contract.AuthorizedRequest{Principal: contract.Principal{OrgID: 9}})
	if got := apiKeyOrganizationID(c); got != 9 {
		t.Errorf("the verified principal wins: %d, want 9", got)
	}
}
