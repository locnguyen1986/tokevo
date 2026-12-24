package creditgate_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"tokevo/core/internal/domain/billing/billingattempt"
	"tokevo/core/internal/domain/routing/inferencemetrics"
	"tokevo/core/internal/domain/usage/analytics/pricing"
	"tokevo/core/internal/handlers/inference/creditgate"
	"tokevo/core/internal/infra/billing"
)

func TestShadowSettlesEveryBypassBranch(t *testing.T) {
	offering := &creditgate.OfferingPrices{Catalog: sellCatalog(6000, 30000), Holds: []pricing.Catalog{sellCatalog(6000, 30000)}}
	for name, tc := range map[string]struct {
		mode      billingattempt.Mode
		model     string
		exempt    bool
		subject   string
		wantDelta float64
	}{
		"charge-exempt (the organization's own key)": {billingattempt.ModeEnforced, paidModel, true, testSubject, 0.00105},
		"per-organization unenrolled (DISABLED)":     {billingattempt.ModeDisabled, paidModel, false, testSubject, 0.00105},
		"unattributable (unbound principal)":         {billingattempt.ModeEnforced, freeModel, false, "", 0.0021},
	} {
		t.Run(name, func(t *testing.T) {
			peer := newPeer()
			peer.mode = tc.mode
			r := buildRig(t, peer, billing.CeilingAuthority)
			stubs := newSettleStubs()
			gate := settlingGate(t, r, stubs)

			gin.SetMode(gin.TestMode)
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader("{}"))
			setPrincipalWithSubject(c, tc.subject)
			req := withPrices(tc.model, offering)(c)
			req.ChargeExempt = tc.exempt
			ticket, err := gate.Admit(c.Request.Context(), c, req)
			require.NoError(t, err)
			require.True(t, ticket.Bypassed(), "the branch under test bypasses billing")

			stage := inferencemetrics.PriceStageSettle
			differs := inferencemetrics.PriceShadowCount(stage, inferencemetrics.PriceResultDiffers)
			diff := inferencemetrics.PriceShadowDiffUSD(stage)
			report, err := gate.Settle(context.Background(), ticket, settleOutcome())
			require.NoError(t, err)
			require.Equal(t, differs+1, inferencemetrics.PriceShadowCount(stage, inferencemetrics.PriceResultDiffers),
				"the settlement is compared")
			require.InDelta(t, diff+tc.wantDelta, inferencemetrics.PriceShadowDiffUSD(stage), 1e-12)
			require.False(t, report.Settled, "a bypass is never charged")
			require.Empty(t, stubs.resolutions, "no settlement is written")
			require.Zero(t, r.peer.authorizes, "no hold was taken")
		})
	}
}
