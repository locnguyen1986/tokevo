package usage

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"tokevo/contract"
	"tokevo/core/internal/domain/limits/usagelimits"
	"tokevo/core/internal/domain/usage/tokenusage"
)

// unreadableLimits is a budget store: failing, or empty when err is nil.
type unreadableLimits struct {
	limitRepoStub
	err error
}

func (u *unreadableLimits) GetPolicy(context.Context, int64) (*usagelimits.Policy, error) {
	return nil, u.err
}
func (u *unreadableLimits) GetWindow(context.Context, int64) (*usagelimits.Window, error) {
	return nil, u.err
}

// A budget that could not be read is not a budget that does not exist: the
// answer is a 500 with an id to trace and none of the cause.
func TestLimitReads_AStoreFailureIsNotAMissingBudget(t *testing.T) {
	routes := map[string]func(*UsageHandler, *gin.Context){
		"platform update": (*UsageHandler).UpdateUsageLimitPolicy,
		"org update":      (*UsageHandler).UpdateOrgUsageLimitPolicy,
		"org delete":      (*UsageHandler).DeleteOrgUsageLimitPolicy,
		"window reset":    (*UsageHandler).ResetOrgUsageLimitWindow,
		"events":          (*UsageHandler).ListOrgBudgetEvents,
	}
	for name, call := range routes {
		for _, storeErr := range []error{nil, errors.New("dial tcp 10.0.0.9:5432: refused")} {
			h := NewUsageHandler(nil, usagelimits.NewService(&unreadableLimits{err: storeErr}), nil, nil, nil, nil, nil, nil, nil, nil)
			c, rec := analyticsContext("/", 7, 1, gin.Params{{Key: "id", Value: "3"}, {Key: "policyId", Value: "3"}, {Key: "windowId", Value: "3"}})
			c.Request = c.Request.Clone(c.Request.Context())
			c.Request.Method = http.MethodPatch
			c.Request.Body = http.NoBody
			if strings.HasSuffix(name, "update") {
				c.Request.Body = httptest.NewRequest(http.MethodPatch, "/", strings.NewReader(`{"enabled":true}`)).Body
			}
			call(h, c)
			if storeErr == nil {
				require.Equal(t, http.StatusNotFound, rec.Code, name)
				continue
			}
			require.Equal(t, http.StatusInternalServerError, rec.Code, name)
			require.NotContains(t, rec.Body.String(), "10.0.0.9", name)
			var body map[string]any
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body), name)
			require.NotEmpty(t, body["code"], name)
			require.NotEmpty(t, body["error"], name)
		}
	}
}

// A budget keeps the organization it was created in, so a change that names one
// is refused rather than answered as if it had been made.
func TestLimitPatch_RefusesAnOrganization(t *testing.T) {
	h := NewUsageHandler(nil, usagelimits.NewService(&unreadableLimits{}), nil, nil, nil, nil, nil, nil, nil, nil)
	for _, call := range []func(*UsageHandler, *gin.Context){(*UsageHandler).UpdateUsageLimitPolicy, (*UsageHandler).UpdateOrgUsageLimitPolicy} {
		c, rec := analyticsContext("/", 7, 1, gin.Params{{Key: "id", Value: "3"}, {Key: "policyId", Value: "3"}})
		c.Request.Body = httptest.NewRequest(http.MethodPatch, "/", strings.NewReader(`{"organization_id":9}`)).Body
		call(h, c)
		require.Equal(t, http.StatusBadRequest, rec.Code)
		require.Contains(t, rec.Body.String(), "organization_id cannot be changed")
	}
}

// The caller's own routes answer for the period asked for or not at all.
func TestCallerUsageRoutes_RefuseAWindowTheyWouldNotAnswer(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := NewUsageHandler(tokenusage.NewService(stubTokenUsageRepo{}), nil, nil, nil, nil, nil, nil, nil, nil, nil)
	for name, call := range map[string]func(*UsageHandler, *gin.Context){
		"activity": (*UsageHandler).GetMyActivityV2, "requests": (*UsageHandler).ListMyRequests,
		"keys": (*UsageHandler).GetMyKeyUsage, "key": (*UsageHandler).GetMyKeyDetail,
	} {
		for query, want := range map[string]int{
			"":                      http.StatusOK,
			"start_date=garbage":    http.StatusBadRequest,
			"end_date=2026-13-40":   http.StatusBadRequest,
			"start_date=2020-01-01": http.StatusBadRequest,
			"start_date=2026-09-01&end_date=2026-09-30": http.StatusOK,
			"start_date=2026-09-30&end_date=2026-09-01": http.StatusBadRequest,
		} {
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodGet, "/?"+query, nil)
			c.Params = gin.Params{{Key: "apiKeyId", Value: "none"}}
			contract.SetAppUser(c, &contract.AppUser{ID: 7})
			call(h, c)
			require.Equal(t, want, rec.Code, "%s?%s: %s", name, query, rec.Body.String())
		}
	}
}
