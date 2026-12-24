package creditgate_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"tokevo/core/internal/infra/billing"
)

const budgetPerBypassedAdmission = 20 * time.Microsecond

func TestBudget_DisabledCeilingCostsAlmostNothing(t *testing.T) {
	if testing.Short() {
		t.Skip("timing-sensitive; run without -short")
	}
	r := buildRig(t, newPeer(), billing.CeilingDisabled)

	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/chat", strings.NewReader("{}"))
	setPrincipal(c)
	build := chatRequest(paidModel)
	ctx := context.Background()

	_, err := r.gate.Admit(ctx, c, build(c))
	require.NoError(t, err)

	const n = 20000
	start := time.Now()
	for i := 0; i < n; i++ {
		ticket, admitErr := r.gate.Admit(ctx, c, build(c))
		if admitErr != nil || !ticket.Bypassed() {
			require.NoError(t, admitErr)
			require.True(t, ticket.Bypassed())
		}
	}
	perAdmission := time.Since(start) / n

	require.Zero(t, r.peer.statuses, "the DISABLED ceiling must contact no peer")
	require.Zero(t, r.peer.authorizes)
	require.Empty(t, r.attempts.all(), "and write no rows")

	t.Logf("bypassed admission: %s per call over %d calls (gate only)", perAdmission, n)
	require.Lessf(t, perAdmission, budgetPerBypassedAdmission,
		"the pre-billing admission path has grown expensive: %s per call against the "+
			"documented budget of %s. That budget is not a performance target — it is two "+
			"orders of magnitude above the cost of a predicate call and a UUID mint, so "+
			"exceeding it means I/O was added to the path a deployment with billing switched "+
			"off must not pay for", perAdmission, budgetPerBypassedAdmission)
}

func TestBudget_OneBillingRTTPerAdmission(t *testing.T) {
	r := buildRig(t, newPeer(), billing.CeilingAuthority)
	r.mount("/chat", chatRequest(paidModel), nil)

	const n = 50
	for i := 0; i < n; i++ {
		require.Equal(t, http.StatusOK, r.post(t, "/chat").Code)
	}

	require.Equal(t, n, r.peer.authorizes,
		"one Authorize per admission — that is the RTT §4.3 budgets for")
	require.Equalf(t, 1, r.peer.statuses,
		"%d admissions must share ONE status read: the activation state and the status "+
			"lease come from one snapshot, and splitting them would double the pre-flight "+
			"cost of every free request", n)

	hits, verifies := r.cache.Stats()
	require.Equal(t, uint64(1), verifies, "one synchronous verification")
	require.Equal(t, uint64(n-1), hits, "and n-1 cache hits")
}

func TestBudget_FreeAdmissionMakesNoBillingCallAtAll(t *testing.T) {
	r := buildRig(t, newPeer(), billing.CeilingAuthority)
	r.mount("/chat", chatRequest(freeModel), nil)

	const n = 25
	for i := 0; i < n; i++ {
		require.Equal(t, http.StatusOK, r.post(t, "/chat").Code)
	}
	require.Zero(t, r.peer.authorizes, "a free admission takes no hold")
	require.Equal(t, 1, r.peer.statuses, "and one status read serves them all")
	require.Len(t, r.attempts.all(), n, "each one is still an observation attempt")
}

func BenchmarkAdmission_Bypassed(b *testing.B) {
	r := buildRig(b, newPeer(), billing.CeilingDisabled)
	r.mount("/chat", chatRequest(paidModel), nil)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if rec := r.post(b, "/chat"); rec.Code != http.StatusOK {
			b.Fatalf("status %d", rec.Code)
		}
	}
}

func BenchmarkAdmission_Enforced(b *testing.B) {
	r := buildRig(b, newPeer(), billing.CeilingAuthority)
	r.mount("/chat", chatRequest(paidModel), nil)

	r.post(b, "/chat")

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if rec := r.post(b, "/chat"); rec.Code != http.StatusOK {
			b.Fatalf("status %d", rec.Code)
		}
	}
}

func BenchmarkAdmission_FreeStatusApproved(b *testing.B) {
	r := buildRig(b, newPeer(), billing.CeilingAuthority)
	r.mount("/chat", chatRequest(freeModel), nil)
	r.post(b, "/chat")

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if rec := r.post(b, "/chat"); rec.Code != http.StatusOK {
			b.Fatalf("status %d", rec.Code)
		}
	}
}
