package creditgate_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"tokevo/core/internal/domain/routing/inferencemetrics"
	"tokevo/core/internal/domain/usage/analytics/pricing"
	"tokevo/core/internal/handlers/inference/creditgate"
	"tokevo/core/internal/infra/billing"
)

func TestShadowTwoUnpricedHoldsAreUnavailableNeverAMatch(t *testing.T) {
	r := buildRig(t, newPeer(), billing.CeilingDisabled)
	prices := &creditgate.OfferingPrices{Catalog: pricing.Catalog{MaxCompletionTokens: 8192, ContextLength: 200000}}
	stage := inferencemetrics.PriceStageHold
	match := inferencemetrics.PriceShadowCount(stage, inferencemetrics.PriceResultMatch)
	unavailable := inferencemetrics.PriceShadowCount(stage, inferencemetrics.PriceResultUnavailable)
	probe := &admitProbe{}
	r.mountProbe("/chat", withPrices(unpricedModel, prices), probe)
	rec := r.post(t, "/chat")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, match, inferencemetrics.PriceShadowCount(stage, inferencemetrics.PriceResultMatch), "two unpriced sides are no match")
	require.Equal(t, unavailable+1, inferencemetrics.PriceShadowCount(stage, inferencemetrics.PriceResultUnavailable))
}

func TestShadowAdmittedSettlementWithNoUsageIsUnavailable(t *testing.T) {
	r := buildRig(t, newPeer(), billing.CeilingAuthority)
	stubs := newSettleStubs()
	gate := settlingGate(t, r, stubs)
	prices := &creditgate.OfferingPrices{Catalog: sellCatalog(6000, 30000), Holds: []pricing.Catalog{sellCatalog(6000, 30000)}}
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader("{}"))
	setPrincipal(c)
	ticket, err := gate.Admit(c.Request.Context(), c, withPrices(paidModel, prices)(c))
	require.NoError(t, err)
	require.False(t, ticket.Bypassed())

	stage := inferencemetrics.PriceStageSettle
	unavailable := inferencemetrics.PriceShadowCount(stage, inferencemetrics.PriceResultUnavailable)
	unknown := settleOutcome()
	unknown.UsageKnown = false
	_, _ = gate.Settle(context.Background(), ticket, unknown)
	require.Equal(t, unavailable+1, inferencemetrics.PriceShadowCount(stage, inferencemetrics.PriceResultUnavailable))
}

func TestShadowComparesTheSettlementOfABypassedRequest(t *testing.T) {
	r := buildRig(t, newPeer(), billing.CeilingDisabled)
	stubs := newSettleStubs()
	gate := settlingGate(t, r, stubs)
	prices := &creditgate.OfferingPrices{Catalog: sellCatalog(6000, 30000), Holds: []pricing.Catalog{sellCatalog(6000, 30000)}}
	admit := func() creditgate.Ticket {
		gin.SetMode(gin.TestMode)
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader("{}"))
		setPrincipal(c)
		ticket, err := gate.Admit(c.Request.Context(), c, withPrices(paidModel, prices)(c))
		require.NoError(t, err)
		require.True(t, ticket.Bypassed(), "billing is off")
		return ticket
	}

	stage := inferencemetrics.PriceStageSettle
	differs := inferencemetrics.PriceShadowCount(stage, inferencemetrics.PriceResultDiffers)
	diff := inferencemetrics.PriceShadowDiffUSD(stage)
	report, err := gate.Settle(context.Background(), admit(), settleOutcome())
	require.NoError(t, err)
	require.False(t, report.Settled, "a bypass is never charged")
	require.Empty(t, stubs.resolutions, "no settlement is written")
	require.Equal(t, differs+1, inferencemetrics.PriceShadowCount(stage, inferencemetrics.PriceResultDiffers))
	require.InDelta(t, diff+0.00105, inferencemetrics.PriceShadowDiffUSD(stage), 1e-12)

	unavailable := inferencemetrics.PriceShadowCount(stage, inferencemetrics.PriceResultUnavailable)
	unknown := settleOutcome()
	unknown.UsageKnown = false
	_, err = gate.Settle(context.Background(), admit(), unknown)
	require.NoError(t, err)
	require.Equal(t, unavailable+1, inferencemetrics.PriceShadowCount(stage, inferencemetrics.PriceResultUnavailable),
		"no reported usage: no comparison, counted")
}
