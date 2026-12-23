package migrationtest

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"tokevo/contract/billingcontract"
	"tokevo/core/internal/domain/billing/billingattempt"
	"tokevo/core/internal/domain/billing/billinggeneration"
	"tokevo/core/internal/domain/billing/billingroute"
	"tokevo/core/internal/domain/billing/billingsettle"
	"tokevo/core/internal/infra/billing"
	"tokevo/core/internal/infra/database/repository/billing/billingattemptrepo"
	"tokevo/core/internal/infra/database/repository/billing/billinggenerationrepo"
	"tokevo/core/internal/infra/database/repository/billing/billingsettlerepo"
	"tokevo/core/internal/infra/database/transaction"
)

type generationRig struct {
	gens        *billinggenerationrepo.PostgresRepository
	attempts    *billingattemptrepo.PostgresRepository
	resolutions *billingsettlerepo.PostgresRepository
	uow         *billing.UnitOfWork
	db          *transaction.Database
	gdb         *gorm.DB
}

func generationHarness(t *testing.T) *generationRig {
	t.Helper()
	h := New(t)
	h.MigrateTo(t, baselineVersion)

	gdb, err := gorm.Open(postgres.Open(BoundDSN(t)), &gorm.Config{})
	require.NoError(t, err)

	txDB := transaction.NewDatabase(gdb)
	return &generationRig{
		gens:        billinggenerationrepo.NewPostgresRepository(txDB),
		attempts:    billingattemptrepo.NewPostgresRepository(txDB),
		resolutions: billingsettlerepo.NewPostgresRepository(txDB),
		uow:         billing.NewUnitOfWork(txDB),
		db:          txDB,
		gdb:         gdb,
	}
}

const (
	genSubject      = "org_00000000000000ab"
	genOtherSubject = "org_00000000000000cd"
	genOrgID        = int64(4242)
)

func seedGenerationAttempt(t *testing.T, attempts *billingattemptrepo.PostgresRepository,
	subject string, clientRequestID *string, createdAt time.Time) *billingattempt.Attempt {
	t.Helper()
	return seedGenerationAttemptWithCeiling(t, attempts, subject, clientRequestID, createdAt,
		decimal.RequireFromString("0.500000000000"))
}

func seedGenerationAttemptWithCeiling(t *testing.T, attempts *billingattemptrepo.PostgresRepository,
	subject string, clientRequestID *string, createdAt time.Time,
	ceiling decimal.Decimal) *billingattempt.Attempt {
	t.Helper()
	charge := uuid.New()
	a := &billingattempt.Attempt{
		ExecutionID:             uuid.New(),
		ChargeEventID:           &charge,
		BillingSubjectID:        subject,
		CredentialID:            "key_test",
		ClientRequestID:         clientRequestID,
		AdmissionKind:           billingcontract.AdmissionCreditAuthorized,
		BillingMode:             billingattempt.ModeEnforced,
		ActivationEpoch:         1,
		AuthorizedAmount:        &ceiling,
		Currency:                "USD",
		RouteProducer:           billingroute.ProducerChatCompletions,
		PricingVersion:          "pv-1",
		SettlementPolicyVersion: "bm-v1",
		State:                   billingcontract.AttemptLimitReserved,
		StateChangedAt:          createdAt,
		CreatedAt:               createdAt,
		UpdatedAt:               createdAt,
	}
	require.NoError(t, attempts.Insert(context.Background(), a))
	return a
}

func advance(t *testing.T, attempts *billingattemptrepo.PostgresRepository,
	a *billingattempt.Attempt, states ...billingcontract.AttemptState) {
	t.Helper()
	now := time.Now().UTC()
	from := a.State
	for _, to := range states {
		tr := billingattempt.Transition{
			ExecutionID: a.ExecutionID,
			From:        []billingcontract.AttemptState{from},
			To:          to,
		}
		switch to {
		case billingcontract.AttemptAdmitted:
			tr.AuthorizedAmount = a.AuthorizedAmount
		case billingcontract.AttemptDispatching:
			stale := now.Add(2 * time.Minute)
			window := now.Add(time.Hour)
			tr.StaleAfter = &stale
			tr.EvidenceWindowUntil = &window
		case billingcontract.AttemptProviderAccepted:
			contact := now
			tr.ProviderFirstContactAt = &contact
		case billingcontract.AttemptSettled:
			token := int64(1)
			held := a.SettlementFenceToken
			tr.HeldFenceToken = &held
			tr.SetFenceToken = &token
		default:
		}
		_, err := attempts.Apply(context.Background(), tr)
		require.NoError(t, err, "transition %s -> %s", from, to)
		from = to
	}
	a.State = from
}

func TestGenerationReadIsScopedToTheSubject(t *testing.T) {
	r := generationHarness(t)
	gens, attempts := r.gens, r.attempts
	ctx := context.Background()

	mine := seedGenerationAttempt(t, attempts, genSubject, nil, time.Now().UTC())
	theirs := seedGenerationAttempt(t, attempts, genOtherSubject, nil, time.Now().UTC())

	scope := billinggeneration.Scope{BillingSubjectID: genSubject, OrganizationID: uint(genOrgID)}

	got, err := gens.Get(ctx, scope, mine.ExecutionID)
	require.NoError(t, err)
	require.NotNil(t, got)
	require.Equal(t, mine.ExecutionID, got.ExecutionID)
	require.Equal(t, billinggeneration.StatusPending, got.Status,
		"admitted and unsettled is pending, and pending publishes no charge")
	require.Nil(t, got.Money.CustomerCharge)
	require.NotNil(t, got.Money.AuthorizedAmount, "the ceiling it was admitted under is visible")

	foreign, err := gens.Get(ctx, scope, theirs.ExecutionID)
	require.NoError(t, err)
	require.Nil(t, foreign,
		"another subject's generation must not resolve; the handler answers 404 on this nil")
}

func TestGenerationReadJoinsTheSettlementAndTheUsageRow(t *testing.T) {
	r := generationHarness(t)
	gens, attempts, resolutions, gdb := r.gens, r.attempts, r.resolutions, r.gdb
	ctx := context.Background()

	charge := decimal.RequireFromString("0.001234567891")
	rated := decimal.RequireFromString("0.002000000000")
	loss := rated.Sub(charge)

	a := seedGenerationAttemptWithCeiling(t, attempts, genSubject, nil, time.Now().UTC(), charge)
	execStr := a.ExecutionID.String()

	advance(t, attempts, a,
		billingcontract.AttemptAdmitted,
		billingcontract.AttemptDispatching)

	require.NoError(t, gdb.Exec(`
		INSERT INTO billing_attempt_providers
		    (execution_id, child_seq, provider_key, pricing_version, billable, outcome)
		VALUES (?, 0, 'primary-provider', 'pv-1', FALSE, 'failed')`, execStr).Error)
	require.NoError(t, gdb.Exec(`
		INSERT INTO billing_attempt_providers
		    (execution_id, child_seq, provider_key, provider_request_id, pricing_version,
		     evidence_kind, rated_actual_known, rated_actual, billable, outcome)
		VALUES (?, 1, 'serving-provider', 'req_upstream_1', 'pv-1',
		        'authoritative', TRUE, ?, TRUE, 'success')`, execStr, rated).Error)
	require.NoError(t, gdb.Exec(`
		INSERT INTO billing_attempt_providers
		    (execution_id, child_seq, provider_key, pricing_version, billable, outcome)
		VALUES (?, 2, 'late-failed-provider', 'pv-1', FALSE, 'failed')`, execStr).Error)

	advance(t, attempts, a,
		billingcontract.AttemptProviderAccepted,
		billingcontract.AttemptSettled)

	stored, err := attempts.Get(ctx, a.ExecutionID)
	require.NoError(t, err)
	require.NotNil(t, stored.ProviderFirstContactAt)
	contact := *stored.ProviderFirstContactAt
	settled := contact.Add(1500 * time.Millisecond)

	require.NoError(t, r.uow.Within(ctx, func(txCtx context.Context) error {
		if err := resolutions.Insert(txCtx, billingsettle.Resolution{
			ExecutionID:   a.ExecutionID,
			ChargeEventID: a.ChargeEventID,
			Kind:          billingcontract.ResolutionCapture,
			Money: billingsettle.Money{
				RatedActualKnown: true,
				RatedActual:      rated,
				CustomerCharge:   charge,
				AuthorizedAmount: *a.AuthorizedAmount,
				LossKind:         billingcontract.LossRealized,
				LossAmount:       loss,
			},
			Currency:                "USD",
			PricingVersion:          "pv-1",
			SettlementPolicyVersion: "bm-v1",
			FenceToken:              1,
			OperationEpoch:          time.Now().UTC(),
			OccurredAt:              time.Now().UTC(),
		}); err != nil {
			return err
		}
		return r.db.GetTx(txCtx).Exec(`
			INSERT INTO token_usage (user_id, organization_id, model, provider, routing_target,
			                         prompt_tokens, completion_tokens, total_tokens,
			                         cache_read_tokens, cache_creation_tokens,
			                         estimated_cost_usd, execution_id, stream, settled_at, created_at)
			VALUES ('7', ?, 'vendor/model', 'openai', 'vendor/model-upstream',
			        100, 50, 150, 3, 4, ?, ?, TRUE, ?, ?)`,
			genOrgID, charge, execStr, settled, contact).Error
	}))

	got, err := gens.Get(ctx, billinggeneration.Scope{
		BillingSubjectID: genSubject, OrganizationID: uint(genOrgID),
	}, a.ExecutionID)
	require.NoError(t, err)
	require.NotNil(t, got)

	require.Equal(t, billinggeneration.StatusFinal, got.Status)
	require.Equal(t, string(billingcontract.ResolutionCapture), got.Resolution)
	require.NotNil(t, got.Money.CustomerCharge)
	require.True(t, charge.Equal(*got.Money.CustomerCharge),
		"the charge is the settlement's customer_charge; got %v", got.Money.CustomerCharge)
	require.NotNil(t, got.Money.RatedActual)
	require.True(t, rated.Equal(*got.Money.RatedActual))
	require.True(t, got.Money.RatedActual.GreaterThan(*got.Money.CustomerCharge),
		"a capped capture's rated cost EXCEEDS its charge; the two must not be collapsed")

	require.NotNil(t, got.Usage)
	require.Equal(t, 100, got.Usage.PromptTokens)
	require.Equal(t, 50, got.Usage.CompletionTokens)
	require.Equal(t, 3, got.Usage.CacheReadTokens)
	require.Equal(t, 4, got.Usage.CacheWriteTokens)
	require.Equal(t, "vendor/model", got.Model)
	require.Equal(t, "vendor/model-upstream", got.RoutingTarget)
	require.True(t, got.Streamed)

	require.Equal(t, "serving-provider", got.ServingProvider)
	require.Equal(t, "req_upstream_1", got.ProviderRequestID)

	require.NotNil(t, got.LatencyMs)
	require.Equal(t, int64(1500), *got.LatencyMs)
}

func TestAnUnbilledGenerationIsReachableByOrganization(t *testing.T) {
	r := generationHarness(t)
	gens, gdb := r.gens, r.gdb
	ctx := context.Background()

	execID := uuid.New()
	require.NoError(t, gdb.Exec(`
		INSERT INTO token_usage (user_id, organization_id, model, provider,
		                         prompt_tokens, completion_tokens, total_tokens,
		                         estimated_cost_usd, execution_id, created_at)
		VALUES ('7', ?, 'vendor/model', 'openai', 10, 20, 30, 0.5, ?, now())`,
		genOrgID, execID.String()).Error)

	got, err := gens.Get(ctx, billinggeneration.Scope{OrganizationID: uint(genOrgID)}, execID)
	require.NoError(t, err)
	require.NotNil(t, got, "a request billing never admitted still has a generation record")
	require.Equal(t, billinggeneration.StatusNotBilled, got.Status)
	require.Nil(t, got.Money.CustomerCharge, "there is no charge to publish")
	require.NotNil(t, got.Usage)
	require.Equal(t, 30, got.Usage.TotalTokens)

	foreign, err := gens.Get(ctx, billinggeneration.Scope{OrganizationID: 1}, execID)
	require.NoError(t, err)
	require.Nil(t, foreign)
}

func TestAForeignAttemptIsNotReachableThroughTheUsageRow(t *testing.T) {
	r := generationHarness(t)
	gens, attempts, gdb := r.gens, r.attempts, r.gdb
	ctx := context.Background()

	theirs := seedGenerationAttempt(t, attempts, genOtherSubject, nil, time.Now().UTC())
	require.NoError(t, gdb.Exec(`
		INSERT INTO token_usage (user_id, organization_id, model, provider,
		                         prompt_tokens, completion_tokens, total_tokens,
		                         estimated_cost_usd, execution_id, created_at)
		VALUES ('7', ?, 'vendor/model', 'openai', 10, 20, 30, 0.5, ?, now())`,
		genOrgID, theirs.ExecutionID.String()).Error)

	got, err := gens.Get(ctx, billinggeneration.Scope{
		BillingSubjectID: genSubject, OrganizationID: uint(genOrgID),
	}, theirs.ExecutionID)
	require.NoError(t, err)
	require.Nil(t, got,
		"an attempt owned by another subject must not become readable through a "+
			"usage row that happens to carry this organization id")

	got, err = gens.Get(ctx, billinggeneration.Scope{OrganizationID: uint(genOrgID)},
		theirs.ExecutionID)
	require.NoError(t, err)
	require.Nil(t, got)
}

func TestListByClientRequestIDIsScopedOrderedAndBounded(t *testing.T) {
	r := generationHarness(t)
	gens, attempts := r.gens, r.attempts
	ctx := context.Background()

	crid := "retry-loop-7"
	base := time.Now().UTC().Add(-time.Hour)
	older := seedGenerationAttempt(t, attempts, genSubject, &crid, base)
	newer := seedGenerationAttempt(t, attempts, genSubject, &crid, base.Add(time.Minute))
	seedGenerationAttempt(t, attempts, genOtherSubject, &crid, base.Add(2*time.Minute))
	other := "something-else"
	seedGenerationAttempt(t, attempts, genSubject, &other, base.Add(3*time.Minute))

	scope := billinggeneration.Scope{BillingSubjectID: genSubject, OrganizationID: uint(genOrgID)}

	list, err := gens.ListByClientRequestID(ctx, scope, crid, 50)
	require.NoError(t, err)
	require.Len(t, list, 2, "one subject's matches only")
	require.Equal(t, newer.ExecutionID, list[0].ExecutionID, "newest first")
	require.Equal(t, older.ExecutionID, list[1].ExecutionID)
	require.NotNil(t, list[0].ClientRequestID)
	require.Equal(t, crid, *list[0].ClientRequestID)

	page, err := gens.ListByClientRequestID(ctx, scope, crid, 1)
	require.NoError(t, err)
	require.Len(t, page, 1)
	require.Equal(t, newer.ExecutionID, page[0].ExecutionID)

	none, err := gens.ListByClientRequestID(ctx, billinggeneration.Scope{}, crid, 50)
	require.NoError(t, err)
	require.Empty(t, none)
}

func TestACancelledAttemptReportsCancelled(t *testing.T) {
	r := generationHarness(t)
	gens, attempts := r.gens, r.attempts
	ctx := context.Background()

	a := seedGenerationAttempt(t, attempts, genSubject, nil, time.Now().UTC())
	advance(t, attempts, a, billingcontract.AttemptCancelled)

	got, err := gens.Get(ctx, billinggeneration.Scope{
		BillingSubjectID: genSubject, OrganizationID: uint(genOrgID),
	}, a.ExecutionID)
	require.NoError(t, err)
	require.NotNil(t, got)
	require.Equal(t, billinggeneration.StatusCancelled, got.Status)
	require.Nil(t, got.Usage, "a request no provider saw produced no usage row")
}

func TestAShadowGenerationPublishesNoCharge(t *testing.T) {
	r := generationHarness(t)
	gens, attempts, resolutions := r.gens, r.attempts, r.resolutions
	ctx := context.Background()

	now := time.Now().UTC()
	a := &billingattempt.Attempt{
		ExecutionID:             uuid.New(),
		ChargeEventID:           nil,
		BillingSubjectID:        genSubject,
		CredentialID:            "key_test",
		AdmissionKind:           billingcontract.AdmissionShadow,
		BillingMode:             billingattempt.ModeShadow,
		ActivationEpoch:         1,
		AuthorizedAmount:        nil,
		Currency:                "USD",
		RouteProducer:           billingroute.ProducerChatCompletions,
		PricingVersion:          "pv-1",
		SettlementPolicyVersion: "bm-v1",
		State:                   billingcontract.AttemptLimitReserved,
		StateChangedAt:          now,
		CreatedAt:               now,
		UpdatedAt:               now,
	}
	require.NoError(t, attempts.Insert(ctx, a))

	advance(t, attempts, a,
		billingcontract.AttemptAdmitted,
		billingcontract.AttemptDispatching,
		billingcontract.AttemptProviderAccepted,
		billingcontract.AttemptSettled)

	zero := decimal.Zero
	execStr := a.ExecutionID.String()
	require.NoError(t, r.uow.Within(ctx, func(txCtx context.Context) error {
		if err := resolutions.Insert(txCtx, billingsettle.Resolution{
			ExecutionID:   a.ExecutionID,
			ChargeEventID: nil,
			Kind:          billingcontract.ResolutionShadowObservation,
			Money: billingsettle.Money{
				RatedActualKnown: true,
				EvidenceKind:     billingcontract.EvidenceAuthoritative,
				RatedActual:      decimal.RequireFromString("0.002000000000"),
				CustomerCharge:   zero,
				AuthorizedAmount: zero,
				LossKind:         billingcontract.LossNone,
			},
			Currency:                "USD",
			PricingVersion:          "pv-1",
			SettlementPolicyVersion: "bm-v1",
			FenceToken:              1,
			OperationEpoch:          time.Now().UTC(),
			OccurredAt:              time.Now().UTC(),
		}); err != nil {
			return err
		}
		return r.db.GetTx(txCtx).Exec(`
			INSERT INTO token_usage (user_id, organization_id, model, provider,
			                         prompt_tokens, completion_tokens, total_tokens,
			                         estimated_cost_usd, execution_id, settled_at, created_at)
			VALUES ('7', ?, 'vendor/model', 'openai', 10, 20, 30, ?, ?, ?, ?)`,
			genOrgID, zero, execStr, now, now).Error
	}))

	got, err := gens.Get(ctx, billinggeneration.Scope{
		BillingSubjectID: genSubject, OrganizationID: uint(genOrgID),
	}, a.ExecutionID)
	require.NoError(t, err)
	require.NotNil(t, got)

	require.Equal(t, billinggeneration.StatusNotBilled, got.Status,
		"a shadow admission is never debited")
	require.Nil(t, got.Money.CustomerCharge,
		"a shadow generation must publish NO charge: rendering the structural zero "+
			"contradicts billing_status=not_billed in the same object, and a rendered "+
			"zero is a claim rather than a silence")
}
