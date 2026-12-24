package httpapi

import (
	"time"

	"tokevo/billing/internal/domain/billing"
)

type depositResponse struct {
	DepositID     string `json:"deposit_id"`
	Status        string `json:"status"`
	PaymentStatus string `json:"payment_status"`

	CreditedPrincipal        string     `json:"credited_principal"`
	CreditedAt               *time.Time `json:"credited_at,omitempty"`
	DebtRepaidAmount         string     `json:"debt_repaid_amount"`
	RefundedTotal            string     `json:"refunded_total"`
	ReversedTotal            string     `json:"reversed_total"`
	ReversalCompensatedTotal string     `json:"reversal_compensated_total"`
	ReversibleExposure       string     `json:"reversible_exposure"`
	GrantID                  string     `json:"grant_id,omitempty"`

	Quote                 quoteResponse `json:"quote"`
	CreditExpiresAt       *time.Time    `json:"credit_expires_at,omitempty"`
	CreditRefundableUntil *time.Time    `json:"credit_refundable_until,omitempty"`

	Provider             string `json:"provider"`
	Livemode             bool   `json:"livemode"`
	CheckoutSessionID    string `json:"checkout_session_id,omitempty"`
	PaymentIntentID      string `json:"payment_intent_id,omitempty"`
	BalanceTransactionID string `json:"balance_transaction_id,omitempty"`

	FailureCode    string `json:"failure_code,omitempty"`
	FailureMessage string `json:"failure_message,omitempty"`

	NeedsAttention      bool       `json:"needs_attention"`
	NeedsAttentionSince *time.Time `json:"needs_attention_since,omitempty"`

	ManuallyClosedAt  *time.Time `json:"manually_closed_at,omitempty"`
	ManualCloseReason string     `json:"manual_close_reason,omitempty"`

	DepositKind      string       `json:"deposit_kind"`
	ReceiptURL       string       `json:"receipt_url,omitempty"`
	TokevoReceiptURL string       `json:"tokevo_receipt_url,omitempty"`
	PaymentMethod    *cardSummary `json:"payment_method,omitempty"`

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type cardSummary struct {
	Brand string `json:"brand"`
	Last4 string `json:"last4"`
}

func tokevoReceiptPath(depositID string) string {
	return "/v1/billing/deposits/" + depositID + "/receipt"
}

func depositToDTOWith(d billing.Deposit, mode billing.ReceiptMode, providerHasReceipt bool) depositResponse {
	out := depositToDTO(d)
	if !mode.PublishesProviderReceipt() || !providerHasReceipt {
		out.ReceiptURL = ""
	}
	if d.PaymentStatus == billing.PaymentSucceeded {
		out.TokevoReceiptURL = tokevoReceiptPath(d.DepositID)
	}
	return out
}

type quoteResponse struct {
	FeeScheduleID  string    `json:"fee_schedule_id"`
	Currency       string    `json:"currency"`
	PrincipalMinor int64     `json:"principal_minor"`
	FeeMinor       int64     `json:"fee_minor"`
	TaxMinor       int64     `json:"tax_minor"`
	GrossMinor     int64     `json:"gross_minor"`
	Principal      string    `json:"principal"`
	QuotedAt       time.Time `json:"quoted_at"`
}

func depositToDTO(d billing.Deposit) depositResponse {
	out := depositResponse{
		DepositID:                d.DepositID,
		Status:                   d.DisplayStatus(),
		PaymentStatus:            string(d.PaymentStatus),
		CreditedPrincipal:        d.CreditedPrincipal.String(),
		CreditedAt:               d.CreditedAt,
		DebtRepaidAmount:         d.DebtRepaidAmount.String(),
		RefundedTotal:            d.RefundedTotal.String(),
		ReversedTotal:            d.ReversedTotal.String(),
		ReversalCompensatedTotal: d.ReversalCompensatedTotal.String(),
		ReversibleExposure:       d.ReversibleExposure.String(),
		GrantID:                  d.GrantID,
		Quote: quoteResponse{
			FeeScheduleID:  d.Quote.ScheduleID,
			Currency:       d.Quote.Currency,
			PrincipalMinor: d.Quote.PrincipalMinor,
			FeeMinor:       d.Quote.FeeMinor,
			TaxMinor:       d.Quote.TaxMinor,
			GrossMinor:     d.Quote.GrossMinor,
			Principal:      d.Quote.PrincipalAmount.String(),
			QuotedAt:       d.Quote.QuotedAt,
		},
		CreditExpiresAt:       d.CreditExpiresAt,
		CreditRefundableUntil: d.CreditRefundableUntil,
		Provider:              string(d.Provider),
		Livemode:              d.Livemode,
		CheckoutSessionID:     d.ProviderSessionID,
		PaymentIntentID:       d.ProviderPaymentID,
		BalanceTransactionID:  d.ProviderSettlementID,
		FailureCode:           d.FailureCode,
		FailureMessage:        d.FailureMessage,
		NeedsAttention:        d.Parked() && d.ManuallyClosedAt == nil,
		NeedsAttentionSince:   d.ParkedAt,
		ManuallyClosedAt:      d.ManuallyClosedAt,
		ManualCloseReason:     d.ManualCloseReason,
		DepositKind:           string(d.Kind),
		ReceiptURL:            d.ProviderReceiptURL,
		CreatedAt:             d.CreatedAt,
		UpdatedAt:             d.UpdatedAt,
	}
	if d.CardBrand != "" || d.CardLast4 != "" {
		out.PaymentMethod = &cardSummary{Brand: d.CardBrand, Last4: d.CardLast4}
	}
	return out
}

type checkoutOutcomeResponse struct {
	DepositID string `json:"deposit_id"`
	Status    string `json:"status"`
	Credited  string `json:"credited"`
	Currency  string `json:"currency"`
}

func checkoutOutcomeToDTO(d billing.Deposit) checkoutOutcomeResponse {
	return checkoutOutcomeResponse{
		DepositID: d.DepositID,
		Status:    d.DisplayStatus(),
		Credited:  d.CreditedPrincipal.String(),
		Currency:  d.Quote.Currency,
	}
}

type opsDepositResponse struct {
	depositResponse
	AgeSeconds        float64    `json:"age_seconds"`
	ReconcileAttempts int        `json:"reconcile_attempts"`
	NextReconcileAt   time.Time  `json:"next_reconcile_at"`
	LastReconciledAt  *time.Time `json:"last_reconciled_at,omitempty"`
	LastError         string     `json:"last_error,omitempty"`
	ParkedAt          *time.Time `json:"parked_at,omitempty"`
	ParkReason        string     `json:"park_reason,omitempty"`
	SubjectID         string     `json:"billing_subject_id"`
}

func opsDepositToDTO(d billing.Deposit, now time.Time) opsDepositResponse {
	return opsDepositResponse{
		depositResponse:   depositToDTO(d),
		AgeSeconds:        now.Sub(d.CreatedAt).Seconds(),
		ReconcileAttempts: d.ReconcileAttempts,
		NextReconcileAt:   d.NextReconcileAt,
		LastReconciledAt:  d.LastReconciledAt,
		LastError:         d.LastError,
		ParkedAt:          d.ParkedAt,
		ParkReason:        d.ParkReason,
		SubjectID:         d.SubjectID,
	}
}

type opsInboxResponse struct {
	ProviderEventID   string     `json:"provider_event_id"`
	Provider          string     `json:"provider"`
	EventType         string     `json:"event_type"`
	State             string     `json:"state"`
	Livemode          bool       `json:"livemode"`
	AgeSeconds        float64    `json:"age_seconds"`
	Attempts          int        `json:"attempts"`
	NextAttemptAt     time.Time  `json:"next_attempt_at"`
	LastError         string     `json:"last_error,omitempty"`
	SettlementCommand string     `json:"settlement_command,omitempty"`
	DepositID         string     `json:"deposit_id,omitempty"`
	ClaimedBy         string     `json:"claimed_by,omitempty"`
	ClaimExpiresAt    *time.Time `json:"claim_expires_at,omitempty"`
	ReplayedAt        *time.Time `json:"replayed_at,omitempty"`
	ReplayedBy        string     `json:"replayed_by,omitempty"`
	ReceivedAt        time.Time  `json:"received_at"`
	ProcessedAt       *time.Time `json:"processed_at,omitempty"`
	Outcome           string     `json:"outcome,omitempty"`
	OutcomeDetail     string     `json:"outcome_detail,omitempty"`
}

func opsInboxToDTO(e billing.PaymentEvent, now time.Time) opsInboxResponse {
	return opsInboxResponse{
		ProviderEventID:   e.ProviderEventID,
		Provider:          e.Provider,
		EventType:         e.EventType,
		State:             string(e.State),
		Livemode:          e.Livemode,
		AgeSeconds:        e.Age(now).Seconds(),
		Attempts:          e.Attempts,
		NextAttemptAt:     e.NextAttemptAt,
		LastError:         e.LastError,
		SettlementCommand: e.SettlementCommand,
		DepositID:         e.DepositID,
		ClaimedBy:         e.ClaimedBy,
		ClaimExpiresAt:    e.ClaimExpiresAt,
		ReplayedAt:        e.ReplayedAt,
		ReplayedBy:        e.ReplayedBy,
		ReceivedAt:        e.ReceivedAt,
		ProcessedAt:       e.ProcessedAt,
		Outcome:           string(e.Outcome),
		OutcomeDetail:     e.OutcomeDetail,
	}
}

type opsDisputeResponse struct {
	DisputeID         string     `json:"dispute_id"`
	Provider          string     `json:"provider"`
	ProviderDisputeID string     `json:"provider_dispute_id"`
	DepositID         string     `json:"deposit_id"`
	SubjectID         string     `json:"billing_subject_id"`
	State             string     `json:"state"`
	ProviderStatus    string     `json:"provider_status"`
	Reason            string     `json:"reason,omitempty"`
	ProviderChargeID  string     `json:"provider_charge_id"`
	Livemode          bool       `json:"livemode"`
	Amount            string     `json:"amount"`
	Debited           string     `json:"debited_amount"`
	PlatformLoss      string     `json:"platform_loss_amount"`
	Compensated       string     `json:"compensated_amount"`
	OpenedAt          time.Time  `json:"opened_at"`
	AgeSeconds        float64    `json:"age_seconds"`
	StateAt           time.Time  `json:"state_at"`
	EvidenceDue       *time.Time `json:"evidence_due_at,omitempty"`
	ClosedAt          *time.Time `json:"closed_at,omitempty"`
	DebitedAt         *time.Time `json:"debit_settled_at,omitempty"`
	WriteOffReview    string     `json:"write_off_review_amount"`

	WalletFrozen      bool   `json:"wallet_frozen"`
	FrozenReason      string `json:"wallet_frozen_reason,omitempty"`
	ActiveFreezeHolds int    `json:"active_freeze_holds"`
	OutstandingDebt   string `json:"outstanding_debt"`
}

func opsDisputeToDTO(l billing.DisputeListing, now time.Time) opsDisputeResponse {
	d := l.Dispute
	return opsDisputeResponse{
		DisputeID:         d.DisputeID,
		Provider:          string(d.Provider),
		ProviderDisputeID: d.ProviderDisputeID,
		DepositID:         d.DepositID,
		SubjectID:         d.SubjectID,
		State:             string(d.State),
		ProviderStatus:    d.ProviderStatus,
		Reason:            d.Reason,
		ProviderChargeID:  d.ChargeID,
		Livemode:          d.Livemode,
		Amount:            d.Amount.String(),
		Debited:           d.DebitedAmount.String(),
		PlatformLoss:      d.PlatformLossAmount.String(),
		Compensated:       d.CompensatedAmount.String(),
		OpenedAt:          d.OpenedAt,
		AgeSeconds:        d.Age(now).Seconds(),
		StateAt:           d.StateAt,
		EvidenceDue:       d.EvidenceDue,
		ClosedAt:          d.ClosedAt,
		DebitedAt:         d.DebitSettledAt,
		WriteOffReview:    l.WriteOffReview.String(),

		WalletFrozen:      l.WalletFrozen,
		FrozenReason:      l.FrozenReason,
		ActiveFreezeHolds: l.ActiveFreezeHolds,
		OutstandingDebt:   l.OutstandingDebt.String(),
	}
}

type opsFreezeHoldResponse struct {
	HoldID        int64      `json:"hold_id"`
	Kind          string     `json:"kind"`
	Key           string     `json:"key"`
	Reason        string     `json:"reason"`
	Actor         string     `json:"actor,omitempty"`
	PlacedAt      time.Time  `json:"placed_at"`
	AgeSeconds    float64    `json:"age_seconds"`
	ReleasedAt    *time.Time `json:"released_at,omitempty"`
	ReleaseReason string     `json:"release_reason,omitempty"`
	ReleaseActor  string     `json:"release_actor,omitempty"`
}

func opsFreezeHoldToDTO(h billing.FreezeHold, now time.Time) opsFreezeHoldResponse {
	return opsFreezeHoldResponse{
		HoldID:        h.HoldID,
		Kind:          string(h.Kind),
		Key:           h.Key,
		Reason:        h.Reason,
		Actor:         h.Actor,
		PlacedAt:      h.PlacedAt,
		AgeSeconds:    h.Age(now).Seconds(),
		ReleasedAt:    h.ReleasedAt,
		ReleaseReason: h.ReleaseReason,
		ReleaseActor:  h.ReleaseActor,
	}
}
