package models

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"tokevo/contract"
	"tokevo/core/internal/domain/routing/orgcredential"
	modelresponses "tokevo/core/internal/responses/model"
)

type stubBYOK struct{ models []orgcredential.MemberModel }

func (s stubBYOK) MemberModels(context.Context, uint) (bool, orgcredential.Settings, []orgcredential.MemberModel, error) {
	return true, orgcredential.Settings{}, s.models, nil
}

// An organization's own key does not bring a voice model back onto the list.
func TestGetModels_LeavesOrgKeyVoiceModelsOff(t *testing.T) {
	gin.SetMode(gin.TestMode)
	route := &ModelRoute{
		modelHandler: &stubSource{models: accessible("openai/gpt-5.5")},
		byokModels: stubBYOK{models: []orgcredential.MemberModel{
			{ModelPublicID: "openai/gpt-realtime-2.1", Kind: "openai", Status: orgcredential.StatusActive},
			{ModelPublicID: "openai/gpt-transcribe", Kind: "openai", Status: orgcredential.StatusActive},
			{ModelPublicID: "openai/gpt-5.6-sol", Kind: "openai", Status: orgcredential.StatusActive},
		}},
	}
	ids := listedIDs(t, newModelsRequest(t, route, 42, "").Body.Bytes())
	if len(ids) != 2 || ids[0] != "openai/gpt-5.5" || ids[1] != "openai/gpt-5.6-sol" {
		t.Fatalf("agent list = %v, want the text models only", ids)
	}
}

// Coding agents pick from /v1/models, so the voice-only models are left off
// it; the provider-data rows admin forms read still carry them.
func TestGetModels_LeavesVoiceModelsOffTheAgentList(t *testing.T) {
	gin.SetMode(gin.TestMode)
	route := &ModelRoute{modelHandler: &stubSource{models: accessible(
		"openai/gpt-5.5", "openai/gpt-realtime-2.1-mini", "openai/gpt-transcribe", "openai/gpt-live-transcribe", "anthropic/claude-sonnet-5")}}

	rec := newModelsRequest(t, route, 42, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	ids := listedIDs(t, rec.Body.Bytes())
	if len(ids) != 2 || ids[0] != "openai/gpt-5.5" || ids[1] != "anthropic/claude-sonnet-5" {
		t.Fatalf("agent list = %v, want only the text models", ids)
	}

	rec = newModelsRequest(t, route, 42, "true")
	var withProvider modelresponses.ModelWithProviderResponseList
	if err := json.Unmarshal(rec.Body.Bytes(), &withProvider); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(withProvider.Data) != 5 {
		t.Fatalf("provider-data rows keep every model: %d", len(withProvider.Data))
	}
}

// A platform model listed under its alias is not listed again under its own id
// because the organization's key serves it too.
func TestAppendBYOKModelsKnowsThePlatformAlias(t *testing.T) {
	gin.SetMode(gin.TestMode)
	route := &ModelRoute{byokModels: stubBYOK{models: []orgcredential.MemberModel{
		{ModelPublicID: "acme/long-name", Kind: "openai", Status: orgcredential.StatusActive},
	}}}
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	contract.SetAuthorizedRequest(c, contract.AuthorizedRequest{Principal: contract.Principal{ID: 1, OrgID: 42}})
	platform := []modelresponses.ModelResponse{{ID: "acme/short"}}
	if got := route.appendBYOKModels(c, platform, map[string]string{"acme/long-name": "acme/short"}); len(got) != 1 {
		t.Fatalf("listed twice: %v", got)
	}
	if got := route.appendBYOKModels(c, platform, nil); len(got) != 2 {
		t.Fatalf("a model only the key serves must be listed: %v", got)
	}
}
