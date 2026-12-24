package admin

import (
	"testing"

	"github.com/gin-gonic/gin"

	adminmodel "tokevo/core/internal/handlers/catalog/models"
)

func TestPeopleAdministrationRoutesAreRegistered(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	(&AdminRoute{
		adminModelRoute:    &adminmodel.AdminModelRoute{},
		adminProviderRoute: &adminmodel.AdminProviderRoute{},
	}).RegisterRouter(engine.Group("/v1"))

	got := map[string]bool{}
	for _, r := range engine.Routes() {
		got[r.Method+" "+r.Path] = true
	}
	for _, want := range []string{
		"POST /v1/admin/active-org/members/:user_id/disable",
		"POST /v1/admin/active-org/members/:user_id/enable",
		"GET /v1/admin/directory/platform-roles",
		"GET /v1/admin/organizations/:id/teams",
	} {
		if !got[want] {
			t.Errorf("route %q is not registered", want)
		}
	}
}
