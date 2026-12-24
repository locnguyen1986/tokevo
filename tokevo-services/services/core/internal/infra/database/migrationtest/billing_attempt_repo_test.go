package migrationtest

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"tokevo/contract/billingcontract"
	"tokevo/core/internal/domain/billing/billingattempt"
	"tokevo/core/internal/domain/billing/billingroute"
	"tokevo/core/internal/infra/billing"
	"tokevo/core/internal/infra/database/repository/billing/billingattemptrepo"
	"tokevo/core/internal/infra/database/transaction"
)

func repoHarness(t *testing.T) (*billingattemptrepo.PostgresRepository, *billing.UnitOfWork, *gorm.DB) {
	t.Helper()
	h := New(t)
	h.MigrateTo(t, baselineVersion)

	gdb, err := gorm.Open(postgres.Open(BoundDSN(t)), &gorm.Config{})
	require.NoError(t, err)

	txDB := transaction.NewDatabase(gdb)
	return billingattemptrepo.NewPostgresRepository(txDB), billing.NewUnitOfWork(txDB), gdb
}

func seedRepoAttempt(t *testing.T, repo *billingattemptrepo.PostgresRepository, uow *billing.UnitOfWork) *billingattempt.Attempt {
	t.Helper()
	charge := uuid.New()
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
		StateChangedAt:          time.Now().UTC(),
		CreatedAt:               time.Now().UTC(),
		UpdatedAt:               time.Now().UTC(),
	}
	require.NoError(t, uow.Within(context.Background(), func(ctx context.Context) error {
		return repo.Insert(ctx, a)
	}))

	return a
}

func TestAppendProvider_SerialisesSequentialFallbacks(t *testing.T) {
	repo, uow, _ := repoHarness(t)
	a := seedRepoAttempt(t, repo, uow)
	walkTo(t, repo, a, billingcontract.AttemptDispatching)
	ctx := context.Background()

	const fallbacks = 6
	for i := 0; i < fallbacks; i++ {
		key := uuid.New()
		var seq int
		require.NoError(t, uow.Within(ctx, func(txCtx context.Context) error {
			var err error
			seq, err = repo.AppendProvider(txCtx, &billingattempt.ProviderAttempt{
				ExecutionID:    a.ExecutionID,
				State:          billingattempt.ProviderDispatching,
				RequestKey:     &key,
				ProviderKey:    "provider-" + string(rune('a'+i)),
				PricingVersion: "pv-1",
				StartedAt:      time.Now().UTC(),
			})
			return err
		}))
		require.Equal(t, i, seq, "child_seq must advance by one per interaction")
		require.NoError(t, repo.RecordProviderOutcome(ctx, billingattempt.ProviderOutcome{
			ExecutionID: a.ExecutionID, ChildSeq: seq,
			State: billingattempt.ProviderFailed, Outcome: "provider down", At: time.Now().UTC(),
		}))
	}

	kids, err := repo.ListProviders(ctx, a.ExecutionID)
	require.NoError(t, err)
	require.Len(t, kids, fallbacks, "every provider contacted must keep its evidence (AT-39)")

	seen := map[int]bool{}
	for _, k := range kids {
		require.False(t, seen[k.ChildSeq], "child_seq %d appeared twice", k.ChildSeq)
		seen[k.ChildSeq] = true
	}
	for i := 0; i < fallbacks; i++ {
		require.True(t, seen[i], "child_seq %d is missing, so a fallback's evidence was lost", i)
	}
}

func TestAppendProvider_RefusesASecondSimultaneousInteraction(t *testing.T) {
	repo, uow, _ := repoHarness(t)
	a := seedRepoAttempt(t, repo, uow)
	walkTo(t, repo, a, billingcontract.AttemptDispatching)

	const appenders = 6
	var wg sync.WaitGroup
	errs := make([]error, appenders)

	for i := 0; i < appenders; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			key := uuid.New()
			errs[i] = uow.Within(context.Background(), func(ctx context.Context) error {
				_, err := repo.AppendProvider(ctx, &billingattempt.ProviderAttempt{
					ExecutionID:    a.ExecutionID,
					State:          billingattempt.ProviderDispatching,
					RequestKey:     &key,
					ProviderKey:    "provider-" + string(rune('a'+i)),
					PricingVersion: "pv-1",
					StartedAt:      time.Now().UTC(),
				})
				return err
			})
		}(i)
	}
	wg.Wait()

	won := 0
	for _, err := range errs {
		if err == nil {
			won++
			continue
		}
		require.Contains(t, err.Error(), "uq_billing_attempt_providers_one_in_flight",
			"a loser must be refused by the in-flight rule, not by an accidental collision")
	}
	require.Equal(t, 1, won, "exactly one interaction may be in flight for one attempt")

	kids, err := repo.ListProviders(context.Background(), a.ExecutionID)
	require.NoError(t, err)
	require.Len(t, kids, 1, "the losers must leave no child behind")
	require.Equal(t, billingattempt.ProviderDispatching, kids[0].State)
}

func TestClaimStaleProviderCall_HasExactlyOneWinner(t *testing.T) {
	repo, uow, _ := repoHarness(t)
	ctx := context.Background()
	a := seedRepoAttempt(t, repo, uow)
	walkTo(t, repo, a, billingcontract.AttemptDispatching)

	key := uuid.New()
	opened := time.Now().UTC()
	expired := opened.Add(-time.Minute)
	require.NoError(t, uow.Within(ctx, func(txCtx context.Context) error {
		_, err := repo.AppendProvider(txCtx, &billingattempt.ProviderAttempt{
			ExecutionID:    a.ExecutionID,
			State:          billingattempt.ProviderDispatching,
			RequestKey:     &key,
			ProviderKey:    "anthropic",
			PricingVersion: "pv-1",
			StartedAt:      opened.Add(-2 * time.Minute),
			CallLeaseUntil: &expired,
			CallOwner:      ptrOf("worker-0"),
		})
		return err
	}))

	const retriers = 6
	var wg sync.WaitGroup
	won := make([]bool, retriers)
	errs := make([]error, retriers)
	for i := 0; i < retriers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			claimed, ok, err := repo.ClaimStaleProviderCall(ctx, billingattempt.ProviderCallClaim{
				ExecutionID: a.ExecutionID,
				ProviderKey: "anthropic",
				OwnerID:     "worker-" + string(rune('a'+i)),
				Now:         time.Now(),
				Lease:       time.Minute,
			})
			errs[i], won[i] = err, ok
			if ok {
				require.NotNil(t, claimed)
				require.Equal(t, key, *claimed.RequestKey,
					"the winner must be handed the key committed before the FIRST call")
			}
		}(i)
	}
	wg.Wait()

	winners := 0
	for i, ok := range won {
		require.NoError(t, errs[i])
		if ok {
			winners++
		}
	}
	require.Equal(t, 1, winners,
		"exactly one retrier may resume the call; more would be duplicate generations at a "+
			"provider without request idempotency, and their racing annotations would strand an "+
			"attempt whose provider answered")

	kids, err := repo.ListProviders(ctx, a.ExecutionID)
	require.NoError(t, err)
	require.Len(t, kids, 1)
	require.NotNil(t, kids[0].CallLeaseUntil)
	require.True(t, kids[0].CallLeaseUntil.After(time.Now()),
		"a takeover that did not refresh the lease would leave the call immediately takeable "+
			"again, so the exclusion would mean nothing")
	require.NotNil(t, kids[0].CallOwner)
	require.NotEqual(t, "worker-0", *kids[0].CallOwner, "ownership moves to the winner")

	_, ok, err := repo.ClaimStaleProviderCall(ctx, billingattempt.ProviderCallClaim{
		ExecutionID: a.ExecutionID, ProviderKey: "anthropic",
		OwnerID: "worker-late", Now: time.Now(), Lease: time.Minute,
	})
	require.NoError(t, err)
	require.False(t, ok)
}

func TestClaimStaleProviderCall_RefusesWhatIsNotResumable(t *testing.T) {
	repo, uow, _ := repoHarness(t)
	ctx := context.Background()

	open := func(t *testing.T, withKey bool) *billingattempt.Attempt {
		t.Helper()
		a := seedRepoAttempt(t, repo, uow)
		walkTo(t, repo, a, billingcontract.AttemptDispatching)
		expired := time.Now().UTC().Add(-time.Minute)
		child := &billingattempt.ProviderAttempt{
			ExecutionID:    a.ExecutionID,
			State:          billingattempt.ProviderDispatching,
			ProviderKey:    "anthropic",
			PricingVersion: "pv-1",
			StartedAt:      time.Now().UTC().Add(-2 * time.Minute),
			CallLeaseUntil: &expired,
		}
		if withKey {
			key := uuid.New()
			child.RequestKey = &key
		}
		require.NoError(t, uow.Within(ctx, func(txCtx context.Context) error {
			_, err := repo.AppendProvider(txCtx, child)
			return err
		}))
		return a
	}
	claim := func(a *billingattempt.Attempt, provider string) bool {
		_, ok, err := repo.ClaimStaleProviderCall(ctx, billingattempt.ProviderCallClaim{
			ExecutionID: a.ExecutionID, ProviderKey: provider,
			OwnerID: "worker-1", Now: time.Now(), Lease: time.Minute,
		})
		require.NoError(t, err)
		return ok
	}

	t.Run("a different provider", func(t *testing.T) {
		a := open(t, true)
		require.False(t, claim(a, "openai"),
			"the child's request key was minted for anthropic; resuming it as openai would file "+
				"openai's request id against anthropic's evidence")
		require.True(t, claim(a, "anthropic"), "and the right provider still wins")
	})

	t.Run("a resolved interaction", func(t *testing.T) {
		a := open(t, true)
		require.NoError(t, repo.RecordProviderOutcome(ctx, billingattempt.ProviderOutcome{
			ExecutionID: a.ExecutionID, ChildSeq: 0,
			State: billingattempt.ProviderAccepted, At: time.Now(),
		}))
		require.False(t, claim(a, "anthropic"),
			"a resolved child's outcome is recorded; calling the provider again under its key "+
				"would be a second interaction wearing the first one's identity")
	})

	t.Run("no request key", func(t *testing.T) {
		a := open(t, false)
		require.False(t, claim(a, "anthropic"),
			"with no committed key there is nothing to present that keeps the provider from "+
				"billing the generation twice")
	})

	t.Run("no unresolved child at all", func(t *testing.T) {
		a := seedRepoAttempt(t, repo, uow)
		walkTo(t, repo, a, billingcontract.AttemptDispatching)
		require.False(t, claim(a, "anthropic"))
	})
}

func ptrOf[T any](v T) *T { return &v }

func TestAppendProvider_ValidatesTheLockedParentState(t *testing.T) {
	repo, uow, gdb := repoHarness(t)
	ctx := context.Background()

	for _, state := range []billingcontract.AttemptState{
		billingcontract.AttemptLimitReserved,
		billingcontract.AttemptUncertain,
		billingcontract.AttemptSettling,
	} {
		a := seedRepoAttempt(t, repo, uow)
		walkTo(t, repo, a, state)

		err := uow.Within(ctx, func(txCtx context.Context) error {
			key := uuid.New()
			_, appendErr := repo.AppendProvider(txCtx, &billingattempt.ProviderAttempt{
				ExecutionID:    a.ExecutionID,
				State:          billingattempt.ProviderDispatching,
				RequestKey:     &key,
				ProviderKey:    "anthropic",
				PricingVersion: "pv-1",
				StartedAt:      time.Now().UTC(),
			})
			return appendErr
		})
		require.ErrorIs(t, err, billingattempt.ErrStateConflict,
			"%s must not gain a provider child", state)
		require.Contains(t, err.Error(), "admits no provider child")
	}

	for _, state := range []billingcontract.AttemptState{
		billingcontract.AttemptAdmitted,
		billingcontract.AttemptDispatching,
		billingcontract.AttemptProviderAccepted,
	} {
		a := seedRepoAttempt(t, repo, uow)
		walkTo(t, repo, a, state)
		key := uuid.New()
		require.NoError(t, uow.Within(ctx, func(txCtx context.Context) error {
			_, appendErr := repo.AppendProvider(txCtx, &billingattempt.ProviderAttempt{
				ExecutionID:    a.ExecutionID,
				State:          billingattempt.ProviderDispatching,
				RequestKey:     &key,
				ProviderKey:    "anthropic",
				PricingVersion: "pv-1",
				StartedAt:      time.Now().UTC(),
			})
			return appendErr
		}), "%s must admit a provider child", state)
	}

	a := seedRepoAttempt(t, repo, uow)
	walkTo(t, repo, a, billingcontract.AttemptUncertain)
	err := gdb.Exec(`
		INSERT INTO billing_attempt_providers
		    (execution_id, child_seq, state, provider_request_key, provider_key,
		     pricing_version, pricing_snapshot, started_at)
		VALUES (?, 0, 'DISPATCHING', ?, 'anthropic', 'pv-1', '{}'::jsonb, now())`,
		a.ExecutionID, uuid.New()).Error
	require.Error(t, err)
	require.Contains(t, err.Error(), "admits no provider child")
}

func TestAppendProvider_RefusesOutsideATransaction(t *testing.T) {
	repo, uow, _ := repoHarness(t)
	a := seedRepoAttempt(t, repo, uow)

	_, err := repo.AppendProvider(context.Background(), &billingattempt.ProviderAttempt{
		ExecutionID:    a.ExecutionID,
		State:          billingattempt.ProviderDispatching,
		ProviderKey:    "anthropic",
		PricingVersion: "pv-1",
		StartedAt:      time.Now().UTC(),
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "must run inside a transaction")
}

func TestAppendProvider_RefusesAnOrphanChild(t *testing.T) {
	repo, uow, _ := repoHarness(t)

	err := uow.Within(context.Background(), func(ctx context.Context) error {
		_, appendErr := repo.AppendProvider(ctx, &billingattempt.ProviderAttempt{
			ExecutionID:    uuid.New(),
			State:          billingattempt.ProviderDispatching,
			ProviderKey:    "anthropic",
			PricingVersion: "pv-1",
			StartedAt:      time.Now().UTC(),
		})
		return appendErr
	})
	require.ErrorIs(t, err, billingattempt.ErrNotFound)
}

func TestClaimOneForCompensation_IsMutuallyExclusiveWithDispatch(t *testing.T) {
	repo, uow, _ := repoHarness(t)
	ctx := context.Background()
	claim := func(owner string, now time.Time) billingattempt.AttemptClaim {
		return billingattempt.AttemptClaim{OwnerID: owner, Now: now, Lease: time.Minute}
	}

	t.Run("claim first, then the dispatcher is refused", func(t *testing.T) {
		a := seedRepoAttempt(t, repo, uow)
		walkTo(t, repo, a, billingcontract.AttemptAdmitted)

		row, claimed, err := repo.ClaimOneForCompensation(ctx, a.ExecutionID, claim("handler-1", time.Now()))
		require.NoError(t, err)
		require.True(t, claimed, "the worker that owns a live admission may claim it immediately")
		require.True(t, row.CompensationClaimed())
		require.Equal(t, "handler-1", *row.CompensationOwner)
		claimedAt := *row.CompensationClaimedAt

		_, err = repo.Apply(ctx, billingattempt.Transition{
			ExecutionID:                a.ExecutionID,
			From:                       []billingcontract.AttemptState{billingcontract.AttemptAdmitted},
			To:                         billingcontract.AttemptDispatching,
			RequireNoCompensationClaim: true,
		})
		require.ErrorIs(t, err, billingattempt.ErrCompensationClaimed,
			"a dispatcher must be told it lost to a claim, not merely that its view is stale: "+
				"compensating in response would be irreversible money work on somebody else's attempt")
		require.ErrorIs(t, err, billingattempt.ErrStateConflict)

		row, claimed, err = repo.ClaimOneForCompensation(ctx, a.ExecutionID,
			claim("handler-2", time.Now().Add(time.Minute)))
		require.NoError(t, err)
		require.True(t, claimed)
		require.WithinDuration(t, claimedAt, *row.CompensationClaimedAt, time.Millisecond)
		require.Equal(t, "handler-1", *row.CompensationOwner)
	})

	t.Run("dispatch first, then the claim is refused", func(t *testing.T) {
		a := seedRepoAttempt(t, repo, uow)
		walkTo(t, repo, a, billingcontract.AttemptDispatching)

		row, claimed, err := repo.ClaimOneForCompensation(ctx, a.ExecutionID, claim("handler-1", time.Now()))
		require.NoError(t, err)
		require.False(t, claimed,
			"past DISPATCHING there is no cancellation path at all (AT-8), so the claim must not "+
				"be granted and no Cancel may follow")
		require.NotNil(t, row, "the row is still returned: the caller decides what is owed from it")
		require.Equal(t, billingcontract.AttemptDispatching, row.State)
		require.False(t, row.CompensationClaimed(), "and nothing was written")
	})

	t.Run("a terminal attempt is not claimable", func(t *testing.T) {
		a := seedRepoAttempt(t, repo, uow)
		walkTo(t, repo, a, billingcontract.AttemptAdmitted)
		_, err := repo.Apply(ctx, billingattempt.Transition{
			ExecutionID: a.ExecutionID,
			From:        []billingcontract.AttemptState{billingcontract.AttemptAdmitted},
			To:          billingcontract.AttemptCancelled,
		})
		require.NoError(t, err)

		row, claimed, err := repo.ClaimOneForCompensation(ctx, a.ExecutionID, claim("handler-1", time.Now()))
		require.NoError(t, err)
		require.False(t, claimed)
		require.Equal(t, billingcontract.AttemptCancelled, row.State)
	})

	t.Run("no row is crash point K0, not a failure", func(t *testing.T) {
		_, _, err := repo.ClaimOneForCompensation(ctx, uuid.New(), claim("handler-1", time.Now()))
		require.ErrorIs(t, err, billingattempt.ErrNotFound,
			"nothing was ever committed, so nothing is owed — the caller must be able to tell "+
				"that from a read failure")
	})
}

func TestApply_IsConditionalAndIdempotentAgainstPostgres(t *testing.T) {
	repo, uow, _ := repoHarness(t)
	a := seedRepoAttempt(t, repo, uow)
	ctx := context.Background()

	ceiling := decimal.RequireFromString("60.000000000000")
	out, err := repo.Apply(ctx, billingattempt.Transition{
		ExecutionID:      a.ExecutionID,
		From:             []billingcontract.AttemptState{billingcontract.AttemptLimitReserved},
		To:               billingcontract.AttemptAdmitted,
		AuthorizedAmount: &ceiling,
	})
	require.NoError(t, err)
	require.Equal(t, billingattempt.OutcomeApplied, out)

	out, err = repo.Apply(ctx, billingattempt.Transition{
		ExecutionID:      a.ExecutionID,
		From:             []billingcontract.AttemptState{billingcontract.AttemptLimitReserved},
		To:               billingcontract.AttemptAdmitted,
		AuthorizedAmount: &ceiling,
	})
	require.NoError(t, err)
	require.Equal(t, billingattempt.OutcomeAlreadyAtTarget, out)

	_, err = repo.Apply(ctx, billingattempt.Transition{
		ExecutionID: a.ExecutionID,
		From:        []billingcontract.AttemptState{billingcontract.AttemptDispatching},
		To:          billingcontract.AttemptProviderAccepted,
	})
	require.ErrorIs(t, err, billingattempt.ErrStateConflict)

	raised := decimal.RequireFromString("999.000000000000")
	_, err = repo.Apply(ctx, billingattempt.Transition{
		ExecutionID:      a.ExecutionID,
		From:             []billingcontract.AttemptState{billingcontract.AttemptAdmitted},
		To:               billingcontract.AttemptDispatching,
		AuthorizedAmount: &raised,
	})
	require.Error(t, err, "authorized_amount may only be written on the edge into ADMITTED")
}

func TestApply_ReportsFenceLostBeforeAlreadyAtTarget(t *testing.T) {
	dispatchStale := time.Now().UTC().Add(11 * time.Minute)
	repo, uow, _ := repoHarness(t)
	a := seedRepoAttempt(t, repo, uow)
	ctx := context.Background()

	ceiling := decimal.RequireFromString("60.000000000000")
	_, err := repo.Apply(ctx, billingattempt.Transition{
		ExecutionID:      a.ExecutionID,
		From:             []billingcontract.AttemptState{billingcontract.AttemptLimitReserved},
		To:               billingcontract.AttemptAdmitted,
		AuthorizedAmount: &ceiling,
	})
	require.NoError(t, err)
	_, err = repo.Apply(ctx, billingattempt.Transition{
		ExecutionID: a.ExecutionID,
		From:        []billingcontract.AttemptState{billingcontract.AttemptAdmitted},
		To:          billingcontract.AttemptDispatching,
		StaleAfter:  &dispatchStale,
	})
	require.NoError(t, err)

	claimed, err := repo.ClaimFence(ctx, billingattempt.FenceClaim{
		ExecutionID: a.ExecutionID,
		NewToken:    5,
		OwnerID:     "worker-1",
		LeaseUntil:  time.Now().Add(time.Minute),
		Now:         time.Now(),
	})
	require.NoError(t, err)
	require.True(t, claimed)

	later := time.Now().Add(2 * time.Minute)
	claimed, err = repo.ClaimFence(ctx, billingattempt.FenceClaim{
		ExecutionID: a.ExecutionID,
		NewToken:    6,
		OwnerID:     "worker-2",
		LeaseUntil:  later.Add(time.Minute),
		Now:         later,
	})
	require.NoError(t, err)
	require.True(t, claimed)

	_, err = repo.Apply(ctx, billingattempt.Transition{
		ExecutionID: a.ExecutionID,
		From:        []billingcontract.AttemptState{billingcontract.AttemptDispatching},
		To:          billingcontract.AttemptUncertain,
	})
	require.NoError(t, err)

	held := int64(5)
	_, err = repo.Apply(ctx, billingattempt.Transition{
		ExecutionID:    a.ExecutionID,
		From:           []billingcontract.AttemptState{billingcontract.AttemptDispatching},
		To:             billingcontract.AttemptUncertain,
		HeldFenceToken: &held,
	})
	require.ErrorIs(t, err, billingattempt.ErrFenceLost,
		"a worker that lost the lease must be told so, not told it succeeded (AT-24)")
}

func TestClaimFence_HonoursTheADRPredicate(t *testing.T) {
	repo, uow, _ := repoHarness(t)
	ctx := context.Background()

	for _, state := range billingcontract.FenceClaimableStates() {
		a := seedRepoAttempt(t, repo, uow)
		walkTo(t, repo, a, state)

		claimed, err := repo.ClaimFence(ctx, billingattempt.FenceClaim{
			ExecutionID: a.ExecutionID, NewToken: 1, OwnerID: "w1",
			LeaseUntil: time.Now().Add(time.Minute), Now: time.Now(),
		})
		require.NoError(t, err)
		require.True(t, claimed, "%s must be claimable (AT-23b)", state)

		claimed, err = repo.ClaimFence(ctx, billingattempt.FenceClaim{
			ExecutionID: a.ExecutionID, NewToken: 2, OwnerID: "w2",
			LeaseUntil: time.Now().Add(time.Minute), Now: time.Now(),
		})
		require.NoError(t, err)
		require.False(t, claimed, "a live lease must not be stolen")

		later := time.Now().Add(2 * time.Minute)
		claimed, err = repo.ClaimFence(ctx, billingattempt.FenceClaim{
			ExecutionID: a.ExecutionID, NewToken: 1, OwnerID: "w3",
			LeaseUntil: later.Add(time.Minute), Now: later,
		})
		require.NoError(t, err)
		require.False(t, claimed, "the token must strictly increase (AT-23)")

		claimed, err = repo.ClaimFence(ctx, billingattempt.FenceClaim{
			ExecutionID: a.ExecutionID, NewToken: 2, OwnerID: "w3",
			LeaseUntil: later.Add(time.Minute), Now: later,
		})
		require.NoError(t, err)
		require.True(t, claimed, "an expired lease must be takeable at a higher token (AT-23a)")
	}

	for _, state := range []billingcontract.AttemptState{
		billingcontract.AttemptLimitReserved,
		billingcontract.AttemptAdmitted,
	} {
		a := seedRepoAttempt(t, repo, uow)
		walkTo(t, repo, a, state)

		claimed, err := repo.ClaimFence(ctx, billingattempt.FenceClaim{
			ExecutionID: a.ExecutionID, NewToken: 1, OwnerID: "w1",
			LeaseUntil: time.Now().Add(time.Minute), Now: time.Now(),
		})
		require.NoError(t, err)
		require.False(t, claimed, "%s must not be claimable (AT-23b)", state)
	}
}

func walkTo(t *testing.T, repo *billingattemptrepo.PostgresRepository, a *billingattempt.Attempt, target billingcontract.AttemptState) {
	t.Helper()
	ctx := context.Background()
	ceiling := decimal.RequireFromString("60.000000000000")

	staleAfter := time.Now().UTC().Add(11 * time.Minute)

	step := func(from billingcontract.AttemptState, to billingcontract.AttemptState, amount *decimal.Decimal) {
		t.Helper()
		tr := billingattempt.Transition{
			ExecutionID:      a.ExecutionID,
			From:             []billingcontract.AttemptState{from},
			To:               to,
			AuthorizedAmount: amount,
		}
		if to == billingcontract.AttemptDispatching {
			tr.StaleAfter = &staleAfter
		}
		_, err := repo.Apply(ctx, tr)
		require.NoError(t, err, "walking to %s: %s -> %s", target, from, to)
	}

	if target == billingcontract.AttemptLimitReserved {
		return
	}
	step(billingcontract.AttemptLimitReserved, billingcontract.AttemptAdmitted, &ceiling)
	if target == billingcontract.AttemptAdmitted {
		return
	}
	step(billingcontract.AttemptAdmitted, billingcontract.AttemptDispatching, nil)
	if target == billingcontract.AttemptDispatching {
		return
	}
	if target == billingcontract.AttemptUncertain {
		step(billingcontract.AttemptDispatching, billingcontract.AttemptUncertain, nil)
		return
	}
	step(billingcontract.AttemptDispatching, billingcontract.AttemptProviderAccepted, nil)
	if target == billingcontract.AttemptProviderAccepted {
		return
	}
	step(billingcontract.AttemptProviderAccepted, billingcontract.AttemptSettling, nil)
	require.Equal(t, billingcontract.AttemptSettling, target, "walkTo has no route to %s", target)
}
