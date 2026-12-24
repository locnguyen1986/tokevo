package ledger

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"tokevo/billing/internal/domain/billing"
	"tokevo/billing/internal/domain/money"
	"tokevo/contract/billingcontract"
)

const disputeColumns = `dispute_id, deposit_id::text, wallet_id::text, org_public_id,
	stripe_charge_id, coalesce(stripe_payment_intent_id,''), livemode,
	provider_status, coalesce(reason,''), amount_minor, currency, amount::text,
	state, state_at, closed_at, opened_at, evidence_due_at,
	debit_settled_at, coalesce(debit_wallet_version, 0), debited_amount::text, platform_loss_amount::text,
	compensated_at, compensated_amount::text,
	created_at, updated_at, provider`

func scanDispute(row pgx.Row) (billing.Dispute, error) {
	var (
		d                                billing.Dispute
		state, provider                  string
		amount, debited, loss, compensat string
	)
	if err := row.Scan(
		&d.DisputeID, &d.DepositID, &d.WalletID, &d.SubjectID,
		&d.ChargeID, &d.IntentID, &d.Livemode,
		&d.ProviderStatus, &d.Reason, &d.AmountMinor, &d.Currency, &amount,
		&state, &d.StateAt, &d.ClosedAt, &d.OpenedAt, &d.EvidenceDue,
		&d.DebitSettledAt, &d.DebitWalletVersion, &debited, &loss,
		&d.CompensatedAt, &compensat,
		&d.CreatedAt, &d.UpdatedAt, &provider,
	); err != nil {
		return billing.Dispute{}, err
	}
	if err := stampDisputeProvider(&d, provider); err != nil {
		return billing.Dispute{}, err
	}
	d.State = billing.DisputeState(state)
	if !d.State.Valid() {
		return billing.Dispute{}, billing.ErrInternal(
			"dispute "+d.DisputeID+" carries unknown state "+state, nil)
	}
	for _, f := range []struct {
		dst *money.Amount
		src string
		col string
	}{
		{&d.Amount, amount, "amount"},
		{&d.DebitedAmount, debited, "debited_amount"},
		{&d.PlatformLossAmount, loss, "platform_loss_amount"},
		{&d.CompensatedAmount, compensat, "compensated_amount"},
	} {
		v, err := money.Parse(f.src)
		if err != nil {
			return billing.Dispute{}, billing.ErrInternal(
				"dispute "+d.DisputeID+"."+f.col+" = "+f.src+" is not an exact decimal", err)
		}
		*f.dst = v
	}
	return d, nil
}

func (s *Store) ReadDispute(ctx context.Context, disputeID string) (billing.Dispute, error) {
	if strings.TrimSpace(disputeID) == "" {
		return billing.Dispute{}, billing.ErrInvalidRequest("a dispute id is required")
	}
	d, err := scanDispute(s.pool.QueryRow(ctx,
		`SELECT `+disputeColumns+` FROM deposit_disputes WHERE dispute_id = $1`, disputeID))
	if errors.Is(err, pgx.ErrNoRows) {
		return billing.Dispute{}, billing.ErrDisputeNotFound(disputeID)
	}
	if err != nil {
		if pe := billing.AsProtocolError(err); pe != nil && pe.Code == billing.CodeInternal {
			return billing.Dispute{}, err
		}
		return billing.Dispute{}, billing.ErrInternal("read dispute", err)
	}
	return d, nil
}

func (s *Store) ReadDepositByCharge(ctx context.Context, provider billing.ProviderName, chargeID string) (billing.Deposit, error) {
	if !provider.Valid() {
		return billing.Deposit{}, billing.ErrInvalidRequest("a provider is required to look a charge up (MP-2)")
	}
	if strings.TrimSpace(chargeID) == "" {
		return billing.Deposit{}, billing.ErrInvalidRequest("a charge id is required")
	}
	d, err := scanDeposit(s.pool.QueryRow(ctx,
		`SELECT `+depositColumns+` FROM deposits WHERE provider = $1 AND stripe_charge_id = $2`,
		string(provider), chargeID))
	if errors.Is(err, pgx.ErrNoRows) {
		return billing.Deposit{}, billing.ErrDepositNotFound("for charge " + chargeID)
	}
	if err != nil {
		return billing.Deposit{}, billing.ErrInternal("read deposit by charge", err)
	}
	return d, nil
}

func stampDisputeProvider(d *billing.Dispute, provider string) error {
	pname, ok := billing.ParseProviderName(provider)
	if !ok {
		return billing.ErrInternal("dispute "+d.DisputeID+" carries unknown provider "+provider, nil)
	}
	d.Provider = pname
	d.ProviderDisputeID = d.DisputeID
	if pname != billing.ProviderStripe {
		d.ProviderDisputeID = strings.TrimPrefix(d.DisputeID, string(pname)+":")
	}
	return nil
}

func (t *txn) writtenOffResidue(ctx context.Context, depositID string, reversal money.Amount) (money.Amount, error) {
	lots, err := t.loadDepositLots(ctx, depositID)
	if err != nil {
		return 0, err
	}
	plan, err := billing.PlanRevocation(lots, reversal)
	if err != nil || !plan.DebtResidue.IsPositive() {
		return 0, err
	}
	ids := make([]string, len(lots))
	for i, lot := range lots {
		ids[i] = lot.GrantID
	}
	var raw string
	if err := t.tx.QueryRow(ctx, `SELECT coalesce(-sum(amount), 0)::text FROM ledger_effects
WHERE wallet_id = $1 AND effect_type = 'expiry_debit' AND source_id = ANY($2)`,
		t.wallet.WalletID, ids).Scan(&raw); err != nil {
		return 0, billing.ErrInternal("read written-off credit", err)
	}
	writtenOff, err := money.Parse(raw)
	if err != nil {
		return 0, billing.ErrInternal("written-off credit "+raw+" is not an exact decimal", err)
	}
	return money.Min(plan.DebtResidue, writtenOff), nil
}

func (s *Store) SettleDispute(ctx context.Context, cmd billing.SettleDisputeCommand) (billing.SettleDisputeResult, error) {
	if cmd.Facts.DisputeID == "" {
		return billing.SettleDisputeResult{}, billing.ErrInvalidRequest("a dispute settlement must name its dispute")
	}
	if cmd.Facts.Provider == "" {
		cmd.Facts.Provider = billing.ProviderStripe
	}
	if !cmd.Facts.Provider.Valid() {
		return billing.SettleDisputeResult{}, billing.ErrInvalidRequest(
			"a dispute settlement names unknown provider " + string(cmd.Facts.Provider))
	}
	if !cmd.Facts.State.Valid() {
		return billing.SettleDisputeResult{}, &billing.ProtocolError{
			Code: billing.CodeVerificationFailed, Status: 409,
			Message: "the provider reports dispute " + cmd.Facts.DisputeID + " with status " +
				cmd.Facts.Status + ", which this binary does not know how to interpret",
			Rule: "B4a-status", Alert: billingcontract.AlertPage, Terminal: true,
		}
	}
	if cmd.WriteOff != "" && !cmd.WriteOff.Valid() {
		return billing.SettleDisputeResult{}, billing.ErrInvalidRequest(
			"unknown write-off decision " + string(cmd.WriteOff) + "; use customer_debt or platform_loss")
	}
	if strings.TrimSpace(cmd.DepositID) == "" {
		return billing.SettleDisputeResult{}, billing.ErrInvalidRequest(
			"a dispute settlement must name the deposit it was attributed to")
	}
	head, err := s.ReadDeposit(ctx, cmd.DepositID)
	if err != nil {
		return billing.SettleDisputeResult{}, err
	}

	var out billing.SettleDisputeResult
	wallet, err := s.withWallet(ctx, head.SubjectID, func(ctx context.Context, t *txn) error {
		frozenBefore := t.wallet.Frozen()
		dep, derr := t.lockDeposit(ctx, cmd.DepositID)
		if derr != nil {
			return derr
		}
		if perr := dep.ProvenanceConflict(billing.ProviderPaymentFacts{
			ChargeID:        cmd.Facts.ChargeID,
			PaymentIntentID: cmd.Facts.IntentID,
			Source:          cmd.Facts.Source,
		}); perr != nil {
			return perr
		}
		withdrawn, verr := t.disputeAmount(dep, cmd.Facts)
		if verr != nil {
			return verr
		}

		stored, found, lerr := t.lockDispute(ctx, cmd.Facts.Key())
		if lerr != nil {
			return lerr
		}
		if found && stored.DepositID != dep.DepositID {
			return billing.ErrConflict("dispute_deposit_conflict",
				"dispute "+cmd.Facts.DisputeID+" is recorded against deposit "+stored.DepositID+
					", now claimed for "+dep.DepositID,
				"B4a-attribution", billingcontract.AlertPage)
		}

		var current billing.Dispute
		switch {
		case !found:
			inserted, ierr := t.insertDispute(ctx, dep, cmd, withdrawn)
			if ierr != nil {
				return ierr
			}
			current, out.Created, out.StateChanged = inserted, true, true
		case !billing.CanTransitionDispute(stored.State, cmd.Facts.State):
			out.Dispute, out.TransitionRefused = stored, true
			return nil
		default:
			updated, uerr := t.updateDispute(ctx, stored, cmd, withdrawn)
			if uerr != nil {
				return uerr
			}
			current = updated
			out.StateChanged = updated.State != stored.State
		}

		if cmd.Facts.State.FundsWithdrawn() && !current.DebitApplied() {
			plan, perr := billing.PlanDisputeReversal(withdrawn, dep.ReversibleExposure)
			if perr != nil {
				return perr
			}
			out.Plan = plan
			if withdrawn > dep.ReversibleExposure {
				held, herr := t.exposureHeldByOpenDisputes(ctx, dep.DepositID, current.DisputeID)
				if herr != nil {
					return herr
				}
				if held.IsPositive() {
					out.DebitDeferred, out.DebitDeferredBy = true, held
				}
			}
			if order, held, oerr := t.refundReservationHeld(ctx, dep.DepositID); oerr != nil {
				return oerr
			} else if held {
				out.DebitDeferred = true
				out.DebitDeferredOnRefundOrder = order.RefundOrderID
				if order.Amount > out.DebitDeferredBy {
					out.DebitDeferredBy = order.Amount
				}
			}
			if !out.DebitDeferred && !cmd.Facts.State.CompensationDue() {
				review, werr := t.writtenOffResidue(ctx, dep.DepositID, plan.Reversal)
				if werr != nil {
					return werr
				}
				switch {
				case !review.IsPositive() || cmd.WriteOff == billing.WriteOffCustomerDebt:
				case cmd.WriteOff == billing.WriteOffPlatformLoss:
					if plan, perr = plan.Absorb(review); perr != nil {
						return perr
					}
					out.Plan = plan
				default:
					out.DebitDeferred, out.WriteOffReview = true, review
				}
				if cmd.WriteOff != "" && !review.IsPositive() {
					return billing.ErrDisputeNotInReview(current.DisputeID)
				}
			} else if cmd.WriteOff != "" {
				return billing.ErrDisputeNotInReview(current.DisputeID)
			}
			if !out.DebitDeferred && plan.Reversal.IsPositive() {
				rev, rerr := t.applyReversal(ctx, billing.ReversalCommand{
					SubjectID:  dep.SubjectID,
					DisputeID:  cmd.Facts.Key(),
					DepositID:  dep.DepositID,
					Amount:     plan.Reversal,
					IncurredAt: current.OpenedAt,
					Origin:     billing.ReversalOriginDispute,
					Now:        t.now,
				})
				if rerr != nil {
					return rerr
				}
				out.Reversal = rev
				if uerr := t.addDepositReversed(ctx, dep.DepositID, plan.Reversal); uerr != nil {
					return uerr
				}
			}
			if !out.DebitDeferred {
				stamped, serr := t.stampDisputeDebit(ctx, current.DisputeID, plan, t.now)
				if serr != nil {
					return serr
				}
				current, out.Debited = stamped, true
			}
		} else if cmd.WriteOff != "" {
			return billing.ErrDisputeNotInReview(current.DisputeID)
		}

		if cmd.Facts.State.CompensationDue() && current.DebitApplied() &&
			current.DebitedAmount.IsPositive() && !current.Compensated() {
			comp, cerr := t.compensateReversal(ctx, CompensateReversalCommand{
				SubjectID: dep.SubjectID,
				DisputeID: current.DisputeID,
				Now:       t.now,
			})
			if cerr != nil {
				return cerr
			}
			out.Compensated = true
			out.Compensation = billing.CompensationSummary{
				RestoredInPlace:         comp.RestoredInPlace,
				RedirectedToReplacement: comp.RedirectedToReplacement,
				DebtReduced:             comp.DebtReduced,
				Restitutions:            comp.Restitutions,
			}
			if uerr := t.addDepositCompensated(ctx, dep.DepositID, current.DebitedAmount); uerr != nil {
				return uerr
			}
			stamped, serr := t.stampDisputeCompensation(ctx, current.DisputeID, current.DebitedAmount, t.now)
			if serr != nil {
				return serr
			}
			current = stamped
		}

		fr, ferr := t.syncDisputeFreeze(ctx, dep.SubjectID, current)
		if ferr != nil {
			return ferr
		}
		frozenAfter := t.wallet.Frozen()
		out.FrozeWallet = !frozenBefore && frozenAfter
		out.ThawedWallet = frozenBefore && !frozenAfter
		out.FreezeSuppressed = fr.Suppressed
		out.RemainingFreezes = fr.RemainingHolds

		if out.StateChanged && current.State.Terminal() {
			if werr := t.wakeDeferredWithdrawals(ctx, dep.DepositID); werr != nil {
				return werr
			}
		}

		if cmd.Audit != nil && (out.StateChanged || out.Debited || out.Compensated ||
			out.FrozeWallet || out.ThawedWallet) {
			if aerr := t.recordOpsAudit(ctx, *cmd.Audit, current, out); aerr != nil {
				return aerr
			}
		}

		final, rerr := scanDispute(t.tx.QueryRow(ctx,
			`SELECT `+disputeColumns+` FROM deposit_disputes WHERE dispute_id = $1`, current.DisputeID))
		if rerr != nil {
			return billing.ErrInternal("re-read settled dispute", rerr)
		}
		out.Dispute = final
		return nil
	})
	if err != nil {
		return billing.SettleDisputeResult{}, err
	}
	out.Wallet = wallet
	return out, nil
}

func (t *txn) disputeAmount(dep billing.Deposit, facts billing.ProviderDisputeFacts) (money.Amount, error) {
	if !strings.EqualFold(facts.Currency, dep.Quote.Currency) {
		return 0, billing.ErrConflict("dispute_currency_mismatch",
			"dispute "+facts.DisputeID+" is in "+facts.Currency+" but deposit "+dep.DepositID+
				" was quoted in "+dep.Quote.Currency,
			"B4a-verify", billingcontract.AlertPage)
	}
	if facts.Livemode != dep.Livemode {
		return 0, billing.ErrConflict("dispute_livemode_mismatch",
			"dispute "+facts.DisputeID+" is livemode="+boolText(facts.Livemode)+
				" but deposit "+dep.DepositID+" is livemode="+boolText(dep.Livemode),
			"B4a-band", billingcontract.AlertPage)
	}
	if facts.AmountMinor < 0 {
		return 0, billing.ErrInvalidRequest("a dispute amount cannot be negative")
	}
	scale := dep.Quote.MinorUnitScale
	if scale <= 0 {
		scale = 2
	}
	amount, err := money.FromMinor(facts.AmountMinor, scale)
	if err != nil {
		return 0, billing.ErrInternal("bridge the dispute amount out of minor units", err)
	}
	return amount, nil
}

func boolText(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

func (t *txn) lockDeposit(ctx context.Context, depositID string) (billing.Deposit, error) {
	dep, err := scanDeposit(t.tx.QueryRow(ctx,
		`SELECT `+depositColumns+` FROM deposits WHERE deposit_id = $1::uuid FOR UPDATE`, depositID))
	if err != nil {
		return billing.Deposit{}, billing.ErrInternal("lock deposit", err)
	}
	if dep.WalletID != t.wallet.WalletID {
		return billing.Deposit{}, billing.ErrInvariant("BS-8",
			"deposit "+dep.DepositID+" names a different wallet than the locked one")
	}
	return dep, nil
}

func (t *txn) lockDispute(ctx context.Context, disputeID string) (billing.Dispute, bool, error) {
	d, err := scanDispute(t.tx.QueryRow(ctx,
		`SELECT `+disputeColumns+` FROM deposit_disputes WHERE dispute_id = $1 FOR UPDATE`, disputeID))
	if errors.Is(err, pgx.ErrNoRows) {
		return billing.Dispute{}, false, nil
	}
	if err != nil {
		if pe := billing.AsProtocolError(err); pe != nil && pe.Code == billing.CodeInternal {
			return billing.Dispute{}, false, err
		}
		return billing.Dispute{}, false, billing.ErrInternal("lock dispute", err)
	}
	return d, true, nil
}

func (t *txn) insertDispute(
	ctx context.Context, dep billing.Deposit, cmd billing.SettleDisputeCommand, amount money.Amount,
) (billing.Dispute, error) {
	opened := cmd.Facts.OpenedAt
	if opened.IsZero() {
		opened = t.now
	}
	var closed any
	if cmd.Facts.State.Terminal() {
		closed = t.now
	}
	d, err := scanDispute(t.tx.QueryRow(ctx, `
INSERT INTO deposit_disputes
  (dispute_id, deposit_id, wallet_id, org_public_id, stripe_charge_id,
   stripe_payment_intent_id, livemode, provider_status, reason,
   amount_minor, currency, amount, state, state_at, closed_at, opened_at, evidence_due_at,
   provider)
VALUES ($1, $2::uuid, $3::uuid, $4, $5, nullif($6,''), $7, $8, nullif($9,''),
        $10, $11, $12::numeric, $13, $14, $15, $16, $17, $18)
RETURNING `+disputeColumns,
		cmd.Facts.Key(), dep.DepositID, dep.WalletID, dep.SubjectID, cmd.Facts.ChargeID,
		cmd.Facts.IntentID, cmd.Facts.Livemode, cmd.Facts.Status, cmd.Facts.Reason,
		cmd.Facts.AmountMinor, strings.ToUpper(cmd.Facts.Currency), amount.String(),
		string(cmd.Facts.State), t.now, closed, opened, cmd.Facts.EvidenceDue,
		string(cmd.Facts.Provider)))
	if err != nil {
		return billing.Dispute{}, translateCommitError(err)
	}
	return d, nil
}

func (t *txn) updateDispute(
	ctx context.Context, stored billing.Dispute, cmd billing.SettleDisputeCommand, amount money.Amount,
) (billing.Dispute, error) {
	if stored.DebitApplied() &&
		(stored.Amount != amount || stored.AmountMinor != cmd.Facts.AmountMinor) {
		return billing.Dispute{}, billing.ErrConflict("dispute_amount_revised",
			"dispute "+stored.DisputeID+" was debited against "+stored.Amount.String()+
				" and the provider now reports "+amount.String()+
				"; the withdrawal we accounted for no longer matches the provider's",
			"B4a-verify", billingcontract.AlertPage)
	}
	var closed any
	if cmd.Facts.State.Terminal() {
		if stored.ClosedAt != nil {
			closed = *stored.ClosedAt
		} else {
			closed = t.now
		}
	}
	d, err := scanDispute(t.tx.QueryRow(ctx, `
UPDATE deposit_disputes SET
  state           = $2,
  provider_status = $3,
  reason          = coalesce(nullif($4,''), reason),
  closed_at       = $5,
  evidence_due_at = coalesce($6, evidence_due_at),
  stripe_payment_intent_id = coalesce(stripe_payment_intent_id, nullif($7,'')),
  amount_minor    = $8,
  amount          = $9::numeric
WHERE dispute_id = $1
RETURNING `+disputeColumns,
		stored.DisputeID, string(cmd.Facts.State), cmd.Facts.Status, cmd.Facts.Reason,
		closed, cmd.Facts.EvidenceDue, cmd.Facts.IntentID,
		cmd.Facts.AmountMinor, amount.String()))
	if err != nil {
		return billing.Dispute{}, translateCommitError(err)
	}
	return d, nil
}

func (t *txn) stampDisputeDebit(
	ctx context.Context, disputeID string, plan billing.DisputeReversalPlan, now time.Time,
) (billing.Dispute, error) {
	d, err := scanDispute(t.tx.QueryRow(ctx, `
UPDATE deposit_disputes SET
  debit_settled_at     = $2,
  debited_amount       = $3::numeric,
  platform_loss_amount = $4::numeric,
  debit_wallet_version = $5
WHERE dispute_id = $1 AND debit_settled_at IS NULL
RETURNING `+disputeColumns,
		disputeID, now, plan.Reversal.String(), plan.PlatformLoss.String(),
		t.wallet.Version))
	if errors.Is(err, pgx.ErrNoRows) {
		return billing.Dispute{}, billing.ErrInvariant("B4a-debit-once",
			"dispute "+disputeID+" was debited concurrently; this transaction's reversal is unaccounted for")
	}
	if err != nil {
		return billing.Dispute{}, translateCommitError(err)
	}
	return d, nil
}

func (t *txn) stampDisputeCompensation(
	ctx context.Context, disputeID string, amount money.Amount, now time.Time,
) (billing.Dispute, error) {
	d, err := scanDispute(t.tx.QueryRow(ctx, `
UPDATE deposit_disputes SET
  compensated_at     = $2,
  compensated_amount = $3::numeric
WHERE dispute_id = $1 AND compensated_at IS NULL
RETURNING `+disputeColumns,
		disputeID, now, amount.String()))
	if errors.Is(err, pgx.ErrNoRows) {
		return billing.Dispute{}, billing.ErrInvariant("B4a-compensate-once",
			"dispute "+disputeID+" was compensated concurrently")
	}
	if err != nil {
		return billing.Dispute{}, translateCommitError(err)
	}
	return d, nil
}

func (t *txn) addDepositReversed(ctx context.Context, depositID string, amount money.Amount) error {
	tag, err := t.tx.Exec(ctx, `
UPDATE deposits SET reversed_total = reversed_total + $2::numeric
WHERE deposit_id = $1::uuid`, depositID, amount.String())
	if err != nil {
		return translateCommitError(err)
	}
	if tag.RowsAffected() != 1 {
		return billing.ErrInvariant("B4a-exposure",
			"deposit "+depositID+" could not record a reversal of "+amount.String())
	}
	return nil
}

func (t *txn) addDepositCompensated(ctx context.Context, depositID string, amount money.Amount) error {
	tag, err := t.tx.Exec(ctx, `
UPDATE deposits SET reversal_compensated_total = reversal_compensated_total + $2::numeric
WHERE deposit_id = $1::uuid`, depositID, amount.String())
	if err != nil {
		return translateCommitError(err)
	}
	if tag.RowsAffected() != 1 {
		return billing.ErrInvariant("B4a-exposure",
			"deposit "+depositID+" could not record a compensation of "+amount.String())
	}
	return nil
}

func (t *txn) syncDisputeFreeze(ctx context.Context, subjectID string, d billing.Dispute) (billing.FreezeResult, error) {
	if d.HoldsWallet() {
		return t.acquireFreezeHold(ctx,
			freezeHoldForDispute(subjectID, d.DisputeID, d.DebitWalletVersion, t.now))
	}
	return t.releaseFreezeHold(ctx, billing.ReleaseFreezeHoldCommand{
		SubjectID: subjectID,
		Kind:      billing.FreezeHoldDispute,
		Key:       d.DisputeID,
		Reason: "dispute " + d.DisputeID + " is no longer open (" + string(d.State) +
			") and its withdrawal is accounted for",
		Now: t.now,
	})
}
