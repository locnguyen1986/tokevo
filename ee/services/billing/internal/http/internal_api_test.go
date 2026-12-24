package httpapi

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"tokevo/billing/internal/domain/billing"
	"tokevo/billing/internal/domain/money"
	"tokevo/contract"
	pkgdelegation "tokevo/contract/authz/delegation"
	"tokevo/contract/billingcontract"
)

type fakeStore struct {
	wallet     billing.Wallet
	walletErr  error
	provisions int

	statusSnapshot billing.SubjectStatusSnapshot
	statusErr      error
	statusReads    int
	statusSubject  string

	authorizeCmd billing.AuthorizeCommand
	resolveCmd   billing.ResolveCommand
	cancelCmd    billing.CancelCommand
	evidenceCmd  billing.LateEvidenceCommand

	result   billing.OperationResult
	evidence billing.LateEvidenceCommandResult

	alias           string
	aliasResolution billing.AliasResolution

	lifecycleEvents   []billing.LifecycleEvent
	lifecycleDecision billing.LifecycleDecision
	lifecycleErr      error
}

func (f *fakeStore) ProvisionWallet(context.Context, string) (billing.Wallet, bool, error) {
	f.provisions++
	return f.wallet, true, nil
}
func (f *fakeStore) ReadWallet(context.Context, string) (billing.Wallet, error) {
	return f.wallet, f.walletErr
}
func (f *fakeStore) ReadAuthorization(context.Context, string) (*billing.Authorization, error) {
	return nil, nil
}
func (f *fakeStore) ReadSubjectStatus(_ context.Context, subjectID string) (billing.SubjectStatusSnapshot, error) {
	f.statusReads++
	f.statusSubject = subjectID
	return f.statusSnapshot, f.statusErr
}
func (f *fakeStore) CreateGrant(context.Context, billing.CreateGrantCommand) (billing.Grant, error) {
	return billing.Grant{}, nil
}
func (f *fakeStore) ExpireGrant(context.Context, billing.ExpireGrantCommand) (billing.EffectResult, error) {
	return billing.EffectResult{}, nil
}
func (f *fakeStore) ListGrants(context.Context, string) ([]billing.Grant, error) { return nil, nil }
func (f *fakeStore) Authorize(_ context.Context, cmd billing.AuthorizeCommand) (billing.OperationResult, error) {
	f.authorizeCmd = cmd
	return f.result, nil
}
func (f *fakeStore) Resolve(_ context.Context, cmd billing.ResolveCommand) (billing.OperationResult, error) {
	f.resolveCmd = cmd
	return f.result, nil
}
func (f *fakeStore) Cancel(_ context.Context, cmd billing.CancelCommand) (billing.OperationResult, error) {
	f.cancelCmd = cmd
	return f.result, nil
}
func (f *fakeStore) Strand(context.Context, billing.StrandCommand) (billing.OperationResult, error) {
	return f.result, nil
}
func (f *fakeStore) ApplyReversal(context.Context, billing.ReversalCommand) (billing.ReversalResult, error) {
	return billing.ReversalResult{}, nil
}
func (f *fakeStore) ApplyLateEvidence(_ context.Context, cmd billing.LateEvidenceCommand) (billing.LateEvidenceCommandResult, error) {
	f.evidenceCmd = cmd
	return f.evidence, nil
}
func (f *fakeStore) ApplyLifecycleEvent(_ context.Context, ev billing.LifecycleEvent) (billing.LifecycleDecision, error) {
	f.lifecycleEvents = append(f.lifecycleEvents, ev)
	if f.lifecycleErr != nil {
		return billing.LifecycleDecision{}, f.lifecycleErr
	}
	if f.lifecycleDecision.Outcome != "" {
		return f.lifecycleDecision, nil
	}
	return billing.LifecycleDecision{Outcome: billing.LifecycleApplied}, nil
}
func (f *fakeStore) SetFreeze(context.Context, billing.FreezeCommand) (billing.Wallet, error) {
	return f.wallet, nil
}
func (f *fakeStore) ResolveAlias(context.Context, billing.AliasKind, string) (string, billing.AliasResolution, error) {
	return f.alias, f.aliasResolution, nil
}
func (f *fakeStore) RecordAlias(context.Context, billing.RecordAliasCommand) error { return nil }
func (f *fakeStore) CheckWalletInvariants(context.Context, string) ([]billing.InvariantFailure, error) {
	return nil, nil
}

const testServiceToken = "b2-internal-token-with-enough-entropy-0001"

type env struct {
	router *gin.Engine
	priv   ed25519.PrivateKey
}

func newEnv(t *testing.T, store billing.Store, opts ...func(*Config)) env {
	t.Helper()
	gin.SetMode(gin.TestMode)
	t.Setenv("TOKEVO_DELEGATION_PERMISSIVE_REVOCATION", "1")
	jwksURL, priv := jwksFixture(t)
	cfg := Config{
		DelegationJWKSURL:     jwksURL,
		DelegationAudience:    contract.AudienceBilling,
		InternalServiceTokens: testServiceToken,
		Retention:             billing.DefaultRetentionPolicy(),
		Status:                billing.DefaultStatusPolicy(),
	}
	for _, o := range opts {
		o(&cfg)
	}
	router, err := NewRouter(context.Background(), cfg, store)
	if err != nil {
		t.Fatalf("NewRouter: %v", err)
	}
	return env{router: router, priv: priv}
}

func (e env) call(t *testing.T, method, path, bearer, body string) *httptest.ResponseRecorder {
	t.Helper()
	rr := httptest.NewRecorder()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	e.router.ServeHTTP(rr, req)
	return rr
}

func (e env) gatewayToken(t *testing.T, subjectID string, orgID int64) string {
	t.Helper()
	now := time.Now()
	claims := jwt.MapClaims{
		"iss":                           pkgdelegation.Issuer,
		"sub":                           "42",
		"aud":                           []string{contract.AudienceBilling},
		"exp":                           now.Add(60 * time.Second).Unix(),
		"iat":                           now.Unix(),
		"nbf":                           now.Unix(),
		"jti":                           uuid.NewString(),
		"tokevo.principal.type":         string(pkgdelegation.PrincipalUser),
		"tokevo.delegation.purpose":     contract.PurposeBillingAccess,
		"tokevo.delegation.permissions": []string{"org.billing.view"},
		"tokevo.snapshot.version":       1,
		"tokevo.request_id":             "req-1",
	}
	if subjectID != "" {
		claims["tokevo.billing.subject_id"] = subjectID
	}
	if orgID != 0 {
		claims["tokevo.principal.organization_id"] = orgID
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodEdDSA, claims)
	tok.Header["kid"] = testKeyID
	signed, err := tok.SignedString(e.priv)
	if err != nil {
		t.Fatal(err)
	}
	return signed
}

func TestInternalSurfaceRequiresItsOwnToken(t *testing.T) {
	store := &fakeStore{result: billing.OperationResult{
		ChargeEventID: "ce-1", State: billingcontract.AuthorizationActive,
		Code: billingcontract.CodeAuthorized, HTTPStatus: 200,
	}}
	e := newEnv(t, store)
	body := `{"charge_event_id":"ce-1","billing_subject_id":"org_0000000000000001",
		"max_amount":"1.500000000000","currency":"USD","pricing_version":"pv-1",
		"operation_epoch":"2026-08-23T12:00:00Z"}`

	if rr := e.call(t, http.MethodPost, "/internal/v1/authorizations", "", body); rr.Code != http.StatusUnauthorized {
		t.Fatalf("no token = %d, want 401", rr.Code)
	}
	if rr := e.call(t, http.MethodPost, "/internal/v1/authorizations", "wrong-but-long-enough-token-0000000000", body); rr.Code != http.StatusUnauthorized {
		t.Fatalf("wrong token = %d, want 401", rr.Code)
	}
	rr := e.call(t, http.MethodPost, "/internal/v1/authorizations", testServiceToken, body)
	if rr.Code != http.StatusOK {
		t.Fatalf("correct token = %d, want 200 (body=%s)", rr.Code, rr.Body.String())
	}
	if store.authorizeCmd.MaxAmount != money.MustParse("1.5") {
		t.Fatalf("max_amount reached the store as %s", store.authorizeCmd.MaxAmount)
	}
}

func TestInternalSurfaceIsNotRegisteredWithoutAToken(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("TOKEVO_DELEGATION_PERMISSIVE_REVOCATION", "1")
	jwksURL, priv := jwksFixture(t)
	router, err := NewRouter(context.Background(), Config{
		DelegationJWKSURL:  jwksURL,
		DelegationAudience: contract.AudienceBilling,
		Retention:          billing.DefaultRetentionPolicy(),
	}, &fakeStore{})
	if err != nil {
		t.Fatal(err)
	}
	e := env{router: router, priv: priv}
	rr := e.call(t, http.MethodPost, "/internal/v1/authorizations", testServiceToken, `{}`)
	if rr.Code != http.StatusNotFound {
		t.Fatalf("unconfigured internal surface = %d, want 404 (the route must not exist)", rr.Code)
	}
}

func TestShortServiceTokenRefusesToBoot(t *testing.T) {
	if _, err := ParseServiceTokens("short"); err == nil {
		t.Fatal("a short service token must be rejected")
	}
	tokens, err := ParseServiceTokens(" " + testServiceToken + " , " + testServiceToken + "-b ")
	if err != nil {
		t.Fatalf("two rotation tokens must parse: %v", err)
	}
	if len(tokens) != 2 {
		t.Fatalf("got %d tokens, want 2 (rotation needs both the old and the new secret live)", len(tokens))
	}
	if empty, err := ParseServiceTokens(""); err != nil || len(empty) != 0 {
		t.Fatalf("an empty configuration must yield no tokens, got %d / %v", len(empty), err)
	}
}

func TestRefusalCarriesTheProtocolCodeAndState(t *testing.T) {
	store := &fakeStore{result: billing.OperationResult{
		ChargeEventID: "ce-1",
		State:         billingcontract.AuthorizationCancelled,
		Code:          billingcontract.CodeAuthorizationCancelled,
		HTTPStatus:    409,
		Alert:         billingcontract.AlertWarn,
		Problem:       "AZ-8",
		Obligations:   billing.Obligations{TripOverageBreaker: true},
	}}
	e := newEnv(t, store)
	body := `{"charge_event_id":"ce-1","billing_subject_id":"org_0000000000000001",
		"max_amount":"1","currency":"USD","pricing_version":"pv-1",
		"operation_epoch":"2026-08-23T12:00:00Z"}`
	rr := e.call(t, http.MethodPost, "/internal/v1/authorizations", testServiceToken, body)
	if rr.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409", rr.Code)
	}
	var out struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
		State       string `json:"state"`
		Obligations struct {
			TripOverageBreaker bool `json:"trip_overage_breaker"`
		} `json:"obligations"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil {
		t.Fatalf("unmarshal: %v (body=%s)", err, rr.Body.String())
	}
	if out.Error.Code != billingcontract.CodeAuthorizationCancelled {
		t.Errorf("code = %q", out.Error.Code)
	}
	if out.State != string(billingcontract.AuthorizationCancelled) {
		t.Errorf("state = %q, want the ACTUAL stored state", out.State)
	}
	if !out.Obligations.TripOverageBreaker {
		t.Error("a refusal must still carry its obligations")
	}
}

func TestResolveRejectsAnAbsentAmount(t *testing.T) {
	e := newEnv(t, &fakeStore{})
	body := `{"resolution":"RELEASE","execution_id":"ex-1","currency":"USD",
		"pricing_version":"pv-1","settlement_policy_version":"sp-1",
		"release_reason":"no_contact","evidence_kind":"absent",
		"rated_actual":"0","authorized_amount":"1","loss_kind":"EXPOSURE_ONLY",
		"loss_amount":"0","loss_estimate":"0","exposure_bound":"1",
		"fence_token":1,"operation_epoch":"2026-08-23T12:00:00Z",
		"occurred_at":"2026-08-23T12:00:00Z"}`
	rr := e.call(t, http.MethodPost, "/internal/v1/authorizations/ce-1/resolve", testServiceToken, body)
	if rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("a missing customer_charge = %d, want 422 (body=%s)", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), "customer_charge") {
		t.Fatalf("the refusal must name the field: %s", rr.Body.String())
	}
}

func TestResolveRejectsAnOverPreciseAmount(t *testing.T) {
	e := newEnv(t, &fakeStore{})
	body := `{"resolution":"CAPTURE","execution_id":"ex-1","currency":"USD",
		"pricing_version":"pv-1","settlement_policy_version":"sp-1",
		"rated_actual":"0.0000000000001","customer_charge":"0","authorized_amount":"1",
		"loss_kind":"NONE","loss_amount":"0","loss_estimate":"0","exposure_bound":"0",
		"rated_actual_known":true,"fence_token":1,"operation_epoch":"2026-08-23T12:00:00Z",
		"occurred_at":"2026-08-23T12:00:00Z"}`
	rr := e.call(t, http.MethodPost, "/internal/v1/authorizations/ce-1/resolve", testServiceToken, body)
	if rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("an over-precise amount = %d, want 422 (body=%s)", rr.Code, rr.Body.String())
	}
}

func TestResolveRejectsAnUnknownResolutionKind(t *testing.T) {
	e := newEnv(t, &fakeStore{})
	body := `{"resolution":"MAYBE","execution_id":"ex-1","currency":"USD",
		"pricing_version":"pv-1","settlement_policy_version":"sp-1",
		"rated_actual":"0","customer_charge":"0","authorized_amount":"1",
		"loss_kind":"NONE","loss_amount":"0","loss_estimate":"0","exposure_bound":"0",
		"fence_token":1,"operation_epoch":"2026-08-23T12:00:00Z",
		"occurred_at":"2026-08-23T12:00:00Z"}`
	rr := e.call(t, http.MethodPost, "/internal/v1/authorizations/ce-1/resolve", testServiceToken, body)
	if rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("an unknown resolution = %d, want 422", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), billingcontract.CodeNoncanonicalPayload) {
		t.Fatalf("want noncanonical_payload: %s", rr.Body.String())
	}
}

func TestCancelRequiresNonContactProof(t *testing.T) {
	store := &fakeStore{result: billing.OperationResult{HTTPStatus: 200, Code: billingcontract.CodeCancelled}}
	e := newEnv(t, store)
	body := `{"cancel_reason":"coordinator_abort","operation_epoch":"2026-08-23T12:00:00Z"}`
	rr := e.call(t, http.MethodPost, "/internal/v1/authorizations/ce-1/cancel", testServiceToken, body)
	if rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("a cancel with no proof = %d, want 422 (body=%s)", rr.Code, rr.Body.String())
	}
}

func TestOperationEpochIsRequired(t *testing.T) {
	e := newEnv(t, &fakeStore{})
	body := `{"charge_event_id":"ce-1","billing_subject_id":"org_0000000000000001",
		"max_amount":"1","currency":"USD","pricing_version":"pv-1"}`
	rr := e.call(t, http.MethodPost, "/internal/v1/authorizations", testServiceToken, body)
	if rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("a missing operation_epoch = %d, want 422", rr.Code)
	}
}

func TestLateEvidenceCarriesOnlyTheAssertion(t *testing.T) {
	store := &fakeStore{evidence: billing.LateEvidenceCommandResult{
		Outcome: billing.CorrectionOutcome{HTTPStatus: 200, Code: billingcontract.CodeEvidenceApplied},
		Result: billing.CorrectionResult{
			CumulativeLoss:      money.MustParse("10"),
			CumulativeCredit:    money.MustParse("15"),
			EffectiveNetPayment: money.MustParse("45"),
			Obligations:         billing.Obligations{ReduceBookedLoss: money.MustParse("20")},
		},
	}}
	e := newEnv(t, store)
	body := `{"evidence_id":"ev-1","execution_id":"ex-1","revised_rated":"45",
		"loss_kind":"NONE","loss_amount":"0",
		"settled_rated":"80","booked_loss":"0"}`
	rr := e.call(t, http.MethodPost, "/internal/v1/charges/ce-1/late-evidence", testServiceToken, body)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d (body=%s)", rr.Code, rr.Body.String())
	}
	if store.evidenceCmd.Evidence.RevisedRated != money.MustParse("45") {
		t.Fatalf("revised_rated reached the store as %s", store.evidenceCmd.Evidence.RevisedRated)
	}
	var out struct {
		CumulativeLoss string `json:"cumulative_loss"`
		Obligations    struct {
			ReduceBookedLoss string `json:"reduce_booked_loss"`
		} `json:"obligations"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.CumulativeLoss != "10.000000000000" {
		t.Errorf("cumulative_loss = %q, want the canonical decimal form", out.CumulativeLoss)
	}
	if out.Obligations.ReduceBookedLoss != "20.000000000000" {
		t.Errorf("reduce_booked_loss = %q", out.Obligations.ReduceBookedLoss)
	}
}

func TestCreditsShapeIsTheParitySurface(t *testing.T) {
	store := &fakeStore{wallet: billing.Wallet{
		OrgPublicID:            "org_0000000000000001",
		ActivationState:        billing.ActivationEnforced,
		Version:                7,
		LedgerBalance:          money.MustParse("140"),
		GrantRemainingTotal:    money.MustParse("140"),
		ReservedAuthorizations: money.MustParse("60"),
		PurchasedPrincipal:     money.MustParse("140").String(),
		LifetimeSettledSpend:   money.MustParse("35").String(),
	}}
	e := newEnv(t, store)
	rr := e.call(t, http.MethodGet, "/v1/billing/credits", e.gatewayToken(t, "org_0000000000000001", 0), "")
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d (body=%s)", rr.Code, rr.Body.String())
	}
	var out map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{
		"ledger_balance", "available", "reserved", "outstanding_debt",
		"purchased_principal", "lifetime_settled_spend", "version", "as_of",
	} {
		if _, ok := out[field]; !ok {
			t.Errorf("the credits response omits %q", field)
		}
	}
	if out["available"] != "80.000000000000" {
		t.Errorf("available = %v, want 80 (140 - 60)", out["available"])
	}
	if out["ledger_balance"] != "140.000000000000" {
		t.Errorf("ledger_balance = %v, want 140: a hold writes no ledger effect", out["ledger_balance"])
	}
	if out["reserved"] != "60.000000000000" {
		t.Errorf("reserved = %v", out["reserved"])
	}
}

func TestCreditsRefusesAnUnboundPrincipal(t *testing.T) {
	store := &fakeStore{aliasResolution: billing.AliasUnknown}
	e := newEnv(t, store)
	rr := e.call(t, http.MethodGet, "/v1/billing/credits", e.gatewayToken(t, "", 0), "")
	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("an unbound principal = %d, want 503 (body=%s)", rr.Code, rr.Body.String())
	}
	if rr.Header().Get("Retry-After") == "" {
		t.Error("a 503 must carry Retry-After (AZ-30)")
	}
	if strings.Contains(rr.Body.String(), billing.CodeInsufficientCredit) {
		t.Error("a provisioning delay must never be reported as insufficient credit (AZ-31)")
	}
}

func TestCreditsNeverFallsBackToTheNumericOrgClaim(t *testing.T) {
	store := &fakeStore{
		alias:           "org_0000000000000001",
		aliasResolution: billing.AliasResolved,
		wallet:          billing.Wallet{OrgPublicID: "org_0000000000000001"},
	}
	e := newEnv(t, store)
	rr := e.call(t, http.MethodGet, "/v1/billing/credits", e.gatewayToken(t, "", 42), "")
	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("a numeric-only identity = %d, want 503 (body=%s)", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), billing.CodePrincipalProvisioning) {
		t.Fatalf("want principal_provisioning: %s", rr.Body.String())
	}
	if store.provisions != 0 {
		t.Error("an unbound principal must NOT provision a wallet")
	}
}

func TestPingSurvives(t *testing.T) {
	e := newEnv(t, &fakeStore{})
	rr := e.call(t, http.MethodGet, "/v1/billing/ping", e.gatewayToken(t, "org_0000000000000001", 0), "")
	if rr.Code != http.StatusOK {
		t.Fatalf("/v1/billing/ping = %d, want 200 (body=%s)", rr.Code, rr.Body.String())
	}
}

func TestSubjectClaimIsPreferredOverTheNumericOrg(t *testing.T) {
	store := &fakeStore{
		wallet:          billing.Wallet{OrgPublicID: "org_00000000000000ff"},
		alias:           "org_0000000000000099",
		aliasResolution: billing.AliasResolved,
	}
	e := newEnv(t, store)
	rr := e.call(t, http.MethodGet, "/v1/billing/credits",
		e.gatewayToken(t, "org_00000000000000ff", 42), "")
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d (body=%s)", rr.Code, rr.Body.String())
	}
}

func TestMalformedSubjectClaimIsRefused(t *testing.T) {
	e := newEnv(t, &fakeStore{})
	rr := e.call(t, http.MethodGet, "/v1/billing/credits", e.gatewayToken(t, "not-an-org", 0), "")
	if rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("a malformed subject claim = %d, want 422 (body=%s)", rr.Code, rr.Body.String())
	}
}
