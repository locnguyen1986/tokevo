package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"

	"tokevo/billing/internal/domain/billing"
	"tokevo/billing/internal/domain/money"
	billingdatabase "tokevo/billing/internal/infrastructure/database"
	"tokevo/billing/internal/infrastructure/ledger"
	"tokevo/contract/billingcontract"
)

const statusTestDBEnv = "TOKEVO_BILLING_TEST_DB_DSN"

var canonicalAmount = regexp.MustCompile(`^-?[0-9]+\.[0-9]{12}$`)

var peerActivationModes = map[string]bool{
	"DISABLED": true, "SHADOW": true, "ENFORCING": true,
	"ENFORCED": true, "PAUSED_CLOSED": true,
}

const (
	peerClockSkew    = time.Minute
	peerLeaseCeiling = 30 * time.Second
)

type statusHarness struct {
	store  *ledger.Store
	router *gin.Engine
	now    time.Time
	policy billing.StatusPolicy
}

func newStatusHarness(t *testing.T) *statusHarness {
	t.Helper()
	dsn := os.Getenv(statusTestDBEnv)
	if dsn == "" {
		t.Skip(statusTestDBEnv + " not set; skipping DB-backed status test")
	}
	raw := make([]byte, 6)
	if _, err := rand.Read(raw); err != nil {
		t.Fatal(err)
	}
	schema := "billing_st_" + hex.EncodeToString(raw)
	ctx := context.Background()
	if err := billingdatabase.RunMigrations(ctx, billingdatabase.Config{DSN: dsn, Schema: schema}); err != nil {
		t.Fatalf("migrate into %s: %v", schema, err)
	}

	h := &statusHarness{
		now:    time.Now().UTC().Truncate(time.Second),
		policy: billing.DefaultStatusPolicy(),
	}
	store, err := ledger.Open(ctx, ledger.Config{
		DSN:       dsn,
		Schema:    schema,
		Retention: billing.DefaultRetentionPolicy(),
		MaxConns:  8,
		Now:       func() time.Time { return h.now },
	})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	h.store = store
	t.Cleanup(func() {
		store.Close()
		pool, perr := pgxpool.New(context.Background(), dsn)
		if perr != nil {
			t.Logf("cleanup pool: %v", perr)
			return
		}
		defer pool.Close()
		if _, derr := pool.Exec(context.Background(),
			fmt.Sprintf(`DROP SCHEMA IF EXISTS %q CASCADE`, schema)); derr != nil {
			t.Logf("cleanup: drop schema %s: %v", schema, derr)
		}
	})

	gin.SetMode(gin.TestMode)
	router, err := NewRouter(ctx, Config{
		InternalServiceTokens: testServiceToken,
		Retention:             billing.DefaultRetentionPolicy(),
		Status:                h.policy,
	}, store)
	if err != nil {
		t.Fatalf("NewRouter: %v", err)
	}
	h.router = router
	return h
}

func (h *statusHarness) subject(t *testing.T, n int) string {
	t.Helper()
	id := fmt.Sprintf("org_%016x", n)
	if _, _, err := h.store.ProvisionWallet(context.Background(), id); err != nil {
		t.Fatalf("provision %s: %v", id, err)
	}
	return id
}

func (h *statusHarness) deposit(t *testing.T, subject, depositID, principal string) {
	t.Helper()
	if _, err := h.store.CreditDeposit(context.Background(), ledger.CreditDepositCommand{
		SubjectID: subject,
		DepositID: depositID,
		Principal: money.MustParse(principal),
		Now:       h.now,
	}); err != nil {
		t.Fatalf("credit deposit: %v", err)
	}
}

type statusBody struct {
	BillingSubjectID string `json:"billing_subject_id"`
	Activation       struct {
		Mode       string     `json:"mode"`
		Epoch      int64      `json:"epoch"`
		ValidUntil *time.Time `json:"valid_until"`
	} `json:"activation"`
	Status *struct {
		LeaseID          string     `json:"lease_id"`
		BillingSubjectID string     `json:"billing_subject_id"`
		Status           string     `json:"status"`
		FreezeEpoch      int64      `json:"freeze_epoch"`
		IssuedAt         *time.Time `json:"issued_at"`
		NotAfter         *time.Time `json:"not_after"`
	} `json:"status"`
	Credits struct {
		LedgerBalance   string `json:"ledger_balance"`
		Available       string `json:"available"`
		Reserved        string `json:"reserved"`
		OutstandingDebt string `json:"outstanding_debt"`
	} `json:"credits"`
}

func (h *statusHarness) get(t *testing.T, subject, bearer string) (int, statusBody, string) {
	t.Helper()
	e := env{router: h.router}
	rr := e.call(t, http.MethodGet, "/internal/v1/subjects/"+subject+"/status", bearer, "")
	var body statusBody
	if rr.Code == http.StatusOK {
		if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode status body: %v (%s)", err, rr.Body.String())
		}
	}
	return rr.Code, body, rr.Body.String()
}

func TestSubjectStatusAnswersTheContractShape(t *testing.T) {
	h := newStatusHarness(t)
	subject := h.subject(t, 0x5801)
	h.deposit(t, subject, "dep-shape", "12.5")

	code, body, raw := h.get(t, subject, testServiceToken)
	if code != http.StatusOK {
		t.Fatalf("status = %d (%s)", code, raw)
	}

	if body.BillingSubjectID != subject {
		t.Fatalf("billing_subject_id = %q, want %q", body.BillingSubjectID, subject)
	}

	if !peerActivationModes[body.Activation.Mode] {
		t.Fatalf("activation.mode = %q, which core's decoder does not accept; it fails such a "+
			"read closed rather than defaulting to DISABLED", body.Activation.Mode)
	}
	if body.Activation.ValidUntil == nil {
		t.Fatal("activation.valid_until is absent; core refuses the read rather than inventing one")
	}
	if !body.Activation.ValidUntil.After(h.now) {
		t.Fatalf("activation.valid_until %s has already passed", body.Activation.ValidUntil)
	}
	if got := body.Activation.ValidUntil.Sub(h.now); got <= peerClockSkew {
		t.Fatalf("activation.valid_until is only %s ahead; core's clock-skew allowance is %s and "+
			"it REFUSES an entry that arrives inside it", got, peerClockSkew)
	}

	if body.Status == nil {
		t.Fatal("no status lease for an ACTIVE, unfrozen, solvent subject: every free-model " +
			"request would be refused 503 (AT-5)")
	}
	if body.Status.LeaseID == "" {
		t.Fatal("the lease carries no lease_id; core keys the lease's PRESENCE on it, so an " +
			"empty one is an absent lease with extra bytes")
	}
	if body.Status.BillingSubjectID != subject {
		t.Fatalf("status.billing_subject_id = %q, want %q; AZ-32 fixes the lease shape as "+
			"{lease_id, billing_subject_id, status, freeze_epoch, issued_at, not_after} and the "+
			"lease outlives the response it arrived in",
			body.Status.BillingSubjectID, subject)
	}
	if body.Status.Status != string(billingcontract.SubjectStatusOK) {
		t.Fatalf("status.status = %q, want OK", body.Status.Status)
	}
	if body.Status.IssuedAt == nil || body.Status.NotAfter == nil {
		t.Fatal("a lease with no issued_at/not_after has no expiry to be bounded by")
	}
	if body.Status.NotAfter.After(*body.Activation.ValidUntil) {
		t.Fatalf("the lease (not_after %s) outlives its activation entry (valid_until %s)",
			body.Status.NotAfter, body.Activation.ValidUntil)
	}
	span := body.Status.NotAfter.Sub(*body.Status.IssuedAt)
	if span > peerLeaseCeiling {
		t.Fatalf("the lease spans %s; core's AZ-35 ceiling is %s", span, peerLeaseCeiling)
	}
	refreshAt := body.Activation.ValidUntil.Add(-peerClockSkew)
	if body.Status.NotAfter.Before(refreshAt) {
		t.Fatalf("the lease expires at %s but core keeps the entry until %s; free-model requests "+
			"would be refused for the %s in between",
			body.Status.NotAfter, refreshAt, refreshAt.Sub(*body.Status.NotAfter))
	}
	if body.Status.IssuedAt.After(h.now.Add(time.Second)) {
		t.Fatalf("the lease claims issued_at %s, which is later than the read began (%s)",
			body.Status.IssuedAt, h.now)
	}

	for name, amount := range map[string]string{
		"ledger_balance":   body.Credits.LedgerBalance,
		"available":        body.Credits.Available,
		"reserved":         body.Credits.Reserved,
		"outstanding_debt": body.Credits.OutstandingDebt,
	} {
		if !canonicalAmount.MatchString(amount) {
			t.Fatalf("credits.%s = %q, want a decimal STRING at the canonical 12-digit scale",
				name, amount)
		}
	}
	if body.Credits.Available != "12.500000000000" {
		t.Fatalf("credits.available = %q", body.Credits.Available)
	}
}

func TestSubjectStatusIsNeverCached(t *testing.T) {
	h := newStatusHarness(t)
	subject := h.subject(t, 0x5802)
	e := env{router: h.router}
	rr := e.call(t, http.MethodGet, "/internal/v1/subjects/"+subject+"/status", testServiceToken, "")
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d (%s)", rr.Code, rr.Body.String())
	}
	if rr.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", rr.Header().Get("Cache-Control"))
	}
}

func TestSubjectStatusIsBehindTheServiceToken(t *testing.T) {
	h := newStatusHarness(t)
	subject := h.subject(t, 0x5803)
	for _, bearer := range []string{"", "wrong-but-long-enough-token-0000000000"} {
		code, _, _ := h.get(t, subject, bearer)
		if code != http.StatusUnauthorized {
			t.Fatalf("bearer %q = %d, want 401", bearer, code)
		}
	}
}

func TestSubjectStatusRefusesAnUnprovisionedSubjectWith503(t *testing.T) {
	h := newStatusHarness(t)
	e := env{router: h.router}
	rr := e.call(t, http.MethodGet,
		"/internal/v1/subjects/org_00000000deadbeef/status", testServiceToken, "")
	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503 (%s)", rr.Code, rr.Body.String())
	}
	if rr.Header().Get("Retry-After") == "" {
		t.Error("a 503 must carry Retry-After (AZ-30)")
	}
	var out errorEnvelope
	if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Error.Code != billing.CodeBillingUnavailable {
		t.Fatalf("code = %q, want %q", out.Error.Code, billing.CodeBillingUnavailable)
	}
}

func TestSubjectStatusRefusesAMalformedSubject(t *testing.T) {
	h := newStatusHarness(t)
	e := env{router: h.router}
	rr := e.call(t, http.MethodGet,
		"/internal/v1/subjects/not-an-org/status", testServiceToken, "")
	if rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422 (%s)", rr.Code, rr.Body.String())
	}
}

func TestSubjectStatusReportsFreezeAndDebtWithTheirEpoch(t *testing.T) {
	h := newStatusHarness(t)
	ctx := context.Background()
	subject := h.subject(t, 0x5804)
	h.deposit(t, subject, "dep-freeze", "10")

	_, ok, _ := h.get(t, subject, testServiceToken)
	baseEpoch := ok.Status.FreezeEpoch

	if _, err := h.store.SetFreeze(ctx, billing.FreezeCommand{
		SubjectID: subject, Freeze: true, Reason: "status test", Actor: "test", Now: h.now,
	}); err != nil {
		t.Fatal(err)
	}
	_, frozen, raw := h.get(t, subject, testServiceToken)
	if frozen.Status == nil || frozen.Status.Status != string(billingcontract.SubjectStatusFrozen) {
		t.Fatalf("a frozen wallet must lease a FROZEN status so core answers the freeze response "+
			"rather than a retryable 503: %s", raw)
	}
	if frozen.Status.FreezeEpoch <= baseEpoch {
		t.Fatalf("freeze_epoch %d did not advance past %d; AZ-34's bump is what invalidates "+
			"every outstanding lease without reaching its holder",
			frozen.Status.FreezeEpoch, baseEpoch)
	}

	if _, err := h.store.SetFreeze(ctx, billing.FreezeCommand{
		SubjectID: subject, Freeze: false, Reason: "status test", Actor: "test", Now: h.now,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.store.ApplyReversal(ctx, billing.ReversalCommand{
		SubjectID:  subject,
		DisputeID:  "ext-refund-status",
		DepositID:  "dep-freeze",
		Amount:     money.MustParse("25"),
		IncurredAt: h.now,
		Origin:     billing.ReversalOriginExternalRefund,
		Now:        h.now,
	}); err != nil {
		t.Fatal(err)
	}
	_, indebt, raw := h.get(t, subject, testServiceToken)
	if indebt.Status == nil || indebt.Status.Status != string(billingcontract.SubjectStatusInDebt) {
		t.Fatalf("a wallet in debt must lease IN_DEBT so the free refusal is the 402 the plan "+
			"§4.7 debt row requires: %s", raw)
	}
	if indebt.Status.FreezeEpoch <= frozen.Status.FreezeEpoch {
		t.Fatalf("freeze_epoch %d did not advance past %d across the debt crossing",
			indebt.Status.FreezeEpoch, frozen.Status.FreezeEpoch)
	}
	if indebt.Credits.OutstandingDebt == "0.000000000000" {
		t.Fatal("the balance projection reports no debt for a wallet that owes money")
	}
}

func TestAuthorizationResponseCarriesItsCurrency(t *testing.T) {
	h := newStatusHarness(t)
	subject := h.subject(t, 0x5805)
	h.deposit(t, subject, "dep-wire-currency", "50")

	body := fmt.Sprintf(`{"charge_event_id":"ce-wire-1","billing_subject_id":%q,
		"max_amount":"3.000000000000","currency":"USD","pricing_version":"pv-1",
		"operation_epoch":%q}`, subject, h.now.Format(time.RFC3339Nano))

	e := env{router: h.router}
	for _, pass := range []string{"issue", "replay"} {
		rr := e.call(t, http.MethodPost, "/internal/v1/authorizations", testServiceToken, body)
		if rr.Code != http.StatusOK {
			t.Fatalf("%s: status = %d (%s)", pass, rr.Code, rr.Body.String())
		}
		var out struct {
			Currency string `json:"currency"`
			Reserved string `json:"reserved"`
			State    string `json:"state"`
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil {
			t.Fatalf("%s: %v", pass, err)
		}
		if out.Currency != "USD" {
			t.Fatalf("%s: currency = %q; core refuses a ceiling it cannot denominate", pass, out.Currency)
		}
		if out.Reserved != "3.000000000000" {
			t.Fatalf("%s: reserved = %q, want the full ceiling at the canonical scale", pass, out.Reserved)
		}
		if out.State != string(billingcontract.AuthorizationActive) {
			t.Fatalf("%s: state = %q", pass, out.State)
		}
	}
}
