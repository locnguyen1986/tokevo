package migrationtest

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"tokevo/contract/billingcontract"
	"tokevo/core/internal/domain/billing/billingattempt"
	"tokevo/core/internal/domain/billing/billingbreaker"
	"tokevo/core/internal/domain/billing/billingcharge"
	"tokevo/core/internal/domain/billing/billingroute"
	"tokevo/core/internal/domain/billing/billingsettle"
	"tokevo/core/internal/domain/usage/tokenusage"
	"tokevo/core/internal/infra/billing"
	"tokevo/core/internal/infra/database/repository/billing/billingattemptrepo"
	"tokevo/core/internal/infra/database/repository/billing/billingbreakerrepo"
	"tokevo/core/internal/infra/database/repository/billing/billingchargerepo"
	"tokevo/core/internal/infra/database/repository/billing/billingsettlerepo"
	"tokevo/core/internal/infra/database/repository/usage/tokenusagerepo"
	"tokevo/core/internal/infra/database/transaction"
)

type settlementStack struct {
	attempts *billingattemptrepo.PostgresRepository
	settle   *billingsettlerepo.PostgresRepository
	outbox   *billingchargerepo.PostgresRepository
	breaker  *billingbreaker.Breaker
	uow      *billing.UnitOfWork
	gdb      *gorm.DB
	h        *Harness

	settler    *billingsettle.Settler
	dispatcher *billingcharge.Dispatcher
	reconciler *billingsettle.Reconciler
	peer       *storeBackedBilling
	clock      *e2eClock
}

type e2eClock struct{ at time.Time }

func (c *e2eClock) Now() time.Time { return c.at }

type storeBackedBilling struct {
	state map[string]*peerAuthorization
	fail  int

	deliveries int
}

type peerAuthorization struct {
	state      billingcontract.AuthorizationState
	fenceToken int64
	applied    *billingcharge.Envelope
}

func newStoreBackedBilling() *storeBackedBilling {
	return &storeBackedBilling{state: map[string]*peerAuthorization{}}
}

func (b *storeBackedBilling) authorize(chargeEventID string) {
	b.state[chargeEventID] = &peerAuthorization{state: billingcontract.AuthorizationActive}
}

func (b *storeBackedBilling) Resolve(_ context.Context, e billingcharge.Envelope) error {
	b.deliveries++
	if b.fail > 0 {
		b.fail--
		return fmt.Errorf("the billing peer is unreachable")
	}

	op := billingcontract.OpCapture
	if e.Resolution == string(billingcontract.ResolutionRelease) {
		op = billingcontract.OpRelease
	}

	auth, ok := b.state[e.ChargeEventID]
	if !ok {
		return b.answer(billingcontract.AuthorizationAbsent, op, billingcontract.PayloadNA, nil, e)
	}

	if e.FenceToken < auth.fenceToken {
		return peerRefusal{code: billingcontract.CodeFencedOut}
	}

	relation := billingcontract.PayloadNA
	if auth.applied != nil {
		relation = billingcontract.PayloadEqual
		if *auth.applied != e {
			relation = billingcontract.PayloadDivergent
		}
	}
	return b.answer(auth.state, op, relation, auth, e)
}

func (b *storeBackedBilling) answer(from billingcontract.AuthorizationState,
	op billingcontract.AuthorizationOp, relation billingcontract.PayloadRelation,
	auth *peerAuthorization, e billingcharge.Envelope) error {
	out, ok := billingcontract.TransitionAuthorization(from, op, relation)
	if !ok {
		return peerRefusal{code: "the transition table is incomplete"}
	}
	if out.HTTPStatus >= 400 {
		return peerRefusal{code: out.Code}
	}
	if auth != nil {
		auth.state, auth.fenceToken = out.Next, e.FenceToken
		if auth.applied == nil {
			stored := e
			auth.applied = &stored
		}
	}
	return nil
}

type peerRefusal struct{ code string }

func (r peerRefusal) Error() string { return "billing refused: " + r.code }

func (r peerRefusal) Permanent() bool {
	switch r.code {
	case billingcontract.CodeNoncanonicalPayload,
		billingcontract.CodeSemanticsConflict,
		billingcontract.CodeCaptureConflict,
		billingcontract.CodeReleaseConflict,
		billingcontract.CodeAlreadyCaptured,
		billingcontract.CodeAlreadyReleased,
		billingcontract.CodeCancelOverCapture,
		billingcontract.CodeAuthorizationCancelled,
		billingcontract.CodeAlreadyTerminal,
		billingcontract.CodeUnknownAuthorization,
		billingcontract.CodeOutsideReplayHorizon:
		return true
	default:
		return false
	}
}

type openDeliveryGate struct{}

func (openDeliveryGate) DeliveryEnabled() bool { return true }

type noopLimits struct{ calls int }

func (n *noopLimits) Finalize(context.Context, string, int, decimal.Decimal) error {
	n.calls++
	return nil
}

type breakerTripper struct{ b *billingbreaker.Breaker }

func (t breakerTripper) Trip(ctx context.Context, producer billingroute.Producer,
	provider, pricingVersion string, excess decimal.Decimal, reason string) error {
	_, err := t.b.Trip(ctx, billingbreaker.Key{
		Producer: producer, Provider: provider, PricingVersion: pricingVersion,
	}, excess, reason)
	return err
}

type usageWriter struct{ svc *tokenusage.Service }

func (w usageWriter) Record(ctx context.Context, u billingsettle.UsageRow) error {
	execID := u.ExecutionID.String()
	var orgID *int64
	if u.OrganizationID != nil {
		v := int64(*u.OrganizationID)
		orgID = &v
	}
	return w.svc.RecordSettled(ctx, &tokenusage.TokenUsage{
		UserID:              fmt.Sprintf("%d", u.UserID),
		OrganizationID:      orgID,
		ExecutionID:         &execID,
		Model:               u.Model,
		Provider:            u.Provider,
		Source:              u.Source,
		PromptTokens:        u.PromptTokens,
		CompletionTokens:    u.CompletionTokens,
		CacheReadTokens:     u.CacheReadTokens,
		CacheCreationTokens: u.CacheWriteTokens,
		EstimatedCostUSD:    u.Cost,
		CredentialSource:    u.CredentialSource,
		PoolCredentialID:    u.PoolCredentialID,
	})
}

func newSettlementStack(t *testing.T) *settlementStack {
	t.Helper()
	h := New(t)
	h.MigrateTo(t, baselineVersion)

	gdb, err := gorm.Open(postgres.Open(BoundDSN(t)), &gorm.Config{})
	require.NoError(t, err)

	txDB := transaction.NewDatabase(gdb)
	attempts := billingattemptrepo.NewPostgresRepository(txDB)
	settle := billingsettlerepo.NewPostgresRepository(txDB)
	outbox := billingchargerepo.NewPostgresRepository(txDB)
	uow := billing.NewUnitOfWork(txDB)
	clock := &e2eClock{at: time.Now().UTC().Truncate(time.Microsecond)}

	breaker := billingbreaker.New(billingbreakerrepo.NewPostgresRepository(txDB),
		clock.Now, 0, zerolog.Nop())

	usage := usageWriter{svc: tokenusage.NewService(tokenusagerepo.NewTokenUsageGormRepository(gdb))}
	limits := &noopLimits{}

	settler := billingsettle.NewSettler(billingsettle.Deps{
		Attempts:     attempts,
		UOW:          uow,
		Resolutions:  settle,
		Observations: settle,
		Usage:        usage,
		Limits:       limits,
		Outbox:       outbox,
		Breaker:      breakerTripper{b: breaker},
		Clock:        clock,
	}, zerolog.Nop())

	peer := newStoreBackedBilling()
	dispatcher := billingcharge.NewDispatcher(outbox, peer, openDeliveryGate{}, clock, "e2e-worker",
		billingcharge.DispatcherConfig{Batch: 50, ClaimLease: time.Minute,
			BackoffBase: time.Second, BackoffMax: time.Minute, MaxAttempts: 3}, zerolog.Nop())

	return &settlementStack{
		attempts: attempts, settle: settle, outbox: outbox, breaker: breaker,
		uow: uow, gdb: gdb, h: h, settler: settler, dispatcher: dispatcher,
		reconciler: billingsettle.NewReconciler(settle, clock, 500, zerolog.Nop()),
		peer:       peer, clock: clock,
	}
}

func (s *settlementStack) admit(t *testing.T, kind billingcontract.AdmissionKind,
	authorized string) *billingattempt.Attempt {
	t.Helper()
	ctx := context.Background()
	now := s.clock.Now()

	a := &billingattempt.Attempt{
		ExecutionID:             uuid.New(),
		BillingSubjectID:        "org_00000000000000ab",
		CredentialID:            "key_e2e",
		AdmissionKind:           kind,
		BillingMode:             billingattempt.ModeEnforced,
		ActivationEpoch:         1,
		Currency:                "USD",
		RouteProducer:           billingroute.ProducerChatCompletions,
		PricingVersion:          "pv-1",
		SettlementPolicyVersion: string(billingsettle.V1),
		State:                   billingcontract.AttemptLimitReserved,
		StateChangedAt:          now,
		CreatedAt:               now,
		UpdatedAt:               now,
		UsageUserID:             42,
		UsageModel:              "gpt-5",
		UsageProvider:           "openai",
	}
	if kind == billingcontract.AdmissionCreditAuthorized {
		charge := uuid.New()
		a.ChargeEventID = &charge
		amount := decimal.RequireFromString(authorized)
		a.AuthorizedAmount = &amount
		s.peer.authorize(charge.String())
	}
	require.NoError(t, s.uow.Within(ctx, func(ctx context.Context) error {
		return s.attempts.Insert(ctx, a)
	}))

	for _, step := range []struct {
		from []billingcontract.AttemptState
		to   billingcontract.AttemptState
	}{
		{[]billingcontract.AttemptState{billingcontract.AttemptLimitReserved},
			billingcontract.AttemptAdmitted},
		{[]billingcontract.AttemptState{billingcontract.AttemptAdmitted},
			billingcontract.AttemptDispatching},
		{[]billingcontract.AttemptState{billingcontract.AttemptDispatching},
			billingcontract.AttemptProviderAccepted},
	} {
		tr := billingattempt.Transition{ExecutionID: a.ExecutionID, From: step.from, To: step.to}
		if step.to == billingcontract.AttemptAdmitted &&
			kind == billingcontract.AdmissionCreditAuthorized {
			tr.AuthorizedAmount = a.AuthorizedAmount
		}
		if step.to == billingcontract.AttemptDispatching {
			stale := s.clock.Now().Add(11 * time.Minute)
			tr.StaleAfter = &stale
			evidence := s.clock.Now().Add(24 * time.Hour)
			tr.EvidenceWindowUntil = &evidence
		}
		_, err := s.attempts.Apply(context.Background(), tr)
		require.NoError(t, err, "walking to %s", step.to)
	}
	got, err := s.attempts.Get(ctx, a.ExecutionID)
	require.NoError(t, err)
	return got
}

func TestSettlementE2E_OneTransactionThenDeliveryThenAGreenReconciliation(t *testing.T) {
	s := newSettlementStack(t)
	ctx := context.Background()
	a := s.admit(t, billingcontract.AdmissionCreditAuthorized, "2.000000000000")

	res, err := s.settler.Settle(ctx, billingsettle.SettleRequest{
		Attempt:         a,
		Outcome:         billingsettle.OutcomeProviderSuccess,
		Observed:        e2eObserved("1.250000000000"),
		ServingProvider: "openai",
		Usage:           billingsettle.UsageRow{CredentialSource: e2eStr("pool"), PoolCredentialID: e2eInt64(3)},
		Now:             s.clock.Now(),
	})
	require.NoError(t, err)
	require.True(t, res.Queued)

	settled, err := s.attempts.Get(ctx, a.ExecutionID)
	require.NoError(t, err)
	require.Equal(t, billingcontract.AttemptSettled, settled.State)
	require.Equal(t, int64(1), settled.SettlementFenceToken)

	stored, err := s.settle.Get(ctx, a.ExecutionID)
	require.NoError(t, err)
	require.NotNil(t, stored)
	require.Equal(t, billingcontract.ResolutionCapture, stored.Kind)
	require.Equal(t, "1.250000000000", billingsettle.Canonical(stored.Money.CustomerCharge))
	require.Equal(t, int64(1), stored.FenceToken)

	var usageCount int64
	require.NoError(t, s.gdb.Raw(
		`SELECT count(*) FROM token_usage WHERE execution_id = ?`, a.ExecutionID).
		Scan(&usageCount).Error)
	require.Equal(t, int64(1), usageCount)
	var cost decimal.Decimal
	require.NoError(t, s.gdb.Raw(
		`SELECT estimated_cost_usd FROM token_usage WHERE execution_id = ?`, a.ExecutionID).
		Scan(&cost).Error)
	require.True(t, cost.Equal(decimal.RequireFromString("1.25")),
		"usage.cost is the customer charge and nothing else (AT-30); got %s", cost)

	var credSrc *string
	var poolID *int64
	require.NoError(t, s.gdb.Raw(
		`SELECT credential_source, pool_credential_id FROM token_usage WHERE execution_id = ?`,
		a.ExecutionID).Row().Scan(&credSrc, &poolID))
	require.NotNil(t, credSrc)
	require.Equal(t, "pool", *credSrc)
	require.NotNil(t, poolID)
	require.Equal(t, int64(3), *poolID)

	report, err := s.reconciler.Check(ctx)
	require.NoError(t, err)
	require.True(t, report.Clean(), "findings: %+v", report.Findings)
	require.Nil(t, report.AdvancedID)

	s.clock.at = s.clock.at.Add(2 * time.Minute)
	report, err = s.reconciler.Check(ctx)
	require.NoError(t, err)
	require.False(t, report.Clean())
	require.Equal(t, "AT-19b", report.Findings[0].Rule)

	out, err := s.dispatcher.DispatchPending(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, out.Delivered)
	require.Equal(t, 1, s.peer.deliveries)

	report, err = s.reconciler.Check(ctx)
	require.NoError(t, err)
	require.True(t, report.Clean(), "findings: %+v", report.Findings)
	require.Equal(t, int64(1), report.Checked)
	require.NotNil(t, report.AdvancedID)
	require.Equal(t, a.ExecutionID, *report.AdvancedID)
	require.Zero(t, report.UndeliveredEnvelopes)

	report, err = s.reconciler.Check(ctx)
	require.NoError(t, err)
	require.Zero(t, report.Checked)
}

func TestSettlementE2E_APreC2AttemptCanStillSettle(t *testing.T) {
	s := newSettlementStack(t)
	ctx := context.Background()
	a := s.admit(t, billingcontract.AdmissionCreditAuthorized, "2.000000000000")

	require.NoError(t, s.gdb.Exec(`
		INSERT INTO token_usage
		    (user_id, organization_id, model, provider, prompt_tokens, completion_tokens,
		     total_tokens, estimated_cost_usd, execution_id, source, user_agent, created_at)
		VALUES ('42', 77, 'gpt-5', 'openai', 120, 60, 180, 0.999000000000, ?, 'proxy',
		        'curl/8.4.0', now())`, a.ExecutionID).Error)
	s.h.DeriveRollups(t)

	res, err := s.settler.Settle(ctx, billingsettle.SettleRequest{
		Attempt: a, Outcome: billingsettle.OutcomeProviderSuccess,
		Observed: e2eObserved("1.250000000000"), ServingProvider: "openai",
		Now: s.clock.Now(),
	})
	require.NoError(t, err, "a pre-C2 attempt must be settleable; a plain INSERT here "+
		"rolls the settlement back on every pass and the customer's hold never clears")
	require.True(t, res.Queued)

	var rows int64
	require.NoError(t, s.gdb.Raw(
		`SELECT count(*) FROM token_usage WHERE execution_id = ?`, a.ExecutionID).
		Scan(&rows).Error)
	require.Equal(t, int64(1), rows)

	var cost decimal.Decimal
	require.NoError(t, s.gdb.Raw(
		`SELECT estimated_cost_usd FROM token_usage WHERE execution_id = ?`, a.ExecutionID).
		Scan(&cost).Error)
	require.True(t, cost.Equal(decimal.RequireFromString("1.25")),
		"the legacy estimate must be replaced by the settled charge; got %s", cost)

	var userAgent *string
	var prompt int
	require.NoError(t, s.gdb.Raw(
		`SELECT user_agent, prompt_tokens FROM token_usage WHERE execution_id = ?`,
		a.ExecutionID).Row().Scan(&userAgent, &prompt))
	require.NotNil(t, userAgent)
	require.Equal(t, "curl/8.4.0", *userAgent)
	require.Equal(t, 120, prompt, "the handler's own token counts survive the adoption")

	out, err := s.dispatcher.DispatchPending(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, out.Delivered)
	report, err := s.reconciler.Check(ctx)
	require.NoError(t, err)
	require.True(t, report.Clean(), "findings: %+v", report.Findings)
}

func TestSettlementE2E_RedeliveryIsExactlyOnceInEffect(t *testing.T) {
	s := newSettlementStack(t)
	ctx := context.Background()
	a := s.admit(t, billingcontract.AdmissionCreditAuthorized, "2.000000000000")

	_, err := s.settler.Settle(ctx, billingsettle.SettleRequest{
		Attempt: a, Outcome: billingsettle.OutcomeProviderSuccess,
		Observed: e2eObserved("1.000000000000"), ServingProvider: "openai", Now: s.clock.Now(),
	})
	require.NoError(t, err)

	row, err := s.outbox.Get(ctx, a.ExecutionID)
	require.NoError(t, err)
	require.NoError(t, s.peer.Resolve(ctx, row.Envelope))
	captured := s.peer.state[a.ChargeEventID.String()]
	require.Equal(t, billingcontract.AuthorizationCaptured, captured.state)

	out, err := s.dispatcher.DispatchPending(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, out.Delivered)
	require.Equal(t, 2, s.peer.deliveries, "the envelope was sent twice")
	require.Equal(t, billingcontract.AuthorizationCaptured,
		s.peer.state[a.ChargeEventID.String()].state,
		"a redelivery must not apply a second capture")

	report, err := s.reconciler.Check(ctx)
	require.NoError(t, err)
	require.True(t, report.Clean(), "findings: %+v", report.Findings)
}

func TestSettlementE2E_ADeadLetteredResolutionKeepsReconciliationRedUntilRedriven(t *testing.T) {
	s := newSettlementStack(t)
	ctx := context.Background()
	a := s.admit(t, billingcontract.AdmissionCreditAuthorized, "2.000000000000")

	_, err := s.settler.Settle(ctx, billingsettle.SettleRequest{
		Attempt: a, Outcome: billingsettle.OutcomeProviderSuccess,
		Observed: e2eObserved("1.000000000000"), ServingProvider: "openai", Now: s.clock.Now(),
	})
	require.NoError(t, err)

	s.peer.fail = 3
	for i := 0; i < 3; i++ {
		if _, err := s.dispatcher.DispatchPending(ctx); err != nil {
			t.Fatalf("pass %d: %v", i, err)
		}
		s.clock.at = s.clock.at.Add(time.Hour)
	}
	parked, err := s.outbox.Get(ctx, a.ExecutionID)
	require.NoError(t, err)
	require.NotNil(t, parked.DeadLetteredAt, "the row must be parked after the schedule runs out")

	report, err := s.reconciler.Check(ctx)
	require.NoError(t, err)
	require.False(t, report.Clean())
	require.Equal(t, "AT-19b", report.Findings[0].Rule)
	require.Equal(t, int64(1), report.DeadLettered)

	ops := billingsettle.NewOps(s.outbox, s.settle, s.uow, s.clock, zerolog.Nop())
	require.NoError(t, ops.Repair(ctx, billingsettle.RepairCommand{
		ExecutionID: a.ExecutionID,
		Action:      billingsettle.RepairRedrive,
		Actor:       "ops@example.com",
		Reason:      "the peer was down for an hour and is back",
	}))
	var audits int64
	require.NoError(t, s.gdb.Raw(
		`SELECT count(*) FROM billing_settlement_repairs WHERE execution_id = ?`, a.ExecutionID).
		Scan(&audits).Error)
	require.Equal(t, int64(1), audits, "a repair with no audit row is a money movement nobody owns")

	s.clock.at = s.clock.at.Add(time.Hour)
	out, err := s.dispatcher.DispatchPending(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, out.Delivered)

	report, err = s.reconciler.Check(ctx)
	require.NoError(t, err)
	require.True(t, report.Clean(), "findings: %+v", report.Findings)
}

func TestSettlementE2E_AShadowSettlementNeverReachesTheAuthorizationSurface(t *testing.T) {
	s := newSettlementStack(t)
	ctx := context.Background()
	a := s.admit(t, billingcontract.AdmissionShadow, "")

	res, err := s.settler.Settle(ctx, billingsettle.SettleRequest{
		Attempt: a, Outcome: billingsettle.OutcomeProviderSuccess,
		Observed: e2eObserved("0.750000000000"), ServingProvider: "openai", Now: s.clock.Now(),
	})
	require.NoError(t, err)
	require.False(t, res.Queued)
	require.Equal(t, billingcontract.ResolutionShadowObservation, res.Resolution.Kind)

	row, err := s.outbox.Get(ctx, a.ExecutionID)
	require.NoError(t, err)
	require.Nil(t, row, "a shadow settlement must have NO envelope: there is no path from the "+
		"observation table to the authorization surface at all (AT-I10)")

	var wouldHave decimal.Decimal
	require.NoError(t, s.gdb.Raw(
		`SELECT would_have_charged FROM billing_shadow_observations WHERE execution_id = ?`,
		a.ExecutionID).Scan(&wouldHave).Error)
	require.True(t, wouldHave.Equal(decimal.RequireFromString("0.75")),
		"the counterfactual is the UNCAPPED rated cost: there is no ceiling on a shadow "+
			"attempt, and capping it against one that was never computed would understate "+
			"what enforcement is going to cost")

	report, err := s.reconciler.Check(ctx)
	require.NoError(t, err)
	require.True(t, report.Clean(), "findings: %+v", report.Findings)
	require.Zero(t, s.peer.deliveries)
}

func TestSettlementE2E_ACappedCaptureTripsTheRealBreaker(t *testing.T) {
	s := newSettlementStack(t)
	ctx := context.Background()
	a := s.admit(t, billingcontract.AdmissionCreditAuthorized, "1.000000000000")

	_, err := s.settler.Settle(ctx, billingsettle.SettleRequest{
		Attempt: a, Outcome: billingsettle.OutcomeProviderSuccess,
		Observed: e2eObserved("2.500000000000"), ServingProvider: "openai",
		Now: s.clock.Now(),
	})
	require.NoError(t, err)

	var tripped int64
	require.NoError(t, s.gdb.Raw(`
		SELECT count(*) FROM billing_overage_breakers
		WHERE route_producer = ? AND provider_key = ? AND pricing_version = ?
		  AND cleared_at IS NULL`,
		string(billingroute.ProducerChatCompletions), "openai", "pv-1").
		Scan(&tripped).Error)
	require.Equal(t, int64(1), tripped,
		"a capped capture owes an AZ-29 trip, and it commits with the settlement that owed "+
			"it — a trip issued after the commit is a trip a crash can drop")

	stored, err := s.settle.Get(ctx, a.ExecutionID)
	require.NoError(t, err)
	require.Equal(t, "1.000000000000", billingsettle.Canonical(stored.Money.CustomerCharge))
	require.Equal(t, billingcontract.LossRealized, stored.Money.LossKind)
	require.Equal(t, "1.500000000000", billingsettle.Canonical(stored.Money.LossAmount))
}

func TestSettlementE2E_TheReconcilerGoesRedOnAHandBrokenRow(t *testing.T) {
	for _, tc := range []struct {
		name     string
		breakIt  func(t *testing.T, s *settlementStack, a *billingattempt.Attempt)
		wantRule string
	}{
		{
			name: "the resolution is deleted from under a SETTLED attempt",
			breakIt: func(t *testing.T, s *settlementStack, a *billingattempt.Attempt) {
				withoutTrigger(t, s, "billing_settlement_resolutions",
					"trg_billing_settlement_resolutions_immutable", func() {
						require.NoError(t, s.gdb.Exec(
							`DELETE FROM billing_settlement_resolutions WHERE execution_id = ?`,
							a.ExecutionID).Error)
					})
			},
			wantRule: "AT-I3",
		},
		{
			name: "the usage row is deleted",
			breakIt: func(t *testing.T, s *settlementStack, a *billingattempt.Attempt) {
				withoutTrigger(t, s, "token_usage", "trg_token_usage_settled_is_sealed", func() {
					require.NoError(t, s.gdb.Exec(
						`DELETE FROM token_usage WHERE execution_id = ?`, a.ExecutionID).Error)
				})
			},
			wantRule: "EX-3",
		},
		{
			name: "a second usage row is inserted for the same execution",
			breakIt: func(t *testing.T, s *settlementStack, a *billingattempt.Attempt) {
				require.NoError(t, s.gdb.Exec(
					`ALTER TABLE token_usage DROP CONSTRAINT IF EXISTS uq_token_usage_execution_id`).Error)
				require.NoError(t, s.gdb.Exec(
					`DROP INDEX IF EXISTS uq_token_usage_execution_id`).Error)
				withoutTrigger(t, s, "token_usage", "token_usage_identity_guard", func() {
					require.NoError(t, s.gdb.Exec(`
					INSERT INTO token_usage
					    (user_id, model, provider, prompt_tokens, completion_tokens,
					     total_tokens, execution_id, source, created_at)
					VALUES ('42','gpt-5','openai',1,1,2, ?, 'proxy', now())`,
						a.ExecutionID).Error)
				})
			},
			wantRule: "EX-3",
		},
		{
			name: "the settlement's charge is missing from its 5-minute bucket",
			breakIt: func(t *testing.T, s *settlementStack, a *billingattempt.Attempt) {
				withoutTrigger(t, s, "token_usage_5min", "trg_token_usage_5min_no_delete", func() {
					require.NoError(t, s.gdb.Exec(`
						DELETE FROM token_usage_5min
						 WHERE user_id IN (SELECT u.user_id::text FROM token_usage u
						                    WHERE u.execution_id = ?)`, a.ExecutionID).Error)
				})
			},
			wantRule: "B2",
		},
		{
			name: "the attempt's fence is bumped out from under its resolution",
			breakIt: func(t *testing.T, s *settlementStack, a *billingattempt.Attempt) {
				withoutTrigger(t, s, "billing_attempts", "trg_billing_attempts_guard", func() {
					require.NoError(t, s.gdb.Exec(
						`UPDATE billing_attempts SET settlement_fence_token = 99 WHERE execution_id = ?`,
						a.ExecutionID).Error)
				})
			},
			wantRule: "AT-25",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newSettlementStack(t)
			ctx := context.Background()
			a := s.admit(t, billingcontract.AdmissionCreditAuthorized, "2.000000000000")

			_, err := s.settler.Settle(ctx, billingsettle.SettleRequest{
				Attempt: a, Outcome: billingsettle.OutcomeProviderSuccess,
				Observed: e2eObserved("1.000000000000"), ServingProvider: "openai",
				Now: s.clock.Now(),
			})
			require.NoError(t, err)
			_, err = s.dispatcher.DispatchPending(ctx)
			require.NoError(t, err)

			report, err := s.reconciler.Check(ctx)
			require.NoError(t, err)
			require.True(t, report.Clean(), "findings before the break: %+v", report.Findings)

			require.NoError(t, s.gdb.Exec(`
				UPDATE billing_reconcile_watermark
				SET watermark_settled_at = '1970-01-01 00:00:00+00'::timestamptz,
				    watermark_execution_id = NULL`).Error)

			tc.breakIt(t, s, a)

			report, err = s.reconciler.Check(ctx)
			require.NoError(t, err)
			require.False(t, report.Clean(), "the hand-broken row was not caught")
			var rules []string
			for _, f := range report.Findings {
				rules = append(rules, f.Rule)
			}
			require.Contains(t, rules, tc.wantRule)
		})
	}
}

func withoutTrigger(t *testing.T, s *settlementStack, table, trigger string, fn func()) {
	t.Helper()
	var mode string
	require.NoError(t, s.gdb.Raw(`SELECT tgenabled::text FROM pg_trigger WHERE tgrelid = ?::regclass AND tgname = ?`, table, trigger).Scan(&mode).Error)
	restore := map[string]string{"O": "ENABLE", "A": "ENABLE ALWAYS", "R": "ENABLE REPLICA", "D": "DISABLE"}[mode]
	require.NotEmpty(t, restore)
	require.NoError(t, s.gdb.Exec(
		fmt.Sprintf("ALTER TABLE %s DISABLE TRIGGER %s", table, trigger)).Error)
	defer func() {
		require.NoError(t, s.gdb.Exec(
			fmt.Sprintf("ALTER TABLE %s %s TRIGGER %s", table, restore, trigger)).Error)
	}()
	fn()
}

func e2eObserved(rated string) billingsettle.Observed {
	return billingsettle.Observed{
		RatedActualKnown: true,
		EvidenceKind:     billingcontract.EvidenceAuthoritative,
		RatedActual:      decimal.RequireFromString(rated),
		PromptTokens:     120,
		CompletionTokens: 60,
	}
}

func TestSettlementE2E_OneCorruptedEnvelopeDoesNotBlindTheReconciler(t *testing.T) {
	s := newSettlementStack(t)
	ctx := context.Background()

	healthy := s.admit(t, billingcontract.AdmissionCreditAuthorized, "2.000000000000")
	_, err := s.settler.Settle(ctx, billingsettle.SettleRequest{
		Attempt: healthy, Outcome: billingsettle.OutcomeProviderSuccess,
		Observed: e2eObserved("1.000000000000"), ServingProvider: "openai", Now: s.clock.Now(),
	})
	require.NoError(t, err)
	_, err = s.dispatcher.DispatchPending(ctx)
	require.NoError(t, err)

	broken := s.admit(t, billingcontract.AdmissionCreditAuthorized, "2.000000000000")
	_, err = s.settler.Settle(ctx, billingsettle.SettleRequest{
		Attempt: broken, Outcome: billingsettle.OutcomeProviderSuccess,
		Observed: e2eObserved("1.000000000000"), ServingProvider: "openai", Now: s.clock.Now(),
	})
	require.NoError(t, err)
	_, err = s.dispatcher.DispatchPending(ctx)
	require.NoError(t, err)

	withoutTrigger(t, s, "billing_charge_outbox",
		"trg_billing_charge_outbox_envelope_immutable", func() {
			require.NoError(t, s.gdb.Exec(`
				UPDATE billing_charge_outbox
				SET envelope = jsonb_set(
				        jsonb_set(
				            jsonb_set(envelope, '{fence_token}', '99999999999999999999'::jsonb),
				            '{v}', '1.5'::jsonb),
				        '{operation_epoch}', '"not-a-timestamp"'::jsonb)
				WHERE execution_id = ?`, broken.ExecutionID).Error)
		})

	require.NoError(t, s.gdb.Exec(`
		UPDATE billing_reconcile_watermark
		SET watermark_settled_at = '1970-01-01 00:00:00+00'::timestamptz,
		    watermark_execution_id = NULL`).Error)

	report, err := s.reconciler.Check(ctx)
	require.NoError(t, err, "one corrupted envelope must not abort the scan")
	require.Equal(t, int64(2), report.Checked, "both rows must be examined")

	require.False(t, report.Clean())
	var brokenRules []string
	for _, f := range report.Findings {
		require.Equal(t, broken.ExecutionID, f.ExecutionID,
			"the healthy settlement must not be implicated")
		brokenRules = append(brokenRules, f.Rule)
	}
	require.Contains(t, brokenRules, "AT-25", "the unreadable fence must be reported")
	require.Contains(t, brokenRules, "AT-19c", "the unreadable epoch and version must be reported")
}

func e2eStr(s string) *string { return &s }
func e2eInt64(v int64) *int64 { return &v }
