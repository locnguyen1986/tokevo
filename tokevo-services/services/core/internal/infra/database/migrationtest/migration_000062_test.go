package migrationtest

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"tokevo/contract/billingcontract"
	"tokevo/core/internal/domain/billing/billingattempt"
)

func Test000062_ClaimBlocksDispatchAtTheDatabase(t *testing.T) {
	repo, uow, _ := repoHarness(t)
	ctx := context.Background()
	a := seedRepoAttempt(t, repo, uow)
	walkTo(t, repo, a, billingcontract.AttemptAdmitted)

	claimed, err := repo.ClaimForCompensation(ctx, billingattempt.CompensationClaim{
		OwnerID: "reaper-a",
		Now:     time.Now().Add(time.Hour),
		Lease:   time.Minute,
		MinAge:  time.Second,
		Limit:   10,
	})
	require.NoError(t, err)
	require.Len(t, claimed, 1)
	require.True(t, claimed[0].CompensationClaimed())
	require.Equal(t, "reaper-a", *claimed[0].CompensationOwner)

	_, err = repo.Apply(ctx, billingattempt.Transition{
		ExecutionID:                a.ExecutionID,
		From:                       []billingcontract.AttemptState{billingcontract.AttemptAdmitted},
		To:                         billingcontract.AttemptDispatching,
		RequireNoCompensationClaim: true,
	})
	require.ErrorIs(t, err, billingattempt.ErrStateConflict)
	require.Contains(t, err.Error(), "claimed for compensation")

	current, err := repo.Get(ctx, a.ExecutionID)
	require.NoError(t, err)
	require.Equal(t, billingcontract.AttemptAdmitted, current.State)
}

func Test000062_LiveAdmissionsAreNotClaimable(t *testing.T) {
	repo, uow, _ := repoHarness(t)
	ctx := context.Background()
	a := seedRepoAttempt(t, repo, uow)
	walkTo(t, repo, a, billingcontract.AttemptAdmitted)

	claimed, err := repo.ClaimForCompensation(ctx, billingattempt.CompensationClaim{
		OwnerID: "reaper-a", Now: time.Now(), Lease: time.Minute, MinAge: time.Hour, Limit: 10,
	})
	require.NoError(t, err)
	require.Empty(t, claimed, "a live in-flight admission must not be claimable")

	staleAfter := time.Now().UTC().Add(11 * time.Minute)
	outcome, err := repo.Apply(ctx, billingattempt.Transition{
		ExecutionID:                a.ExecutionID,
		From:                       []billingcontract.AttemptState{billingcontract.AttemptAdmitted},
		To:                         billingcontract.AttemptDispatching,
		StaleAfter:                 &staleAfter,
		RequireNoCompensationClaim: true,
	})
	require.NoError(t, err)
	require.Equal(t, billingattempt.OutcomeApplied, outcome)
}

func Test000062_ExpiredClaimIsTakenOverButNeverCleared(t *testing.T) {
	repo, uow, gdb := repoHarness(t)
	ctx := context.Background()
	a := seedRepoAttempt(t, repo, uow)
	walkTo(t, repo, a, billingcontract.AttemptAdmitted)

	base := time.Now().Add(time.Hour)
	first, err := repo.ClaimForCompensation(ctx, billingattempt.CompensationClaim{
		OwnerID: "reaper-a", Now: base, Lease: time.Minute, MinAge: time.Second, Limit: 10,
	})
	require.NoError(t, err)
	require.Len(t, first, 1)
	claimedAt := *first[0].CompensationClaimedAt

	second, err := repo.ClaimForCompensation(ctx, billingattempt.CompensationClaim{
		OwnerID: "reaper-b", Now: base.Add(30 * time.Second), Lease: time.Minute,
		MinAge: time.Second, Limit: 10,
	})
	require.NoError(t, err)
	require.Empty(t, second, "a live claim is exclusive")

	third, err := repo.ClaimForCompensation(ctx, billingattempt.CompensationClaim{
		OwnerID: "reaper-b", Now: base.Add(2 * time.Minute), Lease: time.Minute,
		MinAge: time.Second, Limit: 10,
	})
	require.NoError(t, err)
	require.Len(t, third, 1, "an expired claim must be takeable, or the hold is stuck forever")
	require.Equal(t, "reaper-b", *third[0].CompensationOwner, "ownership moves")
	require.WithinDuration(t, claimedAt, *third[0].CompensationClaimedAt, time.Millisecond,
		"but the claim instant is write-once: the attempt has been compensated-against since then")

	err = gdb.Exec(
		"UPDATE billing_attempts SET compensation_claimed_at = NULL WHERE execution_id = ?",
		a.ExecutionID).Error
	require.Error(t, err)
	require.Contains(t, err.Error(), "may not be cleared")
}

func Test000062_StrandObligationSurvivesAndDischarges(t *testing.T) {
	repo, uow, _ := repoHarness(t)
	ctx := context.Background()
	a := seedRepoAttempt(t, repo, uow)
	walkTo(t, repo, a, billingcontract.AttemptDispatching)

	due := time.Now().Add(-time.Minute)
	_, err := repo.Apply(ctx, billingattempt.Transition{
		ExecutionID:        a.ExecutionID,
		From:               []billingcontract.AttemptState{billingcontract.AttemptDispatching},
		To:                 billingcontract.AttemptUncertain,
		SetStrandPending:   true,
		CompensationNextAt: &due,
	})
	require.NoError(t, err)

	current, err := repo.Get(ctx, a.ExecutionID)
	require.NoError(t, err)
	require.True(t, current.StrandPending)

	retries, err := repo.ClaimStrandRetries(ctx, billingattempt.CompensationClaim{
		OwnerID: "reaper-a", Now: time.Now(), Lease: time.Minute, MinAge: time.Second, Limit: 10,
	})
	require.NoError(t, err)
	require.Len(t, retries, 1, "an unacknowledged strand must be retryable")

	again, err := repo.ClaimStrandRetries(ctx, billingattempt.CompensationClaim{
		OwnerID: "reaper-b", Now: time.Now(), Lease: time.Minute, MinAge: time.Second, Limit: 10,
	})
	require.NoError(t, err)
	require.Empty(t, again)

	require.NoError(t, repo.DischargeStrandObligation(ctx, a.ExecutionID))
	current, err = repo.Get(ctx, a.ExecutionID)
	require.NoError(t, err)
	require.False(t, current.StrandPending)
	require.Nil(t, current.CompensationNextAt)

	none, err := repo.ClaimStrandRetries(ctx, billingattempt.CompensationClaim{
		OwnerID: "reaper-a", Now: time.Now().Add(time.Hour), Lease: time.Minute,
		MinAge: time.Second, Limit: 10,
	})
	require.NoError(t, err)
	require.Empty(t, none)
}

func Test000062_ProviderChildStateAndKey(t *testing.T) {
	repo, uow, gdb := repoHarness(t)
	ctx := context.Background()
	a := seedRepoAttempt(t, repo, uow)
	walkTo(t, repo, a, billingcontract.AttemptAdmitted)

	key := uuid.New()
	require.NoError(t, uow.Within(ctx, func(txCtx context.Context) error {
		_, err := repo.AppendProvider(txCtx, &billingattempt.ProviderAttempt{
			ExecutionID:    a.ExecutionID,
			State:          billingattempt.ProviderDispatching,
			RequestKey:     &key,
			ProviderKey:    "anthropic",
			PricingVersion: "pv-1",
			StartedAt:      time.Now(),
		})
		return err
	}))

	kids, err := repo.ListProviders(ctx, a.ExecutionID)
	require.NoError(t, err)
	require.Len(t, kids, 1)
	require.Equal(t, billingattempt.ProviderDispatching, kids[0].State)
	require.Equal(t, key, *kids[0].RequestKey)

	err = gdb.Exec(
		"UPDATE billing_attempt_providers SET billable = true WHERE execution_id = ? AND child_seq = 0",
		a.ExecutionID).Error
	require.Error(t, err)

	err = gdb.Exec(
		"UPDATE billing_attempt_providers SET rated_actual_known = true "+
			"WHERE execution_id = ? AND child_seq = 0", a.ExecutionID).Error
	require.Error(t, err)
	require.Contains(t, err.Error(), "dispatching_has_no_evidence")

	reqID := "req_abc"
	require.NoError(t, repo.RecordProviderOutcome(ctx, billingattempt.ProviderOutcome{
		ExecutionID: a.ExecutionID, ChildSeq: 0,
		State: billingattempt.ProviderAccepted, ProviderRequestID: &reqID, At: time.Now(),
	}))
	kids, err = repo.ListProviders(ctx, a.ExecutionID)
	require.NoError(t, err)
	require.Equal(t, billingattempt.ProviderAccepted, kids[0].State)
	require.Equal(t, reqID, *kids[0].ProviderRequestID)

	err = repo.RecordProviderOutcome(ctx, billingattempt.ProviderOutcome{
		ExecutionID: a.ExecutionID, ChildSeq: 0,
		State: billingattempt.ProviderFailed, At: time.Now(),
	})
	require.Error(t, err, "a resolved child must not be re-resolved")
	require.Contains(t, err.Error(), "already resolved")

	err = uow.Within(ctx, func(txCtx context.Context) error {
		_, appendErr := repo.AppendProvider(txCtx, &billingattempt.ProviderAttempt{
			ExecutionID:    a.ExecutionID,
			State:          billingattempt.ProviderDispatching,
			RequestKey:     &key,
			ProviderKey:    "openai",
			PricingVersion: "pv-1",
			StartedAt:      time.Now(),
		})
		return appendErr
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "uq_billing_attempt_providers_request_key")
}
