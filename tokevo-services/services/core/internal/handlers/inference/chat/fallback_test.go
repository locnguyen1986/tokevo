package chat

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"tokevo/contract"
	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/handlers/inference/modelroute"
	"tokevo/core/internal/infra/inference"
)

type scriptedForwarder struct {
	status map[string]int
	tried  []string
	bodies []string
}

func (f *scriptedForwarder) ForwardPassthrough(_ context.Context, w http.ResponseWriter, req inference.PassthroughRequest) (int, *inference.PassthroughUsage, error) {
	var body struct {
		Model string `json:"model"`
	}
	_ = json.Unmarshal(req.Body, &body)
	f.tried = append(f.tried, body.Model)
	f.bodies = append(f.bodies, string(req.Body))
	status := f.status[body.Model]
	if status == 0 {
		status = http.StatusOK
	}
	if status != http.StatusOK && req.AbandonOnRejection != nil && req.AbandonOnRejection(status) {
		return 0, nil, &inference.AbandonedError{Status: status}
	}
	w.WriteHeader(status)
	_, _ = w.Write([]byte(`{"model":"` + body.Model + `"}`))
	return status, &inference.PassthroughUsage{ResponseID: "resp_" + body.Model}, nil
}

type stubVirtual map[string]*domainmodel.VirtualModel

func (s stubVirtual) Lookup(_ context.Context, id string) (*domainmodel.VirtualModel, bool) {
	vm, ok := s[id]
	return vm, ok
}

func acmeHigh() stubVirtual {
	return stubVirtual{"acme/high": {PublicID: "acme/high", Enabled: true, MaxAttempts: 2,
		Candidates: []string{"acme/large", "acme/small"}, FallbackOn: domainmodel.DefaultVirtualModelFallbackOn}}
}

func fallbackHandler(status map[string]int) (*ChatHandler, *scriptedForwarder) {
	fwd := &scriptedForwarder{status: status}
	return &ChatHandler{forwarder: fwd, virtual: acmeHigh(), resolver: &byModelResolver{models: map[string]*domainmodel.ProviderModel{
		"acme/large": {ID: 1, ModelPublicID: "acme/large", ProviderOriginalModelID: "large"},
		"acme/small": {ID: 2, ModelPublicID: "acme/small", ProviderOriginalModelID: "small"},
	}}}, fwd
}

func TestForward_FallsBackDownAVirtualModelChain(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h, fwd := fallbackHandler(map[string]int{"large": 529})
	c := newGinCtx(`{"model":"acme/high","temperature":0.1,"messages":[]}`, contract.PrincipalAPIKey)
	require.NoError(t, h.Forward(context.Background(), c, 7))
	require.Equal(t, []string{"large", "small"}, fwd.tried)
	require.Equal(t, `{"model":"small","temperature":0.1,"messages":[]}`, fwd.bodies[1], "only the model id changes between attempts")
	require.Equal(t, http.StatusOK, c.Writer.Status())
	require.Equal(t, "acme/small", c.Writer.Header().Get(modelroute.HeaderRoutedModel))
	require.Equal(t, "1", c.Writer.Header().Get(modelroute.HeaderFallbackAttempts))
}

func TestForward_FallsBackToTheModelsTheRequestNames(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h, fwd := fallbackHandler(map[string]int{"large": 503})
	c := newGinCtx(`{"model":"acme/large","messages":[]}`, contract.PrincipalAPIKey)
	c.Request.Header.Set(modelroute.HeaderFallbackModels, "acme/small")
	require.NoError(t, h.Forward(context.Background(), c, 7))
	require.Equal(t, []string{"large", "small"}, fwd.tried)
}

func TestForward_WithoutTheHeaderAFailureReachesTheClient(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h, fwd := fallbackHandler(map[string]int{"large": 503})
	c := newGinCtx(`{"model":"acme/large","messages":[]}`, contract.PrincipalAPIKey)
	require.NoError(t, h.Forward(context.Background(), c, 7))
	require.Equal(t, []string{"large"}, fwd.tried)
	require.Equal(t, http.StatusServiceUnavailable, c.Writer.Status())
}

func TestForward_TheLastFailureReachesTheClient(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h, fwd := fallbackHandler(map[string]int{"large": 503, "small": 429})
	c := newGinCtx(`{"model":"acme/high","messages":[]}`, contract.PrincipalAPIKey)
	require.NoError(t, h.Forward(context.Background(), c, 7))
	require.Equal(t, []string{"large", "small"}, fwd.tried)
	require.Equal(t, http.StatusTooManyRequests, c.Writer.Status())
}
