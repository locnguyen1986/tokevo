package mebootstrap

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"tokevo/contract"
)

type fakeOrgFeatures struct{ memberOf uint }

func (f fakeOrgFeatures) IsOrgMember(_ context.Context, orgID, userID uint) (bool, error) {
	return userID == 7 && orgID == f.memberOf, nil
}

func (f fakeOrgFeatures) GetOrganizationFeatures(context.Context, uint) (map[string]bool, error) {
	return map[string]bool{"byok": true}, nil
}

func TestOrgFeaturesAnswersOnlyForTheCallersOrganization(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		name           string
		org            uint
		serviceAccount string
		want           int
	}{
		{"own organization", 3, "", http.StatusOK},
		{"an organization the caller named", 9, "", http.StatusForbidden},
		{"no organization", 0, "", http.StatusOK},
		{"an agent has no membership", 9, "sa_1", http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodGet, "/v1/me/org-features?organization_id=9", nil)
			c.Set("user_id", "7")
			if tc.org != 0 {
				c.Set("organization_id", tc.org)
			}
			contract.SetAuthorizedRequest(c, contract.AuthorizedRequest{Principal: contract.Principal{ServiceAccountID: tc.serviceAccount}})
			(&OrgFeaturesHandler{organizations: fakeOrgFeatures{memberOf: 3}}).OrgFeatures(c)
			require.Equal(t, tc.want, rec.Code)
			if tc.want != http.StatusOK {
				require.NotContains(t, rec.Body.String(), "byok")
			}
		})
	}
}
