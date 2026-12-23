package deposits_test

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"tokevo/billing/internal/app/deposits"
	"tokevo/billing/internal/domain/billing"
	"tokevo/billing/internal/domain/money"
	billingdatabase "tokevo/billing/internal/infrastructure/database"
	"tokevo/billing/internal/infrastructure/ledger"
	"tokevo/billing/internal/infrastructure/stripegw"
	"tokevo/contract/dbutil"
)

const testDBEnv = "TOKEVO_BILLING_TEST_DB_DSN"

const webhookSecret = "whsec_test_b3_gate_suite"

type harness struct {
	t        *testing.T
	store    *ledger.Store
	svc      *deposits.Service
	gw       *stripegw.Gateway
	registry *billing.ProviderRegistry
	stripe   *fakeStripe
	schema   string
	dsn      string
	now      time.Time
	subjects map[string]bool
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	dsn := envOrSkip(t)
	raw := make([]byte, 6)
	if _, err := rand.Read(raw); err != nil {
		t.Fatal(err)
	}
	schema := "billing_b3_" + hex.EncodeToString(raw)
	ctx := context.Background()
	if err := billingdatabase.RunMigrations(ctx, billingdatabase.Config{DSN: dsn, Schema: schema}); err != nil {
		t.Fatalf("migrate into %s: %v", schema, err)
	}

	h := &harness{
		t:        t,
		schema:   schema,
		dsn:      dsn,
		now:      time.Now().UTC().Truncate(time.Second),
		stripe:   newFakeStripe(t),
		subjects: map[string]bool{},
	}

	store, err := ledger.Open(ctx, ledger.Config{
		DSN:       dsn,
		Schema:    schema,
		Retention: billing.DefaultRetentionPolicy(),
		MaxConns:  12,
		Now:       h.clock,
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

	gw, err := stripegw.New(stripegw.Config{
		SecretKey:     "sk_test_b3gate",
		WebhookSecret: webhookSecret,
		Band:          stripegw.BandTest,
		SessionTTL:    time.Hour,
		BaseURL:       h.stripe.URL(),
		Now:           h.clock,
	})
	if err != nil {
		t.Fatalf("build stripe gateway: %v", err)
	}

	h.gw = gw
	h.registry, err = billing.NewProviderRegistry(billing.ProviderStripe, gw)
	if err != nil {
		t.Fatalf("build provider registry: %v", err)
	}

	svc, err := deposits.New(store, h.registry, h.depositConfig(), deposits.NewMetrics(), h.clock)
	if err != nil {
		t.Fatalf("build deposit service: %v", err)
	}
	h.svc = svc
	return h
}

const testBindingSecret = "b3-test-deposit-binding-secret-0001"

func (h *harness) depositConfig() deposits.Config {
	return deposits.Config{
		ReturnBaseURL:      "https://api.tokevo.test",
		CreditLifetime:     365 * 24 * time.Hour,
		RefundWindow:       24 * time.Hour,
		CallbackTokenTTL:   48 * time.Hour,
		CheckoutSessionTTL: time.Hour,
		Currency:           "USD",
		BindingSecrets:     []string{testBindingSecret},
		CardEntry:          billing.CardEntryCheckout,
		ClientConfigured:   func(billing.ProviderName) bool { return true },
	}
}

func (h *harness) binder(t *testing.T) billing.DepositBinder {
	t.Helper()
	b, err := billing.NewDepositBinder([]string{testBindingSecret})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func (h *harness) serviceWith(t *testing.T, mutate func(*deposits.Config)) *deposits.Service {
	t.Helper()
	cfg := h.depositConfig()
	mutate(&cfg)
	svc, err := deposits.New(h.store, h.registry, cfg, deposits.NewMetrics(), h.clock)
	if err != nil {
		t.Fatalf("build deposit service: %v", err)
	}
	return svc
}

func (h *harness) serviceWithProviderWindow(t *testing.T, window time.Duration) *deposits.Service {
	t.Helper()
	gw, err := stripegw.New(stripegw.Config{
		SecretKey:         "sk_test_b3gate",
		WebhookSecret:     webhookSecret,
		Band:              stripegw.BandTest,
		SessionTTL:        time.Hour,
		BaseURL:           h.stripe.URL(),
		IdempotencyWindow: window,
		Now:               h.clock,
	})
	if err != nil {
		t.Fatalf("build stripe gateway: %v", err)
	}
	registry, err := billing.NewProviderRegistry(billing.ProviderStripe, gw)
	if err != nil {
		t.Fatal(err)
	}
	svc, err := deposits.New(h.store, registry, h.depositConfig(), deposits.NewMetrics(), h.clock)
	if err != nil {
		t.Fatalf("build deposit service: %v", err)
	}
	return svc
}

func (h *harness) serviceWithGrace(t *testing.T, grace time.Duration) *deposits.Service {
	t.Helper()
	return h.serviceWith(t, func(c *deposits.Config) { c.TerminalGrace = grace })
}

func envOrSkip(t *testing.T) string {
	t.Helper()
	dsn := os.Getenv(testDBEnv)
	if dsn == "" {
		t.Skip(testDBEnv + " not set; skipping the DB-backed B3 gate suite")
	}
	return dsn
}

func (h *harness) clock() time.Time { return h.now }

func (h *harness) advance(d time.Duration) { h.now = h.now.Add(d) }

func (h *harness) subject(t *testing.T, n int) string {
	t.Helper()
	id := fmt.Sprintf("org_%016x", n)
	if _, _, err := h.store.ProvisionWallet(context.Background(), id); err != nil {
		t.Fatalf("provision %s: %v", id, err)
	}
	h.subjects[id] = true
	return id
}

func (h *harness) create(t *testing.T, subject, key, amount string) deposits.CreateResponse {
	t.Helper()
	res, err := h.svc.Create(context.Background(), deposits.CreateRequest{
		SubjectID: subject, ClientOpKey: key, Amount: amount, Currency: "USD",
	})
	if err != nil {
		t.Fatalf("create deposit (%s, %s): %v", key, amount, err)
	}
	return res
}

func (h *harness) deliver(t *testing.T, payload []byte) {
	t.Helper()
	h.ingest(t, payload)
	h.drain(t)
}

func (h *harness) ingest(t *testing.T, payload []byte) {
	t.Helper()
	signed := signStripePayload(payload, webhookSecret, time.Now())
	ev, err := h.gw.VerifyWebhook(billing.WebhookEnvelope{
		Headers:    map[string][]string{"Stripe-Signature": {signed}},
		Body:       payload,
		ReceivedAt: time.Now(),
	})
	if err != nil {
		t.Fatalf("verify event: %v", err)
	}
	if _, err := h.svc.Ingest(context.Background(), ev); err != nil {
		t.Fatalf("ingest event: %v", err)
	}
}

func (h *harness) drain(t *testing.T) int {
	t.Helper()
	n, err := h.svc.Drain(context.Background(), deposits.DrainOptions{
		Owner: "test", Lease: time.Minute, Limit: 100,
	})
	if err != nil {
		t.Fatalf("drain inbox: %v", err)
	}
	return n
}

func (h *harness) sweep(t *testing.T, kind deposits.ScanKind) deposits.ScanResult {
	t.Helper()
	res, err := h.svc.Scan(context.Background(), deposits.ScanOptions{
		Kind: kind, RecentWindow: 24 * time.Hour, Limit: 100, AlertAfter: time.Hour,
	})
	if err != nil {
		t.Fatalf("%s sweep: %v", kind, err)
	}
	return res
}

func (h *harness) manufactureDebt(t *testing.T, subject, prefix, amount string) money.Amount {
	t.Helper()
	ctx := context.Background()

	seed := h.create(t, subject, prefix+"-seed", amount)
	seedSess := h.stripe.pay(seed.SessionID)
	h.deliver(t, checkoutCompletedEvent("evt_"+prefix+"_seed", seedSess, false))

	if _, err := h.store.Authorize(ctx, billing.AuthorizeCommand{
		ChargeEventID: prefix + "-ce", SubjectID: subject, MaxAmount: money.MustParse(amount),
		Currency: "USD", PricingVersion: "pv-1", OperationEpoch: h.now, Now: h.now,
	}); err != nil {
		t.Fatalf("authorize for %s: %v", prefix, err)
	}
	if _, err := h.store.Resolve(ctx, billing.ResolveCommand{
		ChargeEventID: prefix + "-ce",
		Resolution: billing.Resolution{
			Kind: "CAPTURE", ExecutionID: prefix + "-ex", Currency: "USD",
			PricingVersion: "pv-1", SettlementPolicyVersion: "sp-1",
			RatedActualKnown: true,
			RatedActual:      money.MustParse(amount),
			CustomerCharge:   money.MustParse(amount),
			AuthorizedAmount: money.MustParse(amount),
			LossKind:         "NONE",
			FenceToken:       1,
			OccurredAt:       h.now,
		},
		OperationEpoch: h.now, Now: h.now,
	}); err != nil {
		t.Fatalf("resolve for %s: %v", prefix, err)
	}
	rev, err := h.store.ApplyReversal(ctx, billing.ReversalCommand{
		SubjectID: subject, DisputeID: prefix + "-dis", DepositID: seed.DepositID,
		Amount: money.MustParse(amount), IncurredAt: h.now, Now: h.now,
	})
	if err != nil {
		t.Fatalf("reversal for %s: %v", prefix, err)
	}
	if !rev.DebtCreated.IsPositive() {
		t.Fatalf("expected the reversal to create debt, got %s", rev.DebtCreated)
	}
	return rev.DebtCreated
}

func (h *harness) sessionlessDeposit(t *testing.T, subject string) billing.Deposit {
	t.Helper()
	deps, err := h.store.ListNonterminalDeposits(context.Background(),
		billing.DepositSweepQuery{Limit: 50, Now: h.now, IncludeParked: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range deps {
		if d.SubjectID == subject && d.ProviderSessionID == "" {
			return d
		}
	}
	t.Fatalf("no session-less deposit exists for %s", subject)
	return billing.Deposit{}
}

func (h *harness) deposit(t *testing.T, id string) billing.Deposit {
	t.Helper()
	d, err := h.store.ReadDeposit(context.Background(), id)
	if err != nil {
		t.Fatalf("read deposit %s: %v", id, err)
	}
	return d
}

func (h *harness) wallet(t *testing.T, subject string) billing.Wallet {
	t.Helper()
	w, err := h.store.ReadWallet(context.Background(), subject)
	if err != nil {
		t.Fatalf("read wallet %s: %v", subject, err)
	}
	return w
}

func (h *harness) pool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	bound, berr := dbutil.WithSearchPath(h.dsn, h.schema)
	if berr != nil {
		t.Fatal(berr)
	}
	pool, err := pgxpool.New(context.Background(), bound)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func (h *harness) countEffects(t *testing.T, effectType, depositID string) int {
	t.Helper()
	var n int
	if err := h.pool(t).QueryRow(context.Background(),
		`SELECT count(*) FROM ledger_effects WHERE effect_type = $1 AND source_id = $2`,
		effectType, depositID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (h *harness) countGrants(t *testing.T, depositID string) int {
	t.Helper()
	var n int
	if err := h.pool(t).QueryRow(context.Background(),
		`SELECT count(*) FROM credit_grants WHERE source_key = $1`, depositID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (h *harness) settlementCommand(t *testing.T, eventID string) string {
	t.Helper()
	var cmd string
	if err := h.pool(t).QueryRow(context.Background(),
		`SELECT coalesce(settlement_command,'') FROM payment_events WHERE provider_event_id = $1`,
		eventID).Scan(&cmd); err != nil {
		t.Fatal(err)
	}
	return cmd
}

func (h *harness) countAudit(t *testing.T, action, targetID string) int {
	t.Helper()
	var n int
	if err := h.pool(t).QueryRow(context.Background(),
		`SELECT count(*) FROM billing_ops_audit WHERE action = $1 AND target_id = $2`,
		action, targetID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (h *harness) auditDetail(t *testing.T, action, targetID string) string {
	t.Helper()
	var detail string
	if err := h.pool(t).QueryRow(context.Background(),
		`SELECT coalesce(detail::text,'') FROM billing_ops_audit
		 WHERE action = $1 AND target_id = $2 ORDER BY created_at DESC, id DESC LIMIT 1`,
		action, targetID).Scan(&detail); err != nil {
		t.Fatal(err)
	}
	return detail
}

func (h *harness) inboxState(t *testing.T, eventID string) string {
	t.Helper()
	var state string
	if err := h.pool(t).QueryRow(context.Background(),
		`SELECT state FROM payment_events WHERE provider_event_id = $1`, eventID).Scan(&state); err != nil {
		t.Fatal(err)
	}
	return state
}

func (h *harness) assertInvariants(t *testing.T) {
	t.Helper()
	for subject := range h.subjects {
		failures, err := h.store.CheckWalletInvariants(context.Background(), subject)
		if err != nil {
			t.Fatalf("check invariants for %s: %v", subject, err)
		}
		if len(failures) > 0 {
			t.Fatalf("wallet %s violates its invariants: %v", subject, failures)
		}
	}
}

func (h *harness) assertCreditedOnce(t *testing.T, subject, depositID, principal string) {
	t.Helper()
	if got := h.countEffects(t, "deposit_credit", depositID); got != 1 {
		t.Errorf("deposit_credit effects for %s = %d, want exactly 1", depositID, got)
	}
	if got := h.countGrants(t, depositID); got != 1 {
		t.Errorf("grant lots for %s = %d, want exactly 1", depositID, got)
	}
	w := h.wallet(t, subject)
	want := money.MustParse(principal)
	if w.GrantRemainingTotal != want {
		t.Errorf("wallet grant_remaining_total = %s, want %s", w.GrantRemainingTotal, want)
	}
	if w.LedgerBalance != want {
		t.Errorf("wallet ledger_balance = %s, want %s", w.LedgerBalance, want)
	}
	d := h.deposit(t, depositID)
	if d.CreditedPrincipal != want {
		t.Errorf("deposit credited_principal = %s, want %s", d.CreditedPrincipal, want)
	}
	if d.PaymentStatus != billing.PaymentSucceeded {
		t.Errorf("deposit payment_status = %s, want SUCCEEDED", d.PaymentStatus)
	}
	h.assertInvariants(t)
}

func signStripePayload(payload []byte, secret string, at time.Time) string {
	ts := strconv.FormatInt(at.Unix(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts + "."))
	mac.Write(payload)
	return "t=" + ts + ",v1=" + hex.EncodeToString(mac.Sum(nil))
}
