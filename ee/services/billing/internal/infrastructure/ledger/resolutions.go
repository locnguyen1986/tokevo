package ledger

import (
	"context"

	"github.com/jackc/pgx/v5"

	"tokevo/billing/internal/domain/billing"
	"tokevo/billing/internal/domain/money"
	"tokevo/contract/billingcontract"
)

func (s *Store) Resolve(ctx context.Context, cmd billing.ResolveCommand) (billing.OperationResult, error) {
	if cmd.ChargeEventID == "" {
		return billing.OperationResult{}, billing.ErrInvalidRequest("charge_event_id is required")
	}
	op := billingcontract.OpCapture
	if cmd.Resolution.Kind == billingcontract.ResolutionRelease {
		op = billingcontract.OpRelease
	}

	var out billing.OperationResult
	wallet, err := s.withCharge(ctx, cmd.ChargeEventID, "",
		func(ctx context.Context, t *txn, existing *billing.Authorization) error {
			res := cmd.Resolution
			verdict := billing.EvaluateOperation(billing.OperationInput{
				Op:             op,
				Existing:       existing,
				Incoming:       &res,
				Now:            cmd.Now,
				OperationEpoch: cmd.OperationEpoch,
				ReplayHorizon:  s.retention.ReplayHorizon,
				ClockSkew:      s.retention.ClockSkew,
				IncomingFence:  res.FenceToken,
			})
			var rerr error
			if out, rerr = resultFrom(cmd.ChargeEventID, verdict, existing, billing.Wallet{}); rerr != nil {
				return rerr
			}

			if existing != nil {
				if err := t.advanceFence(ctx, cmd.ChargeEventID, verdict.HighestFenceAfter); err != nil {
					return err
				}
			}
			if verdict.Refused() || existing == nil {
				return nil
			}
			if verdict.DecidedBy == billingcontract.StepStoredResult {
				return nil
			}
			if !existing.State.HoldsReservation() {
				return nil
			}

			refuse := func(code, problem string) error {
				out.Code = code
				out.HTTPStatus = 409
				out.Alert = billingcontract.AlertPage
				out.State = existing.State
				out.Problem = problem
				out.Obligations = billing.Obligations{}
				out.CustomerCharge = money.Zero
				return nil
			}
			if res.CustomerCharge > existing.MaxAmount {
				return refuse(billingcontract.CodeCaptureExceedsAuthorized,
					"AZ-28: customer_charge "+res.CustomerCharge.String()+
						" exceeds the authorized ceiling "+existing.MaxAmount.String())
			}
			if res.AuthorizedAmount != existing.MaxAmount {
				return refuse(billingcontract.CodeCaptureConflict,
					"AZ-28: the resolution asserts authorized_amount "+
						res.AuthorizedAmount.String()+" but the authorization carries "+
						existing.MaxAmount.String())
			}
			if res.Currency != existing.Currency {
				return refuse(billingcontract.CodeCaptureConflict,
					"AZ-28: the resolution asserts currency "+res.Currency+
						" but the authorization is in "+existing.Currency)
			}
			if res.PricingVersion != existing.PricingVersion {
				return refuse(billingcontract.CodeCaptureConflict,
					"AZ-28: the resolution asserts pricing_version "+res.PricingVersion+
						" but the authorization was admitted under "+existing.PricingVersion)
			}
			if t.wallet == nil {
				return billing.ErrInvariant("LG-3",
					"resolving "+cmd.ChargeEventID+" requires its wallet to be locked")
			}

			if op == billingcontract.OpCapture {
				return s.applyCapture(ctx, t, cmd, existing, verdict, &out)
			}
			return s.applyRelease(ctx, t, cmd, existing, verdict, &out)
		})
	if err != nil {
		return billing.OperationResult{}, err
	}
	out.Wallet = wallet
	return out, nil
}

func (s *Store) applyCapture(
	ctx context.Context, t *txn, cmd billing.ResolveCommand,
	existing *billing.Authorization, verdict billing.Verdict, out *billing.OperationResult,
) error {
	if t.wallet == nil {
		return billing.ErrInvariant("AZ-I2", "captured authorization has no wallet to charge")
	}
	res := cmd.Resolution
	if !res.CustomerCharge.IsPositive() {
		out.Code = billingcontract.CodeNoncanonicalPayload
		out.HTTPStatus = 422
		out.Alert = billingcontract.AlertPage
		out.State = existing.State
		out.Problem = "AZ-I2: a CAPTURE of zero has no charge effect to be equivalent to; " +
			"a free interaction resolves as RELEASE with rated_actual_known, rated_actual 0 and loss_kind NONE"
		out.Obligations = billing.Obligations{}
		return nil
	}
	spent, err := t.releaseHolds(ctx, cmd.ChargeEventID, existing.Allocations, res.CustomerCharge)
	if err != nil {
		return err
	}

	if res.CustomerCharge.IsPositive() {
		neg, nerr := res.CustomerCharge.Neg()
		if nerr != nil {
			return billing.ErrInternal("negate customer charge", nerr)
		}
		effRes, eerr := t.appendEffect(ctx, effect{
			Type:                billingcontract.EffectSpendCapture,
			Source:              cmd.ChargeEventID,
			Amount:              neg,
			LinkedChargeEventID: cmd.ChargeEventID,
			Payload: map[string]any{
				"execution_id":    res.ExecutionID,
				"pricing_version": res.PricingVersion,
				"rated_actual":    res.RatedActual.String(),
			},
		})
		if eerr != nil {
			return eerr
		}
		if effRes.Duplicate {
			return billing.ErrInvariant("AZ-I2",
				"a charge effect already exists for "+cmd.ChargeEventID+
					" while the authorization is still resolvable")
		}
		for _, alloc := range spent {
			if err := t.applyAllocation(ctx, "spend", cmd.ChargeEventID, alloc); err != nil {
				return err
			}
		}
		if t.dSpend, err = money.Add(t.dSpend, res.CustomerCharge); err != nil {
			return billing.ErrInternal("settled spend delta overflowed", err)
		}
	}

	if err := s.writeTerminal(ctx, t, cmd, verdict, billingcontract.AuthorizationCaptured); err != nil {
		return err
	}
	if err := s.upsertCorrectionBaseline(ctx, t, cmd.ChargeEventID, existing.MaxAmount, res); err != nil {
		return err
	}
	out.CustomerCharge = res.CustomerCharge
	out.Allocations = spent
	return nil
}

func (s *Store) applyRelease(
	ctx context.Context, t *txn, cmd billing.ResolveCommand,
	existing *billing.Authorization, verdict billing.Verdict, out *billing.OperationResult,
) error {
	if t.wallet == nil {
		return billing.ErrInvariant("LG-3",
			"releasing "+cmd.ChargeEventID+" requires its wallet to be locked")
	}
	if _, err := t.releaseHolds(ctx, cmd.ChargeEventID, existing.Allocations, money.Zero); err != nil {
		return err
	}
	if err := s.writeTerminal(ctx, t, cmd, verdict, billingcontract.AuthorizationReleased); err != nil {
		return err
	}
	out.CustomerCharge = money.Zero
	return nil
}

func (s *Store) writeTerminal(
	ctx context.Context, t *txn, cmd billing.ResolveCommand,
	verdict billing.Verdict, state billingcontract.AuthorizationState,
) error {
	res := cmd.Resolution
	obligations := verdict.Obligations()
	lossAmount := activeLossColumn(res.LossKind, billingcontract.LossRealized, res.LossAmount)
	lossEstimate := activeLossColumn(res.LossKind, billingcontract.LossEstimated, res.LossEstimate)
	exposureBound := activeLossColumn(res.LossKind, billingcontract.LossExposureOnly, res.ExposureBound)

	tag, err := t.tx.Exec(ctx, `
UPDATE credit_authorizations SET
  state = $2, resolution = $3, resolved_at = $4, resolution_fence_token = $5,
  execution_id = $6, client_request_id = nullif($7,''),
  rated_actual_known = $8, rated_actual = $9::numeric, customer_charge = $10::numeric,
  authorized_amount_asserted = $11::numeric,
  loss_kind = $12, loss_amount = $13::numeric, loss_estimate = $14::numeric,
  exposure_bound = $15::numeric,
  release_reason = nullif($16,''), evidence_kind = $17,
  settlement_policy_version = $18,
  obligation_trip_breaker = $19, obligation_alert_loss = $20,
  obligation_realized_loss = $21::numeric,
  resolution_operation_epoch = $22, resolution_occurred_at = $23,
  updated_at = now()
WHERE charge_event_id = $1 AND state IN ('ACTIVE','STRANDED')`,
		cmd.ChargeEventID, string(state), string(res.Kind), cmd.Now, res.FenceToken,
		res.ExecutionID, res.ClientRequestID,
		res.RatedActualKnown, res.RatedActual.String(), res.CustomerCharge.String(),
		res.AuthorizedAmount.String(),
		string(res.LossKind), lossAmount, lossEstimate, exposureBound,
		res.ReleaseReason, string(res.EvidenceKind), res.SettlementPolicyVersion,
		obligations.TripOverageBreaker, obligations.AlertPlatformLoss,
		obligations.RecordRealizedLoss.String(),
		cmd.OperationEpoch, res.OccurredAt)
	if err != nil {
		return translateCommitError(err)
	}
	if tag.RowsAffected() != 1 {
		return billing.ErrInvariant("AZ-I9",
			"the authorization was no longer resolvable when the terminal write ran")
	}
	return nil
}

func (s *Store) upsertCorrectionBaseline(
	ctx context.Context, t *txn, chargeEventID string,
	ceiling money.Amount, res billing.Resolution,
) error {
	capped := money.Min(res.RatedActual, ceiling)
	if res.CustomerCharge != capped {
		return billing.ErrInvariant("AT-28d",
			"customer_charge "+res.CustomerCharge.String()+
				" is not min(rated_actual, authorized_amount) = "+capped.String())
	}
	bookedLoss, err := money.Sub(res.RatedActual, res.CustomerCharge)
	if err != nil {
		return billing.ErrInternal("settlement loss arithmetic overflowed", err)
	}
	bookedLoss = money.Max(money.Zero, bookedLoss)

	if _, err := t.tx.Exec(ctx, `
INSERT INTO charge_correction_states
  (charge_event_id, execution_id, settled_rated, settled_charge, authorized_amount, booked_loss)
VALUES ($1, $2, $3::numeric, $4::numeric, $5::numeric, $6::numeric)`,
		chargeEventID, res.ExecutionID,
		res.RatedActual.String(), res.CustomerCharge.String(), ceiling.String(),
		bookedLoss.String()); err != nil {
		return translateCommitError(err)
	}
	return nil
}

func activeLossColumn(kind, owner billingcontract.LossKind, amount money.Amount) any {
	if kind != owner {
		return nil
	}
	return amount.String()
}

func (s *Store) Cancel(ctx context.Context, cmd billing.CancelCommand) (billing.OperationResult, error) {
	if cmd.ChargeEventID == "" {
		return billing.OperationResult{}, billing.ErrInvalidRequest("charge_event_id is required")
	}
	if cmd.CancelReason == "" {
		return billing.OperationResult{}, billing.ErrInvalidRequest("cancel_reason is required")
	}
	if cmd.NonContactProof == "" {
		return billing.OperationResult{}, &billing.ProtocolError{
			Code: billing.CodeInvalidRequest, Status: 422,
			Message: "non_contact_proof is required on a cancel (AZ-10)",
			Rule:    "AZ-10", Alert: billingcontract.AlertWarn,
		}
	}

	var out billing.OperationResult
	wallet, err := s.withCharge(ctx, cmd.ChargeEventID, "",
		func(ctx context.Context, t *txn, existing *billing.Authorization) error {
			verdict := billing.EvaluateOperation(billing.OperationInput{
				Op:             billingcontract.OpCancel,
				Existing:       existing,
				Now:            cmd.Now,
				OperationEpoch: cmd.OperationEpoch,
				ReplayHorizon:  s.retention.ReplayHorizon,
				ClockSkew:      s.retention.ClockSkew,
			})
			var rerr error
			if out, rerr = resultFrom(cmd.ChargeEventID, verdict, existing, billing.Wallet{}); rerr != nil {
				return rerr
			}
			if verdict.Refused() {
				return nil
			}
			if existing == nil {
				return s.insertTombstone(ctx, t, cmd)
			}
			if verdict.Next != billingcontract.AuthorizationCancelled || existing.State == billingcontract.AuthorizationCancelled {
				return nil
			}
			if _, err := t.releaseHolds(ctx, cmd.ChargeEventID, existing.Allocations, money.Zero); err != nil {
				return err
			}
			tag, err := t.tx.Exec(ctx, `
UPDATE credit_authorizations SET
  state = 'CANCELLED', cancel_reason = $2, non_contact_proof = $3,
  cancelled_at = $4, updated_at = now()
WHERE charge_event_id = $1 AND state = 'ACTIVE'`,
				cmd.ChargeEventID, cmd.CancelReason, cmd.NonContactProof, cmd.Now)
			if err != nil {
				return translateCommitError(err)
			}
			if tag.RowsAffected() != 1 {
				return billing.ErrInvariant("AZ-I9", "the authorization was no longer cancellable")
			}
			return nil
		})
	if err != nil {
		return billing.OperationResult{}, err
	}
	out.Wallet = wallet
	return out, nil
}

func (s *Store) insertTombstone(ctx context.Context, t *txn, cmd billing.CancelCommand) error {
	if _, err := t.tx.Exec(ctx, `
INSERT INTO credit_authorizations
  (charge_event_id, state, is_tombstone, operation_epoch, create_op_id,
   cancel_reason, non_contact_proof, cancelled_at)
VALUES ($1, 'CANCELLED', true, $2, $3, $4, $5, $6)`,
		cmd.ChargeEventID, cmd.OperationEpoch, nullIfEmpty(cmd.OpID),
		cmd.CancelReason, cmd.NonContactProof, cmd.Now); err != nil {
		return translateCommitError(err)
	}
	return nil
}

func (s *Store) Strand(ctx context.Context, cmd billing.StrandCommand) (billing.OperationResult, error) {
	if cmd.ChargeEventID == "" {
		return billing.OperationResult{}, billing.ErrInvalidRequest("charge_event_id is required")
	}
	if cmd.StrandReason == "" {
		return billing.OperationResult{}, billing.ErrInvalidRequest("strand_reason is required")
	}
	var out billing.OperationResult
	wallet, err := s.withCharge(ctx, cmd.ChargeEventID, "",
		func(ctx context.Context, t *txn, existing *billing.Authorization) error {
			verdict := billing.EvaluateOperation(billing.OperationInput{
				Op:             billingcontract.OpStrand,
				Existing:       existing,
				Now:            cmd.Now,
				OperationEpoch: cmd.OperationEpoch,
				ReplayHorizon:  s.retention.ReplayHorizon,
				ClockSkew:      s.retention.ClockSkew,
			})
			var rerr error
			if out, rerr = resultFrom(cmd.ChargeEventID, verdict, existing, billing.Wallet{}); rerr != nil {
				return rerr
			}
			if verdict.Refused() || existing == nil {
				return nil
			}
			if existing.State != billingcontract.AuthorizationActive {
				return nil
			}
			tag, err := t.tx.Exec(ctx, `
UPDATE credit_authorizations SET
  state = 'STRANDED', strand_reason = $2, stranded_at = $3, updated_at = now()
WHERE charge_event_id = $1 AND state = 'ACTIVE'`,
				cmd.ChargeEventID, cmd.StrandReason, cmd.Now)
			if err != nil {
				return translateCommitError(err)
			}
			if tag.RowsAffected() != 1 {
				return billing.ErrInvariant("AZ-I9", "the authorization was no longer strandable")
			}
			return nil
		})
	if err != nil {
		return billing.OperationResult{}, err
	}
	out.Wallet = wallet
	return out, nil
}

func (s *Store) ReadAuthorization(ctx context.Context, chargeEventID string) (*billing.Authorization, error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{
		IsoLevel:   pgx.RepeatableRead,
		AccessMode: pgx.ReadOnly,
	})
	if err != nil {
		return nil, billing.ErrInternal("begin read", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	return readAuthorizationUnlocked(ctx, tx, chargeEventID)
}
