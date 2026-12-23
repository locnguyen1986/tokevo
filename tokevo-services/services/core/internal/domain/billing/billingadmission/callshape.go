package billingadmission

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"tokevo/core/internal/domain/billing/billingattempt"
)

type DispatchFunc func(ctx context.Context, key ProviderRequestKey) (ProviderContact, error)

type ProviderRequestKey struct {
	Key uuid.UUID

	ChildSeq int
}

type ProviderPlan struct {
	ProviderKey   string
	ProviderModel *string

	PricingVersion  string
	PricingSnapshot []byte

	Fallback bool
}

func (c *Coordinator) Dispatch(ctx context.Context, dec Decision, plan ProviderPlan, fn DispatchFunc) error {
	if fn == nil {
		return fmt.Errorf("billingadmission: Dispatch needs a provider call")
	}
	if err := c.refuseAmbientTransaction(ctx, "Dispatch",
		"DISPATCHING and the provider child would not be committed before the outbound call "+
			"(AT-7), so an outer rollback would restore a durable ADMITTED row for a request the "+
			"provider had already served — which the reaper may then cancel"); err != nil {
		return err
	}
	if dec.Bypassed {
		_, err := fn(ctx, ProviderRequestKey{Key: c.ids.NewUUID(), ChildSeq: -1})
		return err
	}
	if !dec.Proceed || dec.Attempt == nil {
		return fmt.Errorf("billingadmission: Dispatch called on a decision that did not admit")
	}

	a := dec.Attempt

	key, err := c.OpenProviderCall(ctx, a, plan)
	if err != nil {
		if errors.Is(err, ErrAlreadyDispatching) ||
			errors.Is(err, ErrProviderCallInFlight) ||
			errors.Is(err, ErrProviderCallResolved) ||
			errors.Is(err, ErrProviderCallNotOpenable) ||
			errors.Is(err, billingattempt.ErrCompensationClaimed) {
			return err
		}
		if errors.Is(err, ErrBreakerRefusedProvider) {
			return err
		}
		c.compensate(ctx, a, dec.Limit, fmt.Sprintf("could not open the provider call: %v", err))
		return fmt.Errorf("billingadmission: open provider call: %w", err)
	}

	contact, callErr := fn(ctx, key)
	persistCtx, cancelPersist := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancelPersist()
	if callErr != nil {
		if failErr := c.CloseProviderCallFailed(persistCtx, a, key, callErr); failErr != nil {
			c.log.Error().Err(failErr).
				Str("execution_id", a.ExecutionID.String()).
				Msg("could not record the provider failure on its child record")
		}
		if strandErr := c.StrandAfterDispatch(persistCtx, a, fmt.Sprintf("provider call failed: %v", callErr)); strandErr != nil {
			c.log.Error().Err(strandErr).
				Str("execution_id", a.ExecutionID.String()).
				Msg("could not strand after a failed provider call; the reaper will pick it up from stale_after")
		}
		return callErr
	}

	if err := c.MarkProviderAccepted(persistCtx, a, key, contact); err != nil {
		if strandErr := c.StrandAfterDispatch(persistCtx, a, fmt.Sprintf("could not record PROVIDER_ACCEPTED: %v", err)); strandErr != nil {
			c.log.Error().Err(strandErr).
				Str("execution_id", a.ExecutionID.String()).
				Msg("could not strand after a failed PROVIDER_ACCEPTED write")
		}
		return fmt.Errorf("billingadmission: record provider accepted: %w", err)
	}
	return nil
}

func AttemptOf(dec Decision) *billingattempt.Attempt {
	if dec.Bypassed {
		return nil
	}
	return dec.Attempt
}
