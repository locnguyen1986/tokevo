package modelroute

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/catalog/routingcost"
	"tokevo/core/internal/domain/limits/usagelimits"
	"tokevo/core/internal/domain/routing/modelrouter"
	"tokevo/core/internal/handlers/inference/passthrough"
)

type stubVirtuals map[string]*domainmodel.VirtualModel

func (s stubVirtuals) Lookup(_ context.Context, requested string) (*domainmodel.VirtualModel, bool) {
	vm, ok := s[requested]
	return vm, ok
}

func servable(ids ...string) ModelResolver {
	return func(_ context.Context, id string) (*domainmodel.ProviderModel, *domainmodel.Provider, error) {
		for _, known := range ids {
			if known == id {
				return &domainmodel.ProviderModel{ModelPublicID: id}, &domainmodel.Provider{}, nil
			}
		}
		return nil, nil, nil
	}
}

func highChain() stubVirtuals {
	return stubVirtuals{"acme/high": {PublicID: "acme/high", Enabled: true, MaxAttempts: 3,
		Candidates: []string{"a/missing", "a/opus", "a/sonnet"}, FallbackOn: domainmodel.DefaultVirtualModelFallbackOn}}
}

func runWith(ctx context.Context, c *gin.Context, ch *Chain, answers map[string]error) ([]string, error) {
	var tried []string
	err := ch.Run(ctx, c, func(a Attempt) error {
		tried = append(tried, a.Model)
		return answers[a.Model]
	})
	return tried, err
}

func TestPlan_VirtualModelSkipsWhatCannotServeWithoutSpendingAnAttempt(t *testing.T) {
	c, w, ctx := newCtx(`{}`)
	ch, err := Plan(ctx, c, ChainRequest{Requested: "acme/high", Generates: true, Virtual: highChain(), Resolve: servable("a/opus", "a/sonnet")})
	require.NoError(t, err)
	require.Equal(t, []string{"a/opus", "a/sonnet"}, ch.Models)
	tried, err := runWith(ctx, c, ch, map[string]error{"a/opus": &passthrough.AbandonedError{Status: 529}})
	require.NoError(t, err)
	require.Equal(t, []string{"a/opus", "a/sonnet"}, tried)
	require.Equal(t, "a/sonnet", w.Header().Get(HeaderRoutedModel))
	require.Equal(t, "acme/high", w.Header().Get(HeaderVirtualModel))
	require.Equal(t, "1", w.Header().Get(HeaderFallbackAttempts))
}

func TestPlan_VirtualModelWithNothingServableIs503(t *testing.T) {
	c, _, ctx := newCtx(`{}`)
	_, err := Plan(ctx, c, ChainRequest{Requested: "acme/high", Generates: true, Virtual: highChain(), Resolve: servable()})
	var re *Error
	require.ErrorAs(t, err, &re)
	require.Equal(t, http.StatusServiceUnavailable, re.Status)
}

func TestPlan_StatefulOrNonGeneratingRequestsGetOneCandidate(t *testing.T) {
	for name, req := range map[string]ChainRequest{
		"continues provider state": {Generates: true, Stateful: true},
		"generates nothing":        {},
	} {
		t.Run(name, func(t *testing.T) {
			c, _, ctx := newCtx(`{}`)
			c.Request.Header.Set(HeaderFallbackModels, "a/sonnet")
			req.Virtual, req.Resolve = highChain(), servable("a/opus", "a/sonnet")
			req.Requested = "acme/high"
			ch, err := Plan(ctx, c, req)
			require.NoError(t, err)
			require.Equal(t, []string{"a/opus"}, ch.Models)
			req.Requested = "a/opus"
			ch, err = Plan(ctx, c, req)
			require.NoError(t, err)
			require.Equal(t, []string{"a/opus"}, ch.Models)
		})
	}
}

func TestPlan_AnOrdinaryModelNeverFallsBackUnlessTheRequestAsks(t *testing.T) {
	c, w, ctx := newCtx(`{}`)
	ch, err := Plan(ctx, c, ChainRequest{Requested: "a/opus", Generates: true, Resolve: servable("a/opus")})
	require.NoError(t, err)
	var abandonOffered bool
	refused := &passthrough.AbandonedError{Status: 529}
	err = ch.Run(ctx, c, func(a Attempt) error { abandonOffered = a.Abandon != nil; return refused })
	require.Same(t, refused, err)
	require.False(t, abandonOffered)
	require.Empty(t, w.Header())
}

func TestPlan_TheRequestCanNameItsOwnFallbacks(t *testing.T) {
	c, w, ctx := newCtx(`{}`)
	c.Request.Header.Set(HeaderFallbackModels, " a/off, a/opus ,a/sonnet, a/sonnet")
	ch, err := Plan(ctx, c, ChainRequest{Requested: "a/opus", Generates: true, Resolve: servable("a/opus", "a/sonnet")})
	require.NoError(t, err)
	require.Equal(t, []string{"a/opus", "a/sonnet"}, ch.Models, "unknown and repeated models are dropped")
	tried, err := runWith(ctx, c, ch, map[string]error{"a/opus": &usagelimits.LimitExceededError{Result: &usagelimits.CheckResult{}}})
	require.NoError(t, err)
	require.Equal(t, []string{"a/opus", "a/sonnet"}, tried, "a model over its usage limit yields to the next")
	require.Equal(t, "a/sonnet", w.Header().Get(HeaderRoutedModel))
	require.Empty(t, w.Header().Get(HeaderVirtualModel))
}

func TestPlan_AnUnknownRequestedModelStaysFirstSoItIsStill404(t *testing.T) {
	c, _, ctx := newCtx(`{}`)
	c.Request.Header.Set(HeaderFallbackModels, "a/sonnet")
	ch, err := Plan(ctx, c, ChainRequest{Requested: "a/typo", Generates: true, Resolve: servable("a/sonnet")})
	require.NoError(t, err)
	notFound := errors.New("model not found")
	tried, err := runWith(ctx, c, ch, map[string]error{"a/typo": notFound})
	require.Same(t, notFound, err)
	require.Equal(t, []string{"a/typo"}, tried)
}

func TestPlan_TooManyRequestedFallbacksIs400(t *testing.T) {
	c, _, ctx := newCtx(`{}`)
	c.Request.Header.Set(HeaderFallbackModels, "a,b,c,d,e")
	_, err := Plan(ctx, c, ChainRequest{Requested: "a/opus", Generates: true, Resolve: servable("a/opus")})
	var re *Error
	require.ErrorAs(t, err, &re)
	require.Equal(t, http.StatusBadRequest, re.Status)
}

func TestRun_AStatusOutsideTheSetIsNotOfferedForFallback(t *testing.T) {
	c, _, ctx := newCtx(`{}`)
	ch, err := Plan(ctx, c, ChainRequest{Requested: "acme/high", Generates: true, Virtual: highChain(), Resolve: servable("a/opus", "a/sonnet")})
	require.NoError(t, err)
	_ = ch.Run(ctx, c, func(a Attempt) error {
		require.False(t, a.Abandon(http.StatusBadRequest))
		require.True(t, a.Abandon(http.StatusBadGateway))
		return nil
	})
}

func TestRun_NothingIsRetriedOnceTheAnswerHasStarted(t *testing.T) {
	c, _, ctx := newCtx(`{}`)
	ch, err := Plan(ctx, c, ChainRequest{Requested: "acme/high", Generates: true, Virtual: highChain(), Resolve: servable("a/opus", "a/sonnet")})
	require.NoError(t, err)
	var tried []string
	_ = ch.Run(ctx, c, func(a Attempt) error {
		tried = append(tried, a.Model)
		c.String(http.StatusOK, "partial")
		return &passthrough.AbandonedError{Status: 502}
	})
	require.Equal(t, []string{"a/opus"}, tried)
}

func TestRun_AutoRoutingRecordsTheModelThatAnsweredAndWhatWasTried(t *testing.T) {
	c, w, ctx := newCtx(`{"model":"tokevo/auto"}`)
	d := (&modelrouter.Decision{Requested: modelrouter.VirtualModelID, Model: "a/small", Tier: "fast", ClassifierInputTokens: 500}).
		WithAlternates(modelrouter.Alternate{Model: "a/mid", Tier: "balanced", TierRank: 1})
	ch, err := Plan(ctx, c, ChainRequest{Requested: modelrouter.VirtualModelID, Generates: true, Router: &fakeRouter{decision: d}, Resolve: servable()})
	require.NoError(t, err)
	tried, err := runWith(ctx, c, ch, map[string]error{"a/small": &passthrough.AbandonedError{Status: 503}})
	require.NoError(t, err)
	require.Equal(t, []string{"a/small", "a/mid"}, tried)
	require.Equal(t, "a/mid", w.Header().Get(HeaderRoutedModel))
	require.Equal(t, "1", w.Header().Get(HeaderFallbackAttempts))
	var got modelrouter.Decision
	require.NoError(t, json.Unmarshal(routingcost.FromContext(ctx).ModelRoute, &got))
	require.Equal(t, "a/mid", got.Model)
	require.Equal(t, "balanced", got.Tier)
	require.Equal(t, []string{"a/small"}, got.FallbackFrom)
	require.Equal(t, 500, got.ClassifierInputTokens, "reports skip abandoned rows, so the answer's row carries the classifier call")
}
