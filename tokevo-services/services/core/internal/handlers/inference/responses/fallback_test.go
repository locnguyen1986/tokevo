package responses

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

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

type byModel map[string]*domainmodel.ProviderModel

func (r byModel) SelectProviderModelForModelPublicID(_ context.Context, id string) (*domainmodel.ProviderModel, *domainmodel.Provider, error) {
	if pm, ok := r[id]; ok {
		return pm, openAI, nil
	}
	return nil, nil, nil
}

func (r byModel) SelectProviderModelForModelPublicIDIncludingInactive(ctx context.Context, id string) (*domainmodel.ProviderModel, *domainmodel.Provider, error) {
	return r.SelectProviderModelForModelPublicID(ctx, id)
}

func TestCreateResponse_Fallback(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for name, tc := range map[string]struct {
		body   string
		header string
		tried  []string
		status int
	}{
		"a virtual model falls back":                     {`{"model":"acme/high","input":"hi"}`, "", []string{"large", "small"}, http.StatusOK},
		"a named model falls back when asked":            {`{"model":"acme/large","input":"hi"}`, "acme/small", []string{"large", "small"}, http.StatusOK},
		"a named model alone does not":                   {`{"model":"acme/large","input":"hi"}`, "", []string{"large"}, 529},
		"a continued response stays with its provider":   {`{"model":"acme/high","input":"hi","previous_response_id":"resp_0"}`, "", []string{"large"}, 529},
		"a stored conversation stays with its provider":  {`{"model":"acme/high","input":"hi","conversation":"conv_0"}`, "", []string{"large"}, 529},
		"a null previous response is not a conversation": {`{"model":"acme/high","input":"hi","previous_response_id":null}`, "", []string{"large", "small"}, http.StatusOK},
	} {
		t.Run(name, func(t *testing.T) {
			fwd := &scriptedForwarder{status: map[string]int{"large": 529}}
			routes := &memRoutes{}
			h := &ResponseHandler{forwarder: fwd, routes: routes, virtual: acmeHigh(), resolver: byModel{
				"acme/large": {ID: 1, ModelPublicID: "acme/large", ProviderOriginalModelID: "large"},
				"acme/small": {ID: 2, ModelPublicID: "acme/small", ProviderOriginalModelID: "small"},
			}}
			c, rec := newCtx(http.MethodPost, "/v1/responses", tc.body)
			if tc.header != "" {
				c.Request.Header.Set(modelroute.HeaderFallbackModels, tc.header)
			}
			h.CreateResponse(c)
			require.Equal(t, tc.tried, fwd.tried)
			require.Equal(t, tc.status, rec.Code)
			if tc.status == http.StatusOK {
				require.Equal(t, "acme/small", routes.rows[routeKey("resp_small", 7)].ModelPublicID, "a follow-up goes to the model that answered")
			}
		})
	}
}
