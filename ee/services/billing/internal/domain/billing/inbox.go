package billing

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"tokevo/contract/billingcontract"
)

type InboxState string

const (
	InboxReceived   InboxState = "received"
	InboxProcessing InboxState = "processing"
	InboxProcessed  InboxState = "processed"
	InboxFailed     InboxState = "failed"
)

type PaymentEvent struct {
	ProviderEventID string
	Provider        string
	EventType       string
	Livemode        bool
	APIVersion      string
	Payload         json.RawMessage

	State             InboxState
	SettlementCommand string
	DepositID         string

	ClaimedBy       string
	ClaimedAt       *time.Time
	ClaimExpiresAt  *time.Time
	ClaimGeneration int64
	ReplayedAt      *time.Time
	ReplayedBy      string

	Outcome       InboxOutcome
	OutcomeDetail string

	Attempts      int
	NextAttemptAt time.Time
	LastError     string

	ReceivedAt  time.Time
	ProcessedAt *time.Time
	UpdatedAt   time.Time
}

func (e PaymentEvent) Age(now time.Time) time.Duration { return now.Sub(e.ReceivedAt) }

func (e PaymentEvent) Stuck(now time.Time, threshold time.Duration) bool {
	return e.State != InboxProcessed && e.Age(now) >= threshold
}

func (e PaymentEvent) Claim() InboxClaim {
	return InboxClaim{
		ProviderEventID: e.ProviderEventID,
		ClaimedBy:       e.ClaimedBy,
		Generation:      e.ClaimGeneration,
	}
}

type InboxClaim struct {
	ProviderEventID string
	ClaimedBy       string
	Generation      int64
}

func ErrInboxClaimFenced(claim InboxClaim) *ProtocolError {
	return &ProtocolError{
		Code: billingcontract.CodeFencedOut, Status: http.StatusConflict,
		Message: "inbox event " + claim.ProviderEventID + " is no longer claimed by " +
			claim.ClaimedBy + " at generation " + strconv.FormatInt(claim.Generation, 10) +
			"; another worker or an operator holds it now",
		Rule: "B3-inbox-fence", Alert: billingcontract.AlertNone,
	}
}

type InboxResult struct {
	SettlementCommand string
	DepositID         string
	DisputeID         string
	Outcome           InboxOutcome
	Detail            string
}

type InboxOutcome string

const (
	OutcomeIgnored           InboxOutcome = "ignored"
	OutcomeUnattributed      InboxOutcome = "unattributed"
	OutcomeStatusRecorded    InboxOutcome = "status_recorded"
	OutcomeRegressionRefused InboxOutcome = "regression_refused"
	OutcomeCredited          InboxOutcome = "credited"
	OutcomeCreditReplayed    InboxOutcome = "credit_replayed"
	OutcomeStatusReconciled  InboxOutcome = "status_reconciled"

	OutcomeDisputeRecorded          InboxOutcome = "dispute_recorded"
	OutcomeDisputeDebited           InboxOutcome = "dispute_debited"
	OutcomeDisputeCompensated       InboxOutcome = "dispute_compensated"
	OutcomeDisputeTransitionRefused InboxOutcome = "dispute_transition_refused"
	OutcomeExternalRefundReversed   InboxOutcome = "external_refund_reversed"
	OutcomeExternalRefundNoExposure InboxOutcome = "external_refund_no_exposure"
	OutcomeInternalRefund           InboxOutcome = "internal_refund_skipped"
	OutcomeRefundNotSettled         InboxOutcome = "refund_not_settled"
)

func DepositCreditCommand(depositID string) string { return "deposit:" + depositID + ":credit" }

func InboxBackoff(attempts int) time.Duration {
	const (
		base = 10 * time.Second
		cap_ = 15 * time.Minute
	)
	d := base
	for i := 1; i < attempts && d < cap_; i++ {
		d *= 3
	}
	if d > cap_ {
		return cap_
	}
	return d
}
