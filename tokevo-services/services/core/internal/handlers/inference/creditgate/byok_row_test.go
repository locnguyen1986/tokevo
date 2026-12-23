package creditgate_test

import (
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"tokevo/core/internal/domain/billing/billingadmission"
	"tokevo/core/internal/handlers/inference/creditgate"
	"tokevo/core/internal/infra/billing"
)

func TestRow_OrgKeyIsServedWithAnEmptyWalletAndNothingReachesBilling(t *testing.T) {
	peer := newPeer()
	peer.refuseStatus = http.StatusPaymentRequired
	peer.refuseCode = billingadmission.CodeInsufficientCredit
	r := buildRig(t, peer, billing.CeilingAuthority)

	platform := false
	r.mount("/chat", chatRequest(paidModel), &platform)
	require.Equal(t, http.StatusPaymentRequired, r.post(t, "/chat").Code, "an empty wallet refuses Tokevo capacity")
	require.False(t, platform)
	authorizesBefore, statusesBefore, rowsBefore := peer.authorizes, peer.statuses, len(r.attempts.all())

	orgKey := false
	exempt := func(c *gin.Context) creditgate.Request {
		req := chatRequest(paidModel)(c)
		req.ChargeExempt = true
		return req
	}
	r.mount("/chat-org-key", exempt, &orgKey)
	rec := r.post(t, "/chat-org-key")
	require.Equal(t, http.StatusOK, rec.Code, "body: %s", rec.Body.String())
	require.True(t, orgKey, "the org key's request must be dispatched")
	require.Equal(t, authorizesBefore, peer.authorizes, "billing must not be asked to authorize an org-key request")
	require.Equal(t, statusesBefore, peer.statuses, "billing's activation is not consulted for an org-key request")
	require.Equal(t, rowsBefore, len(r.attempts.all()), "no billing attempt is written for an org-key request")
}

func TestRow_OrgKeyReservationIsMarkedForBudgets(t *testing.T) {
	limits := &countingLimits{}
	r := buildRigWith(t, newPeer(), billing.CeilingAuthority, rigOpts{Limits: limits})
	platform, orgKey := false, false
	r.mount("/chat", chatRequest(paidModel), &platform)
	r.mount("/chat-org-key", func(c *gin.Context) creditgate.Request {
		req := chatRequest(paidModel)(c)
		req.ChargeExempt = true
		return req
	}, &orgKey)
	require.Equal(t, http.StatusOK, r.post(t, "/chat-org-key").Code)
	require.Equal(t, []bool{true}, limits.orgKey, "the org key's reservation is marked")
	_ = r.post(t, "/chat")
	require.Len(t, limits.orgKey, 2)
	require.False(t, limits.orgKey[1], "a Tokevo-served reservation is not")
}
