package creditgate_test

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"tokevo/core/internal/domain/billing/billingattempt"
	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/usage/analytics/pricing"
	"tokevo/core/internal/handlers/inference/creditgate"
	"tokevo/core/internal/infra/billing"
)

type fallbackProbe struct {
	plan creditgate.FallbackPlan

	primaryFails bool

	primaryContacted  bool
	fallbackContacted bool
	err               error
	held              string
}

func (r *rig) mountFallback(path string, build func(*gin.Context) creditgate.Request, probe *fallbackProbe) {
	r.engine.POST(path, func(c *gin.Context) {
		setPrincipal(c)
		ticket, err := r.gate.Admit(c.Request.Context(), c, build(c))
		if err != nil {
			if creditgate.WriteAdmissionRefusal(c, err) {
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		if a := ticket.Decision.Attempt; a != nil && a.AuthorizedAmount != nil {
			probe.held = a.AuthorizedAmount.String()
		}

		_ = r.gate.Dispatch(c.Request.Context(), ticket,
			func(context.Context, uuid.UUID) error {
				probe.primaryContacted = true
				if probe.primaryFails {
					return errors.New("primary provider: 429 rate limited")
				}
				return nil
			})

		probe.err = r.gate.DispatchFallback(c.Request.Context(), &ticket, probe.plan,
			func(context.Context, uuid.UUID) error {
				probe.fallbackContacted = true
				return nil
			})
		c.JSON(http.StatusOK, gin.H{"execution_id": ticket.ExecutionID.String()})
	})
}

func fallbackCatalog(prompt, completion int64) *pricing.Catalog {
	return &pricing.Catalog{
		Lines: []domainmodel.PriceLine{
			line(domainmodel.Per1KPromptTokens, prompt),
			line(domainmodel.Per1KCompletionTokens, completion),
		},
		MaxCompletionTokens: 8192,
		ContextLength:       200000,
	}
}

func TestDispatchFallback_WithinTheHoldIsServed(t *testing.T) {
	for name, catalog := range map[string]*pricing.Catalog{
		"a cheaper fallback":                    fallbackCatalog(2000, 10000),
		"a fallback priced exactly at the hold": fallbackCatalog(3000, 15000),
	} {
		r := buildRig(t, newPeer(), billing.CeilingAuthority)
		probe := &fallbackProbe{plan: creditgate.FallbackPlan{
			ProviderKey: "fallback-provider",
			Catalog:     catalog,
		}}
		r.mountFallback("/chat", chatRequest(paidModel), probe)

		rec := r.post(t, "/chat")
		require.Equal(t, http.StatusOK, rec.Code, "%s: body %s", name, rec.Body.String())
		require.True(t, probe.primaryContacted, "%s", name)
		require.NoError(t, probe.err, "%s: this fallback fits the hold", name)
		require.True(t, probe.fallbackContacted,
			"%s: a fallback within its hold must actually reach the provider", name)
		require.Equal(t, "0.06444", probe.held,
			"%s: the hold is the PRIMARY's ceiling, which is what the fallback is measured "+
				"against", name)

		children := r.attempts.providers()
		require.Len(t, children, 2, "%s: the primary child and the fallback child", name)
		primary, fallback := children[0], children[1]
		require.Equal(t, "anthropic", primary.ProviderKey, "%s", name)
		require.Equal(t, "fallback-provider", fallback.ProviderKey, "%s", name)
		require.Equal(t, 1, primary.ChildSeq, "%s", name)
		require.Equal(t, 2, fallback.ChildSeq, "%s", name)

		require.NotNil(t, primary.RequestKey, "%s", name)
		require.NotNil(t, fallback.RequestKey, "%s", name)
		require.NotEqual(t, *primary.RequestKey, *fallback.RequestKey, "%s", name)

		require.NotEmpty(t, fallback.PricingVersion, "%s", name)
		if name == "a cheaper fallback" {
			require.NotEqual(t, primary.PricingVersion, fallback.PricingVersion,
				"%s: different prices must content-address to a different version", name)
		}
	}
}

func TestDispatchFallback_OverTheHoldIsRefusedBeforeContact(t *testing.T) {
	for name, plan := range map[string]creditgate.FallbackPlan{
		"a dearer fallback": {
			ProviderKey: "expensive-provider",
			Catalog:     fallbackCatalog(3000, 30000),
		},
		"a fallback dearer by the smallest representable amount": {
			ProviderKey: "expensive-provider",
			Catalog:     fallbackCatalog(3000, 15001),
		},
		"no catalog supplied": {
			ProviderKey: "unknown-provider",
		},
		"a fallback catalog with no completion line": {
			ProviderKey: "half-priced-provider",
			Catalog: &pricing.Catalog{
				Lines: []domainmodel.PriceLine{
					line(domainmodel.Per1KPromptTokens, 3000),
				},
				MaxCompletionTokens: 8192,
				ContextLength:       200000,
			},
		},
	} {
		r := buildRig(t, newPeer(), billing.CeilingAuthority)
		probe := &fallbackProbe{plan: plan}
		r.mountFallback("/chat", chatRequest(paidModel), probe)

		rec := r.post(t, "/chat")
		require.Equal(t, http.StatusOK, rec.Code, "%s: body %s", name, rec.Body.String())
		require.True(t, probe.primaryContacted,
			"%s: the primary ran, so the fallback is a genuine second interaction", name)

		require.Error(t, probe.err, "%s", name)
		require.ErrorIs(t, probe.err, creditgate.ErrFallbackExceedsHold,
			"%s: the producers branch on this sentinel, so the type is the contract", name)
		require.False(t, probe.fallbackContacted,
			"%s: refused BEFORE contact — a hold that is checked after the provider has "+
				"already been asked bounds nothing", name)

		children := r.attempts.providers()
		require.Len(t, children, 1,
			"%s: only the primary's child — a refused fallback is not an interaction", name)
		require.Equal(t, "anthropic", children[0].ProviderKey, "%s", name)
	}
}

func TestDispatchFallback_AfterAFailedPrimaryIsRefusedByTheStateMachine(t *testing.T) {
	r := buildRig(t, newPeer(), billing.CeilingAuthority)
	probe := &fallbackProbe{
		primaryFails: true,
		plan: creditgate.FallbackPlan{
			ProviderKey: "fallback-provider",
			Catalog:     fallbackCatalog(1000, 5000),
		},
	}
	r.mountFallback("/chat", chatRequest(paidModel), probe)

	rec := r.post(t, "/chat")
	require.Equal(t, http.StatusOK, rec.Code, "body: %s", rec.Body.String())
	require.True(t, probe.primaryContacted)

	require.Error(t, probe.err,
		"if this now succeeds, the AT-13/AT-8 conflict described above has been resolved — "+
			"delete this test and fold the failed-primary shape into the tests above, which "+
			"are the ones that then become reachable in production")
	require.NotErrorIs(t, probe.err, creditgate.ErrFallbackExceedsHold,
		"the refusal is the attempt's STATE, not its ceiling: this fallback is cheaper than "+
			"the primary and fits the hold easily")
	require.ErrorContains(t, probe.err, "admits no provider call")
	require.False(t, probe.fallbackContacted)
}

func TestDispatchFallback_ABypassedTicketNeedsNoCatalog(t *testing.T) {
	peer := newPeer()
	peer.mode = billingattempt.ModeDisabled
	r := buildRig(t, peer, billing.CeilingAuthority)

	probe := &fallbackProbe{plan: creditgate.FallbackPlan{ProviderKey: "fallback-provider"}}
	r.mountFallback("/chat", chatRequest(paidModel), probe)

	rec := r.post(t, "/chat")
	require.Equal(t, http.StatusOK, rec.Code, "body: %s", rec.Body.String())
	require.NoError(t, probe.err,
		"a bypassed ticket holds nothing, so no catalog is needed to show a fallback fits it")
	require.True(t, probe.fallbackContacted)
	require.Zero(t, r.peer.authorizes, "a disabled org takes no hold at all")
}
