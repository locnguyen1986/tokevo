package migrationtest

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"tokevo/contract/billingcontract"
	"tokevo/core/internal/domain/billing/billingattempt"
	"tokevo/core/internal/domain/billing/billingcharge"
	"tokevo/core/internal/domain/billing/billingroute"
	"tokevo/core/internal/infra/billing"
	"tokevo/core/internal/infra/database/repository/billing/billingattemptrepo"
	"tokevo/core/internal/infra/database/repository/billing/billingchargerepo"
	"tokevo/core/internal/infra/database/transaction"
)

func chargeHarness(t *testing.T) (
	*billingchargerepo.PostgresRepository,
	*billingattemptrepo.PostgresRepository,
	*billing.UnitOfWork,
	*gorm.DB,
) {
	t.Helper()
	h := New(t)
	h.MigrateTo(t, baselineVersion)

	gdb, err := gorm.Open(postgres.Open(BoundDSN(t)), &gorm.Config{})
	require.NoError(t, err)

	txDB := transaction.NewDatabase(gdb)
	return billingchargerepo.NewPostgresRepository(txDB),
		billingattemptrepo.NewPostgresRepository(txDB),
		billing.NewUnitOfWork(txDB), gdb
}

func seedSettledAttempt(t *testing.T, attempts *billingattemptrepo.PostgresRepository,
	uow *billing.UnitOfWork) *billingattempt.Attempt {
	t.Helper()
	charge := uuid.New()
	now := time.Now().UTC()
	a := &billingattempt.Attempt{
		ExecutionID:             uuid.New(),
		ChargeEventID:           &charge,
		BillingSubjectID:        "org_00000000000000ab",
		CredentialID:            "key_test",
		AdmissionKind:           billingcontract.AdmissionCreditAuthorized,
		BillingMode:             billingattempt.ModeEnforced,
		ActivationEpoch:         1,
		Currency:                "USD",
		RouteProducer:           billingroute.ProducerChatCompletions,
		PricingVersion:          "pv-1",
		SettlementPolicyVersion: "bm-v1",
		State:                   billingcontract.AttemptLimitReserved,
		StateChangedAt:          now,
		CreatedAt:               now,
		UpdatedAt:               now,
	}
	require.NoError(t, uow.Within(context.Background(), func(ctx context.Context) error {
		return attempts.Insert(ctx, a)
	}))
	return a
}

func envelopeRow(a *billingattempt.Attempt, created time.Time) billingcharge.Row {
	return billingcharge.Row{
		ExecutionID:      a.ExecutionID,
		ChargeEventID:    *a.ChargeEventID,
		BillingSubjectID: a.BillingSubjectID,
		Resolution:       billingcontract.ResolutionCapture,
		FenceToken:       1,
		Envelope: billingcharge.Envelope{
			Version:          billingcharge.EnvelopeVersion,
			ChargeEventID:    a.ChargeEventID.String(),
			ExecutionID:      a.ExecutionID.String(),
			Currency:         "USD",
			Resolution:       string(billingcontract.ResolutionCapture),
			RatedActualKnown: true,
			RatedActual:      "1.000000000000",
			CustomerCharge:   "1.000000000000",
			AuthorizedAmount: "2.000000000000",
			LossKind:         string(billingcontract.LossNone),
			LossAmount:       "0.000000000000",
			LossEstimate:     "0.000000000000",
			ExposureBound:    "0.000000000000",
			FenceToken:       1,
			OperationEpoch:   created,
			OccurredAt:       created,
			OpID:             uuid.New().String(),
		},
		NextAttemptAt: created,
		CreatedAt:     created,
	}
}

func TestChargeOutbox_AppendRoundTripsTheEnvelopeExactly(t *testing.T) {
	outbox, attempts, uow, _ := chargeHarness(t)
	ctx := context.Background()
	a := seedSettledAttempt(t, attempts, uow)
	created := time.Now().UTC().Truncate(time.Microsecond)
	row := envelopeRow(a, created)

	require.NoError(t, uow.Within(ctx, func(ctx context.Context) error {
		return outbox.Append(ctx, row)
	}))

	got, err := outbox.Get(ctx, a.ExecutionID)
	require.NoError(t, err)
	require.NotNil(t, got)
	require.Equal(t, row.Envelope.OpID, got.Envelope.OpID)
	require.Equal(t, row.Envelope.CustomerCharge, got.Envelope.CustomerCharge,
		"amounts are decimal STRINGS at the canonical scale; a value re-rendered on the "+
			"way out would make a redelivery divergent and page (AZ-13)")
	require.Equal(t, row.FenceToken, got.FenceToken)
	require.True(t, got.Envelope.OccurredAt.Equal(created),
		"occurred_at is the SENDER's own timestamp, stored rather than re-derived")
	require.NoError(t, got.Validate())

	err = uow.Within(ctx, func(ctx context.Context) error { return outbox.Append(ctx, row) })
	require.ErrorIs(t, err, billingcharge.ErrAlreadyQueued)
}

func TestChargeOutbox_TwoConcurrentClaimsNeverOverlap(t *testing.T) {
	outbox, attempts, uow, _ := chargeHarness(t)
	ctx := context.Background()
	now := time.Now().UTC()

	const rows = 6
	for i := 0; i < rows; i++ {
		a := seedSettledAttempt(t, attempts, uow)
		row := envelopeRow(a, now.Add(-time.Minute))
		require.NoError(t, uow.Within(ctx, func(ctx context.Context) error {
			return outbox.Append(ctx, row)
		}))
	}

	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		claimed = map[uuid.UUID]string{}
		dupes   []uuid.UUID
	)
	for _, owner := range []string{"worker-A", "worker-B", "worker-C"} {
		wg.Add(1)
		go func(owner string) {
			defer wg.Done()
			batch, err := outbox.ClaimBatch(ctx, owner, now, now.Add(2*time.Minute), rows)
			if err != nil {
				t.Errorf("%s: %v", owner, err)
				return
			}
			mu.Lock()
			defer mu.Unlock()
			for _, row := range batch {
				if prev, ok := claimed[row.ExecutionID]; ok {
					dupes = append(dupes, row.ExecutionID)
					t.Errorf("%s claimed a row already held by %s", owner, prev)
					continue
				}
				claimed[row.ExecutionID] = owner
			}
		}(owner)
	}
	wg.Wait()

	require.Empty(t, dupes, "two workers claimed the same envelope, so billing would receive "+
		"the same resolution twice from two senders")
	require.Len(t, claimed, rows, "every due row must be claimed by exactly one worker")
}

func TestChargeOutbox_AFencedWriteMatchesZeroRows(t *testing.T) {
	outbox, attempts, uow, _ := chargeHarness(t)
	ctx := context.Background()
	now := time.Now().UTC()

	a := seedSettledAttempt(t, attempts, uow)
	require.NoError(t, uow.Within(ctx, func(ctx context.Context) error {
		return outbox.Append(ctx, envelopeRow(a, now.Add(-time.Minute)))
	}))

	first, err := outbox.ClaimBatch(ctx, "worker-A", now, now.Add(time.Second), 10)
	require.NoError(t, err)
	require.Len(t, first, 1)
	staleGen := first[0].ClaimGeneration

	later := now.Add(2 * time.Second)
	second, err := outbox.ClaimBatch(ctx, "worker-B", later, later.Add(time.Minute), 10)
	require.NoError(t, err)
	require.Len(t, second, 1)
	require.Greater(t, second[0].ClaimGeneration, staleGen,
		"a re-claim must raise the generation, or the stale worker's write still matches")

	for _, tc := range []struct {
		name string
		call func() (bool, error)
	}{
		{"MarkDelivered", func() (bool, error) {
			return outbox.MarkDelivered(ctx, a.ExecutionID, staleGen, later)
		}},
		{"RecordFailure", func() (bool, error) {
			return outbox.RecordFailure(ctx, a.ExecutionID, staleGen, "503", later.Add(time.Minute))
		}},
		{"DeadLetter", func() (bool, error) {
			return outbox.DeadLetter(ctx, a.ExecutionID, staleGen, "gave up", later)
		}},
	} {
		t.Run(tc.name+" under a stale generation", func(t *testing.T) {
			ok, err := tc.call()
			require.NoError(t, err)
			require.False(t, ok, "%s must match zero rows under a generation the row no "+
				"longer carries", tc.name)
		})
	}

	ok, err := outbox.MarkDelivered(ctx, a.ExecutionID, second[0].ClaimGeneration, later)
	require.NoError(t, err)
	require.True(t, ok)
}

func TestChargeOutbox_ADeliveredRowIsTerminal(t *testing.T) {
	outbox, attempts, uow, _ := chargeHarness(t)
	ctx := context.Background()
	now := time.Now().UTC()

	a := seedSettledAttempt(t, attempts, uow)
	require.NoError(t, uow.Within(ctx, func(ctx context.Context) error {
		return outbox.Append(ctx, envelopeRow(a, now.Add(-time.Minute)))
	}))
	batch, err := outbox.ClaimBatch(ctx, "worker-A", now, now.Add(time.Minute), 10)
	require.NoError(t, err)
	require.Len(t, batch, 1)

	ok, err := outbox.MarkDelivered(ctx, a.ExecutionID, batch[0].ClaimGeneration, now)
	require.NoError(t, err)
	require.True(t, ok)

	ok, err = outbox.MarkDelivered(ctx, a.ExecutionID, batch[0].ClaimGeneration, now)
	require.NoError(t, err)
	require.False(t, ok)

	again, err := outbox.ClaimBatch(ctx, "worker-A", now.Add(time.Hour),
		now.Add(2*time.Hour), 10)
	require.NoError(t, err)
	require.Empty(t, again)

	pending, err := outbox.PendingCount(ctx)
	require.NoError(t, err)
	require.Zero(t, pending)
}

func TestChargeOutbox_DeadLetterAndRedriveRoundTrip(t *testing.T) {
	outbox, attempts, uow, _ := chargeHarness(t)
	ctx := context.Background()
	now := time.Now().UTC()

	a := seedSettledAttempt(t, attempts, uow)
	require.NoError(t, uow.Within(ctx, func(ctx context.Context) error {
		return outbox.Append(ctx, envelopeRow(a, now.Add(-time.Minute)))
	}))
	batch, err := outbox.ClaimBatch(ctx, "worker-A", now, now.Add(time.Minute), 10)
	require.NoError(t, err)

	ok, err := outbox.DeadLetter(ctx, a.ExecutionID, batch[0].ClaimGeneration,
		"billing refused twelve times", now)
	require.NoError(t, err)
	require.True(t, ok)

	dlq, err := outbox.DeadLetterCount(ctx)
	require.NoError(t, err)
	require.Equal(t, int64(1), dlq)

	none, err := outbox.ClaimBatch(ctx, "worker-A", now.Add(time.Hour), now.Add(2*time.Hour), 10)
	require.NoError(t, err)
	require.Empty(t, none)

	pending, err := outbox.PendingCount(ctx)
	require.NoError(t, err)
	require.Equal(t, int64(0), pending,
		"PendingCount is the DISPATCHABLE backlog; the DLQ is counted separately because "+
			"the remedies differ")

	requeued, err := outbox.Requeue(ctx, a.ExecutionID, now.Add(time.Hour))
	require.NoError(t, err)
	require.True(t, requeued)

	after, err := outbox.Get(ctx, a.ExecutionID)
	require.NoError(t, err)
	require.Nil(t, after.DeadLetteredAt)
	require.Zero(t, after.Attempts, "a redrive resets the schedule; the audit row is what "+
		"remembers that it was parked")

	back, err := outbox.ClaimBatch(ctx, "worker-A", now.Add(2*time.Hour),
		now.Add(3*time.Hour), 10)
	require.NoError(t, err)
	require.Len(t, back, 1)
}

func TestChargeOutbox_TheLagSLOSeesBothNumbers(t *testing.T) {
	outbox, attempts, uow, _ := chargeHarness(t)
	ctx := context.Background()
	now := time.Now().UTC()

	old := seedSettledAttempt(t, attempts, uow)
	oldRow := envelopeRow(old, now.Add(-3*time.Hour))
	oldRow.NextAttemptAt = now.Add(time.Hour)
	require.NoError(t, uow.Within(ctx, func(ctx context.Context) error {
		return outbox.Append(ctx, oldRow)
	}))

	young := seedSettledAttempt(t, attempts, uow)
	require.NoError(t, uow.Within(ctx, func(ctx context.Context) error {
		return outbox.Append(ctx, envelopeRow(young, now))
	}))

	pending, err := outbox.PendingCount(ctx)
	require.NoError(t, err)
	require.Equal(t, int64(2), pending)

	age, err := outbox.OldestPendingAge(ctx, now)
	require.NoError(t, err)
	require.GreaterOrEqual(t, age, 3*time.Hour,
		"the oldest pending age must see a row that is not due yet")
}

func TestChargeOutbox_AnUndecodableStoredEnvelopeIsParkedRatherThanSkipped(t *testing.T) {
	outbox, attempts, uow, gdb := chargeHarness(t)
	ctx := context.Background()
	now := time.Now().UTC()

	a := seedSettledAttempt(t, attempts, uow)
	require.NoError(t, uow.Within(ctx, func(ctx context.Context) error {
		return outbox.Append(ctx, envelopeRow(a, now.Add(-time.Minute)))
	}))

	require.NoError(t, gdb.Exec(`ALTER TABLE billing_charge_outbox DISABLE TRIGGER trg_billing_charge_outbox_envelope_immutable`).Error)
	require.NoError(t, gdb.Exec(
		`UPDATE billing_charge_outbox SET envelope = '{"v":99}'::jsonb WHERE execution_id = ?`,
		a.ExecutionID).Error)
	require.NoError(t, gdb.Exec(`ALTER TABLE billing_charge_outbox ENABLE TRIGGER trg_billing_charge_outbox_envelope_immutable`).Error)

	batch, err := outbox.ClaimBatch(ctx, "worker-A", now, now.Add(time.Minute), 10)
	require.NoError(t, err)
	require.Empty(t, batch, "the undecodable row must not be handed to the dispatcher")

	dlq, err := outbox.DeadLetterCount(ctx)
	require.NoError(t, err)
	require.Equal(t, int64(1), dlq)

	row, err := outbox.Get(ctx, a.ExecutionID)
	require.Error(t, err)
	require.Nil(t, row)
}
