package generation

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"

	"tokevo/contract"
	"tokevo/core/internal/domain/billing/billinggeneration"
)

const (
	callerOrg    = 42
	callerSubj   = "org_00000000deadbeef"
	wrongSubj    = "org_00000000feedface"
	foreignOrg   = 99
	fixedExecStr = "11111111-2222-3333-4444-555555555555"
)

type fakeRepo struct {
	gen  *billinggeneration.Generation
	list []billinggeneration.Generation
	err  error

	gotScope     billinggeneration.Scope
	gotExecution uuid.UUID
	gotClientID  string
	gotLimit     int
	calls        int
}

func (f *fakeRepo) Get(_ context.Context, scope billinggeneration.Scope,
	executionID uuid.UUID) (*billinggeneration.Generation, error) {
	f.calls++
	f.gotScope, f.gotExecution = scope, executionID
	if f.err != nil {
		return nil, f.err
	}
	return f.gen, nil
}

func (f *fakeRepo) ListByClientRequestID(_ context.Context, scope billinggeneration.Scope,
	clientRequestID string, limit int) ([]billinggeneration.Generation, error) {
	f.calls++
	f.gotScope, f.gotClientID, f.gotLimit = scope, clientRequestID, limit
	if f.err != nil {
		return nil, f.err
	}
	return f.list, nil
}

func call(t *testing.T, h *Handler, method, target string, orgID int64) *httptest.ResponseRecorder {
	t.Helper()
	return callAs(t, h, method, target, orgID, callerSubj)
}

func callAs(t *testing.T, h *Handler, method, target string,
	orgID int64, subject string) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(method, target, nil)
	if orgID > 0 {
		contract.SetAuthorizedRequest(c, contract.AuthorizedRequest{
			Principal: contract.Principal{
				ID: 7, OrgID: orgID, Type: contract.PrincipalAPIKey,
				BillingSubjectID: subject,
			},
		})
	}
	if strings.HasPrefix(target, "/v1/generations") {
		h.ListGenerations(c)
	} else {
		h.GetGeneration(c)
	}
	return rec
}

func settledGeneration(t *testing.T) *billinggeneration.Generation {
	t.Helper()
	charge := decimal.RequireFromString("0.001234567891")
	rated := decimal.RequireFromString("0.002")
	ceiling := decimal.RequireFromString("0.5")
	contact := time.Date(2026, 8, 29, 10, 0, 0, 0, time.UTC)
	settled := contact.Add(1500 * time.Millisecond)
	latency := int64(1500)
	return &billinggeneration.Generation{
		ExecutionID:      uuid.MustParse(fixedExecStr),
		BillingSubjectID: callerSubj,
		Status:           billinggeneration.StatusFinal,
		Resolution:       "CAPTURE",
		AdmissionKind:    "CREDIT_AUTHORIZED",
		BillingMode:      "ENFORCED",
		AttemptState:     "SETTLED",
		Money: billinggeneration.Money{
			Currency:         "USD",
			CustomerCharge:   &charge,
			RatedActual:      &rated,
			AuthorizedAmount: &ceiling,
			PricingVersion:   "pv-1",
		},
		Model:                  "vendor/model",
		RoutingTarget:          "vendor/model-upstream",
		Provider:               "openai",
		ServingProvider:        "openai-fallback",
		ProviderRequestID:      "req_upstream_1",
		Streamed:               true,
		Usage:                  &billinggeneration.TokenCounts{PromptTokens: 100, CompletionTokens: 50, TotalTokens: 150},
		CreatedAt:              contact.Add(-time.Second),
		ProviderFirstContactAt: &contact,
		SettledAt:              &settled,
		LatencyMs:              &latency,
	}
}

func TestGetGenerationReturnsTheSettledCharge(t *testing.T) {
	repo := &fakeRepo{gen: settledGeneration(t)}
	h := NewHandler(repo)

	rec := call(t, h, http.MethodGet, "/v1/generation?id="+fixedExecStr, callerOrg)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	data := dataObject(t, rec.Body.Bytes())
	require.Equal(t, fixedExecStr, data["id"])
	require.Equal(t, "final", data["billing_status"])
	require.Equal(t, "CAPTURE", data["resolution"])
	require.Equal(t, json.Number("0.001234567891"), data["total_cost"],
		"total_cost is the customer charge, rendered with its exact digits")
	require.Equal(t, json.Number("0.002"), data["rated_cost"],
		"the rated figure travels under its own name; on a capped capture it is larger")
	require.Equal(t, json.Number("0.5"), data["authorized_amount"])
	require.Equal(t, json.Number("100"), data["native_tokens_prompt"])
	require.Equal(t, json.Number("50"), data["native_tokens_completion"])
	require.Equal(t, "openai", data["provider_name"])
	require.Equal(t, "openai-fallback", data["serving_provider"],
		"after a fallback the serving provider is not the one admission started with")
	require.Equal(t, "vendor/model-upstream", data["upstream_model"])
	require.Equal(t, json.Number("1500"), data["latency_ms"])
	require.Equal(t, true, data["streamed"])

	require.Equal(t, callerSubj, repo.gotScope.BillingSubjectID)
	require.Equal(t, uint(callerOrg), repo.gotScope.OrganizationID)
	require.Equal(t, uuid.MustParse(fixedExecStr), repo.gotExecution)
}

func TestAForeignGenerationIs404NotFound(t *testing.T) {
	repo := &fakeRepo{gen: nil}
	h := NewHandler(repo)

	rec := call(t, h, http.MethodGet, "/v1/generation?id="+fixedExecStr, foreignOrg)
	require.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())
	require.NotContains(t, rec.Body.String(), "forbid",
		"a 403 would confirm the execution id exists")

	require.Equal(t, 1, repo.calls)
	require.Equal(t, uint(foreignOrg), repo.gotScope.OrganizationID,
		"the caller's own scope is what was queried, never the row's")
}

func TestAMalformedIDIsRejectedBeforeAnyQuery(t *testing.T) {
	repo := &fakeRepo{gen: settledGeneration(t)}
	h := NewHandler(repo)

	for _, bad := range []string{"", "not-a-uuid", "1234"} {
		rec := call(t, h, http.MethodGet, "/v1/generation?id="+bad, callerOrg)
		require.Equal(t, http.StatusBadRequest, rec.Code, "id=%q body=%s", bad, rec.Body.String())
	}
	require.Zero(t, repo.calls, "a malformed id must not reach the database")
}

func TestAPrincipalWithNoOrganizationIsRefused(t *testing.T) {
	repo := &fakeRepo{gen: settledGeneration(t)}
	h := NewHandler(repo)

	rec := call(t, h, http.MethodGet, "/v1/generation?id="+fixedExecStr, 0)
	require.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
	require.Zero(t, repo.calls)
}

func TestTheReadableSubjectIsTheSignedClaimNeverTheNumericOrg(t *testing.T) {
	for name, tc := range map[string]struct {
		claim       string
		wantSubject string
	}{
		"a signed claim is the readable subject": {callerSubj, callerSubj},
		"no claim leaves the subject half empty": {"", ""},
		"a whitespace claim is no claim":         {"   ", ""},
	} {
		t.Run(name, func(t *testing.T) {
			repo := &fakeRepo{gen: settledGeneration(t)}
			h := NewHandler(repo)

			rec := callAs(t, h, http.MethodGet,
				"/v1/generation?id="+fixedExecStr, callerOrg, tc.claim)
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

			require.Equal(t, tc.wantSubject, repo.gotScope.BillingSubjectID,
				"the payer claim decides which subject's charges are readable; the numeric "+
					"organization id must never be translated into one here")
			require.NotEqual(t, wrongSubj, repo.gotScope.BillingSubjectID,
				"the org-id -> subject resolver answered, and its answer reached the query")
			require.Equal(t, uint(callerOrg), repo.gotScope.OrganizationID,
				"the numeric id stays as the tenancy filter for the UNBILLED half")
		})
	}
}

func TestWithNoPayerClaimNoBilledGenerationIsReadable(t *testing.T) {
	scope := billinggeneration.Scope{OrganizationID: callerOrg}
	require.True(t, scope.Valid(),
		"a numeric org still owns the unbilled half; the read is not refused outright")
	require.Empty(t, scope.BillingSubjectID,
		"and no attempt row — which is where every charge lives — can match it")

	repo := &fakeRepo{list: []billinggeneration.Generation{*settledGeneration(t)}}
	h := NewHandler(repo)

	rec := callAs(t, h, http.MethodGet,
		"/v1/generations?client_request_id=retry-loop-7", callerOrg, "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Empty(t, repo.gotScope.BillingSubjectID,
		"the correlation search reads billing_attempts, so an unbound caller must reach it "+
			"with no subject rather than with the org's translated one")
}

func TestListByClientRequestIDAlwaysAnswersAList(t *testing.T) {
	one := settledGeneration(t)
	crid := "retry-loop-7"
	one.ClientRequestID = &crid
	repo := &fakeRepo{list: []billinggeneration.Generation{*one}}
	h := NewHandler(repo)

	rec := call(t, h, http.MethodGet, "/v1/generations?client_request_id=retry-loop-7", callerOrg)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	var out struct {
		Data    []map[string]any `json:"data"`
		HasMore bool             `json:"has_more"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
	require.Len(t, out.Data, 1, "one match is still a LIST: the value is not unique (A0 EX-5)")
	require.Equal(t, "retry-loop-7", out.Data[0]["client_request_id"])
	require.False(t, out.HasMore)

	require.Equal(t, "retry-loop-7", repo.gotClientID)
	require.Equal(t, callerSubj, repo.gotScope.BillingSubjectID)
	require.Equal(t, billinggeneration.DefaultListLimit, repo.gotLimit)
}

func TestAnEmptySearchIs200WithAnEmptyArray(t *testing.T) {
	repo := &fakeRepo{list: nil}
	h := NewHandler(repo)

	rec := call(t, h, http.MethodGet, "/v1/generations?client_request_id=nothing", callerOrg)
	require.Equal(t, http.StatusOK, rec.Code)
	require.JSONEq(t, `{"data":[],"has_more":false}`, rec.Body.String())
}

func TestTheSearchRequiresItsValue(t *testing.T) {
	repo := &fakeRepo{}
	h := NewHandler(repo)

	rec := call(t, h, http.MethodGet, "/v1/generations", callerOrg)
	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.Zero(t, repo.calls)
}

func TestTheLimitIsClampedRatherThanRefused(t *testing.T) {
	repo := &fakeRepo{}
	h := NewHandler(repo)

	rec := call(t, h, http.MethodGet, "/v1/generations?client_request_id=x&limit=100000", callerOrg)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, billinggeneration.MaxListLimit, repo.gotLimit,
		"a page-size preference must not become an error the caller cannot act on")

	rec = call(t, h, http.MethodGet, "/v1/generations?client_request_id=x&limit=-1", callerOrg)
	require.Equal(t, http.StatusBadRequest, rec.Code, "a negative page is a client mistake")
}

func TestHasMoreIsSetWhenThePageFills(t *testing.T) {
	gens := make([]billinggeneration.Generation, 2)
	for i := range gens {
		gens[i] = *settledGeneration(t)
	}
	repo := &fakeRepo{list: gens}
	h := NewHandler(repo)

	rec := call(t, h, http.MethodGet, "/v1/generations?client_request_id=x&limit=2", callerOrg)
	require.Equal(t, http.StatusOK, rec.Code)
	var out struct {
		HasMore bool `json:"has_more"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
	require.True(t, out.HasMore)
}

func TestAPendingGenerationPublishesNoCharge(t *testing.T) {
	gen := settledGeneration(t)
	gen.Status = billinggeneration.StatusPending
	gen.Resolution = ""
	gen.AttemptState = "PROVIDER_ACCEPTED"
	gen.Money.CustomerCharge = nil
	gen.Money.RatedActual = nil
	gen.SettledAt = nil
	gen.LatencyMs = nil

	h := NewHandler(&fakeRepo{gen: gen})
	rec := call(t, h, http.MethodGet, "/v1/generation?id="+fixedExecStr, callerOrg)
	require.Equal(t, http.StatusOK, rec.Code)

	data := dataObject(t, rec.Body.Bytes())
	require.Equal(t, "pending", data["billing_status"])
	require.NotContains(t, data, "total_cost")
	require.NotContains(t, data, "rated_cost")
	require.NotContains(t, data, "resolution")
	require.NotContains(t, data, "latency_ms")
	require.Equal(t, json.Number("0.5"), data["authorized_amount"])
}

func TestAnUnmeteredGenerationOmitsTheTokenCounts(t *testing.T) {
	gen := settledGeneration(t)
	gen.Usage = nil

	h := NewHandler(&fakeRepo{gen: gen})
	rec := call(t, h, http.MethodGet, "/v1/generation?id="+fixedExecStr, callerOrg)
	require.Equal(t, http.StatusOK, rec.Code)

	data := dataObject(t, rec.Body.Bytes())
	require.NotContains(t, data, "native_tokens_prompt")
	require.NotContains(t, data, "native_tokens_total")
}

func TestARepositoryFailureIsNotA404(t *testing.T) {
	h := NewHandler(&fakeRepo{err: errors.New("boom")})
	rec := call(t, h, http.MethodGet, "/v1/generation?id="+fixedExecStr, callerOrg)
	require.NotEqual(t, http.StatusNotFound, rec.Code,
		"an unreadable database must not be reported as an absent generation")
	require.GreaterOrEqual(t, rec.Code, 500)
}

func dataObject(t *testing.T, body []byte) map[string]any {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(string(body)))
	dec.UseNumber()
	var out struct {
		Data map[string]any `json:"data"`
	}
	require.NoError(t, dec.Decode(&out))
	require.NotNil(t, out.Data, "body: %s", string(body))
	return out.Data
}
