package usage

import (
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"tokevo/contract"
)

func TestAdjustmentActorFromGatewayPrincipal(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/", nil)
	if got := actorUserID(c); got != nil {
		t.Fatalf("no caller: want nil, got %d", *got)
	}
	contract.SetAuthorizedRequest(c, contract.AuthorizedRequest{Principal: contract.Principal{ID: 42, OrgID: 2}})
	got := actorUserID(c)
	if got == nil || *got != 42 {
		t.Fatalf("want actor 42, got %v", got)
	}
}
