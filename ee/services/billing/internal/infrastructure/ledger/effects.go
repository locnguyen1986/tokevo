package ledger

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"tokevo/billing/internal/domain/billing"
	"tokevo/billing/internal/domain/money"
	"tokevo/contract/billingcontract"
)

type effect struct {
	Type                billingcontract.EffectType
	Source              string
	Amount              money.Amount
	LinkedChargeEventID string
	LinkedEffectID      string
	Payload             map[string]any
}

func (t *txn) appendEffect(ctx context.Context, e effect) (billing.EffectResult, error) {
	if t.wallet == nil {
		return billing.EffectResult{}, billing.ErrInternal("appendEffect requires a locked wallet", nil)
	}
	if e.Source == "" {
		return billing.EffectResult{}, billing.ErrInvalidRequest(
			"an effect must carry a non-empty source_id: it is its idempotency key (LG-7)")
	}
	if e.Amount.IsZero() {
		return billing.EffectResult{}, billing.ErrInvariant("LG-7a",
			"a zero-amount "+string(e.Type)+" effect is not a lawful ledger row")
	}
	if sign := e.Type.EffectSign(); sign != 0 {
		if (sign > 0) != e.Amount.IsPositive() {
			return billing.EffectResult{}, billing.ErrInvariant("LG-7a",
				"effect "+string(e.Type)+" requires the opposite sign to "+e.Amount.String())
		}
	}
	payload, err := json.Marshal(orEmptyMap(e.Payload))
	if err != nil {
		return billing.EffectResult{}, billing.ErrInternal("marshal effect payload", err)
	}
	id := uuid.NewString()
	var linkedCharge, linkedEffect any
	if e.LinkedChargeEventID != "" {
		linkedCharge = e.LinkedChargeEventID
	}
	if e.LinkedEffectID != "" {
		linkedEffect = e.LinkedEffectID
	}

	var inserted string
	err = t.tx.QueryRow(ctx, `
INSERT INTO ledger_effects
  (effect_id, wallet_id, org_public_id, effect_type, source_id, amount, currency,
   linked_charge_event_id, linked_effect_id, payload)
VALUES ($1, $2, $3, $4, $5, $6::numeric, 'USD', $7, $8, $9)
ON CONFLICT (effect_type, source_id) DO NOTHING
RETURNING effect_id`,
		id, t.wallet.WalletID, t.wallet.OrgPublicID, string(e.Type), e.Source,
		e.Amount.String(), linkedCharge, linkedEffect, payload).Scan(&inserted)
	switch {
	case err == nil:
		t.dLedger, err = money.Add(t.dLedger, e.Amount)
		if err != nil {
			return billing.EffectResult{}, billing.ErrInternal("ledger delta overflowed", err)
		}
		return billing.EffectResult{EffectID: inserted, Amount: e.Amount}, nil
	case !errors.Is(err, pgx.ErrNoRows):
		return billing.EffectResult{}, translateCommitError(err)
	}

	var (
		storedID, storedWallet, storedCurrency string
		storedAmount                           string
		storedCharge, storedLinkedEffect       *string
		storedPayload                          []byte
	)
	if err := t.tx.QueryRow(ctx, `
SELECT effect_id, wallet_id, amount::text, currency, linked_charge_event_id,
       linked_effect_id::text, payload
FROM ledger_effects WHERE effect_type = $1 AND source_id = $2`,
		string(e.Type), e.Source).Scan(&storedID, &storedWallet, &storedAmount,
		&storedCurrency, &storedCharge, &storedLinkedEffect, &storedPayload); err != nil {
		return billing.EffectResult{}, billing.ErrInternal("read conflicting effect", err)
	}
	storedMoney, perr := money.Parse(storedAmount)
	if perr != nil {
		return billing.EffectResult{}, billing.ErrInvariant("LG-I2",
			fmt.Sprintf("stored effect %s amount %q does not parse: %v", storedID, storedAmount, perr))
	}
	sameCharge := derefEq(storedCharge, e.LinkedChargeEventID)
	sameLinkedEffect := derefEq(storedLinkedEffect, e.LinkedEffectID)
	samePayload, payloadProblem := semanticPayloadEqual(e.Type, storedPayload, e.Payload)
	if storedWallet == t.wallet.WalletID && storedMoney == e.Amount && storedCurrency == "USD" &&
		sameCharge && sameLinkedEffect && samePayload {
		return billing.EffectResult{EffectID: storedID, Duplicate: true, Amount: storedMoney}, nil
	}
	detail := "asserting " + storedMoney.String() + ", now asserting " + e.Amount.String()
	if payloadProblem != "" {
		detail = payloadProblem
	}
	return billing.EffectResult{}, billing.ErrConflict("effect_semantics_conflict",
		"effect ("+string(e.Type)+", "+e.Source+") already exists "+detail,
		"LG-7", billingcontract.AlertPage)
}

func derefEq(stored *string, incoming string) bool {
	if stored == nil {
		return incoming == ""
	}
	return *stored == incoming
}

var semanticPayloadFields = map[billingcontract.EffectType][]string{
	billingcontract.EffectSpendCapture:         {"pricing_version"},
	billingcontract.EffectReversal:             {"deposit_id"},
	billingcontract.EffectReversalCompensation: {"deposit_id"},
	billingcontract.EffectChargeCorrectionCred: {"evidence_id"},
	billingcontract.EffectManualAdjustment:     {"reason", "actor", "approver"},
	billingcontract.EffectRefundDebit:          {"provider_refund_id"},
}

func semanticPayloadEqual(kind billingcontract.EffectType, stored []byte, incoming map[string]any) (bool, string) {
	fields := semanticPayloadFields[kind]
	if len(fields) == 0 {
		return true, ""
	}
	var storedMap map[string]any
	if len(stored) > 0 {
		if err := json.Unmarshal(stored, &storedMap); err != nil {
			return false, "the stored payload is not readable JSON"
		}
	}
	for _, f := range fields {
		a, _ := storedMap[f].(string)
		b, _ := incoming[f].(string)
		if a != b {
			return false, "asserting " + f + " " + quote(a) + ", now asserting " + quote(b)
		}
	}
	return true, ""
}

func quote(s string) string { return "\"" + s + "\"" }

func orEmptyMap(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

const grantColumns = `grant_id, wallet_id, org_public_id, kind, source_key,
	original::text, spend_allocations::text, refunds::text, expiries::text,
	revocation_allocations::text, merge_transfers_out::text, restorations::text,
	remaining::text, spend_priority, expires_at, refundable_until,
	refund_reservation_state, coalesce(original_lot_id::text,''), expiry_extended,
	provenance, counts_as_purchased_principal, created_at`

func scanGrant(row pgx.Row) (billing.Grant, error) {
	var (
		g                                                                  billing.Grant
		orig, spend, refunds, expiries, revoc, mergeOut, restor, remaining string
		provenance                                                         []byte
	)
	if err := row.Scan(
		&g.GrantID, &g.WalletID, &g.OrgPublicID, &g.Kind, &g.SourceKey,
		&orig, &spend, &refunds, &expiries, &revoc, &mergeOut, &restor, &remaining,
		&g.SpendPriority, &g.ExpiresAt, &g.RefundableUntil,
		&g.RefundReservation, &g.OriginalLotID, &g.ExpiryExtended,
		&provenance, &g.CountsAsPurchasedPrincipal, &g.CreatedAt,
	); err != nil {
		return billing.Grant{}, err
	}
	if len(provenance) > 0 {
		if err := json.Unmarshal(provenance, &g.Provenance); err != nil {
			return billing.Grant{}, fmt.Errorf("ledger: grant %s provenance: %w", g.GrantID, err)
		}
	}
	for _, f := range []struct {
		dst *money.Amount
		src string
		col string
	}{
		{&g.Original, orig, "original"},
		{&g.SpendAllocations, spend, "spend_allocations"},
		{&g.Refunds, refunds, "refunds"},
		{&g.Expiries, expiries, "expiries"},
		{&g.RevocationAllocations, revoc, "revocation_allocations"},
		{&g.MergeTransfersOut, mergeOut, "merge_transfers_out"},
		{&g.Restorations, restor, "restorations"},
		{&g.Remaining, remaining, "remaining"},
	} {
		v, err := money.Parse(f.src)
		if err != nil {
			return billing.Grant{}, fmt.Errorf("ledger: grant %s.%s = %q: %w", g.GrantID, f.col, f.src, err)
		}
		*f.dst = v
	}
	return g, nil
}

func (t *txn) loadSpendableLots(ctx context.Context, now time.Time) ([]billing.Grant, error) {
	rows, err := t.tx.Query(ctx, `
SELECT `+grantColumns+`
FROM credit_grants
WHERE wallet_id = $1
  AND remaining > 0
  AND refund_reservation_state = 'NONE'
  AND (expires_at IS NULL OR expires_at > $2)
ORDER BY spend_priority ASC, expires_at ASC NULLS LAST, created_at ASC, grant_id ASC`,
		t.wallet.WalletID, now)
	if err != nil {
		return nil, billing.ErrInternal("load spendable lots", err)
	}
	defer rows.Close()
	var out []billing.Grant
	for rows.Next() {
		g, serr := scanGrant(rows)
		if serr != nil {
			return nil, billing.ErrInvariant("LG-I2", serr.Error())
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (t *txn) activeHolds(ctx context.Context) (map[string]money.Amount, error) {
	rows, err := t.tx.Query(ctx, `
SELECT aa.grant_id, sum(aa.amount)::text
FROM authorization_allocations aa
JOIN credit_authorizations ca ON ca.charge_event_id = aa.charge_event_id
WHERE aa.wallet_id = $1
  AND aa.released_at IS NULL
  AND ca.state IN ('ACTIVE','STRANDED')
GROUP BY aa.grant_id`, t.wallet.WalletID)
	if err != nil {
		return nil, billing.ErrInternal("load active holds", err)
	}
	defer rows.Close()
	holds := map[string]money.Amount{}
	for rows.Next() {
		var id, amt string
		if err := rows.Scan(&id, &amt); err != nil {
			return nil, billing.ErrInternal("scan active hold", err)
		}
		v, perr := money.Parse(amt)
		if perr != nil {
			return nil, billing.ErrInvariant("LG-I2", "hold total for lot "+id+" does not parse: "+amt)
		}
		holds[id] = v
	}
	return holds, rows.Err()
}

var allocationSQL = map[string]struct{ column, remaining string }{
	"spend": {"spend_allocations", `original - (spend_allocations + $3::numeric) - refunds - expiries
		- revocation_allocations - merge_transfers_out + restorations`},
	"refund": {"refunds", `original - spend_allocations - (refunds + $3::numeric) - expiries
		- revocation_allocations - merge_transfers_out + restorations`},
	"expiry": {"expiries", `original - spend_allocations - refunds - (expiries + $3::numeric)
		- revocation_allocations - merge_transfers_out + restorations`},
	"revocation": {"revocation_allocations", `original - spend_allocations - refunds - expiries
		- (revocation_allocations + $3::numeric) - merge_transfers_out + restorations`},
	"merge_transfer_out": {"merge_transfers_out", `original - spend_allocations - refunds - expiries
		- revocation_allocations - (merge_transfers_out + $3::numeric) + restorations`},
	"restoration": {"restorations", `original - spend_allocations - refunds - expiries
		- revocation_allocations - merge_transfers_out + (restorations + $3::numeric)`},
}

func (t *txn) applyAllocation(ctx context.Context, kind, sourceID string, alloc billing.Allocation) error {
	spec, ok := allocationSQL[kind]
	if !ok {
		return billing.ErrInternal("unknown allocation kind "+kind, nil)
	}
	tag, err := t.tx.Exec(ctx, `
INSERT INTO grant_allocations (grant_id, wallet_id, kind, source_id, ordinal, amount)
VALUES ($1, $2, $3, $4, $5, $6::numeric)
ON CONFLICT (kind, source_id, grant_id) DO NOTHING`,
		alloc.GrantID, t.wallet.WalletID, kind, sourceID, alloc.Ordinal, alloc.Amount.String())
	if err != nil {
		return translateCommitError(err)
	}
	if tag.RowsAffected() == 0 {
		var storedAmount string
		var storedOrdinal int
		if serr := t.tx.QueryRow(ctx, `
SELECT amount::text, ordinal FROM grant_allocations
WHERE kind = $1 AND source_id = $2 AND grant_id = $3`,
			kind, sourceID, alloc.GrantID).Scan(&storedAmount, &storedOrdinal); serr != nil {
			return billing.ErrInternal("read conflicting allocation", serr)
		}
		stored, perr := money.Parse(storedAmount)
		if perr != nil {
			return billing.ErrInvariant("LG-I2", "stored allocation amount "+storedAmount+" does not parse")
		}
		if stored != alloc.Amount || storedOrdinal != alloc.Ordinal {
			return billing.ErrConflict("allocation_semantics_conflict",
				"allocation ("+kind+", "+sourceID+", lot "+alloc.GrantID+") already holds "+
					stored.String()+" at ordinal "+itoa(storedOrdinal)+", now asserting "+
					alloc.Amount.String()+" at ordinal "+itoa(alloc.Ordinal),
				"LG-7", billingcontract.AlertPage)
		}
		return nil
	}
	tag, err = t.tx.Exec(ctx, fmt.Sprintf(`
UPDATE credit_grants SET
  %s = %s + $3::numeric,
  remaining = %s,
  updated_at = now()
WHERE grant_id = $1 AND wallet_id = $2`, spec.column, spec.column, spec.remaining),
		alloc.GrantID, t.wallet.WalletID, alloc.Amount.String())
	if err != nil {
		return translateCommitError(err)
	}
	if tag.RowsAffected() != 1 {
		return billing.ErrInvariant("LG-2",
			"lot "+alloc.GrantID+" does not belong to the locked wallet")
	}
	return t.trackLotDelta(kind, alloc.Amount)
}

func (t *txn) trackLotDelta(kind string, delta money.Amount) error {
	var err error
	if kind == "restoration" {
		t.dGrantRem, err = money.Add(t.dGrantRem, delta)
	} else {
		t.dGrantRem, err = money.Sub(t.dGrantRem, delta)
	}
	if err != nil {
		return billing.ErrInternal("grant remaining delta overflowed", err)
	}
	return nil
}
