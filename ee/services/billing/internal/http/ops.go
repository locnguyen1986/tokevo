package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"

	"tokevo/billing/internal/domain/billing"
)

type OpsAPI struct {
	Store         billing.DepositStore
	Disputes      billing.DisputeStore
	Reconciler    DepositReconciler
	DisputeCloser DisputeCloser
	Refunder      DepositRefunder
	RefundReader  RefundOrderReader
	Activation    billing.ActivationStore
	Customers     ProviderCustomerBinder
	Report        billing.OpsReportStore
	Now           func() time.Time
}

type DisputeCloser interface {
	CloseDisputeManually(ctx context.Context, disputeKey, actor, reason string) (billing.SettleDisputeResult, error)
	DecideWriteOff(ctx context.Context, audit billing.DisputeOpsAuditCommand,
		decision billing.WriteOffDecision) (billing.SettleDisputeResult, error)
}

type DepositReconciler interface {
	ReconcileNow(ctx context.Context, depositID string, candidate billing.ReconcileCandidate) (billing.Deposit, error)
}

type ProviderCustomerBinder interface {
	BindParkedCustomer(ctx context.Context, cmd billing.BindProviderCustomerCommand) error
}

func (o *OpsAPI) now() time.Time {
	if o.Now != nil {
		return o.Now()
	}
	return time.Now().UTC()
}

func (o *OpsAPI) GetInbox(c *gin.Context) {
	now := o.now()
	q := billing.InboxQuery{Now: now, Limit: intQuery(c, "limit", 100)}
	if raw := strings.TrimSpace(c.Query("state")); raw != "" {
		for _, part := range strings.Split(raw, ",") {
			st := billing.InboxState(strings.TrimSpace(part))
			switch st {
			case billing.InboxReceived, billing.InboxProcessing, billing.InboxProcessed, billing.InboxFailed:
				q.States = append(q.States, st)
			default:
				writeError(c, billing.ErrInvalidRequest("unknown inbox state "+string(st)))
				return
			}
		}
	}
	q.MinAge = ageQuery(c)
	events, err := o.Store.ListInboxEvents(c.Request.Context(), q)
	if err != nil {
		writeError(c, err)
		return
	}
	out := make([]opsInboxResponse, 0, len(events))
	for _, e := range events {
		out = append(out, opsInboxToDTO(e, now))
	}
	c.JSON(http.StatusOK, gin.H{"events": out, "count": len(out), "as_of": now})
}

func (o *OpsAPI) GetDeposits(c *gin.Context) {
	now := o.now()
	q := billing.DepositSweepQuery{
		Limit:         intQuery(c, "limit", 100),
		OldestFirst:   true,
		IncludeParked: true,
	}
	if age := ageQuery(c); age > 0 {
		q.CreatedBefore = now.Add(-age)
	}
	deps, err := o.Store.ListNonterminalDeposits(c.Request.Context(), q)
	if err != nil {
		writeError(c, err)
		return
	}
	out := make([]opsDepositResponse, 0, len(deps))
	var oldest float64
	for _, d := range deps {
		dto := opsDepositToDTO(d, now)
		if dto.AgeSeconds > oldest {
			oldest = dto.AgeSeconds
		}
		out = append(out, dto)
	}
	c.JSON(http.StatusOK, gin.H{
		"deposits": out, "count": len(out),
		"oldest_age_seconds": oldest, "as_of": now,
	})
}

func opsActor(c *gin.Context) (string, bool) {
	actor := strings.TrimSpace(servicePrincipal(c))
	return actor, actor != ""
}

func writeMissingOpsActor(c *gin.Context) {
	writeError(c, billing.ErrInternal("no authenticated ops principal on this request", nil))
}

type opsActionRequest struct {
	OnBehalfOf        string `json:"on_behalf_of"`
	Actor             string `json:"actor"`
	Reason            string `json:"reason"`
	Decision          string `json:"decision"`
	CheckoutSessionID string `json:"checkout_session_id"`
	ProviderPaymentID string `json:"provider_payment_id"`
}

func (r opsActionRequest) onBehalfOf() string {
	if v := strings.TrimSpace(r.OnBehalfOf); v != "" {
		return v
	}
	return strings.TrimSpace(r.Actor)
}

const maxOnBehalfOfLen = 255

func requireOnBehalfOfFits(c *gin.Context, onBehalfOf string) bool {
	if utf8.RuneCountInString(onBehalfOf) <= maxOnBehalfOfLen {
		return true
	}
	writeError(c, billing.ErrInvalidRequest(fmt.Sprintf(
		"on_behalf_of is too long: at most %d characters", maxOnBehalfOfLen)))
	return false
}

func (o *OpsAPI) bindOpsAction(c *gin.Context, why string) (opsActionRequest, string, bool) {
	var req opsActionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, billing.ErrInvalidRequest("malformed JSON body"))
		return req, "", false
	}
	actor, ok := o.requireReasonAndActor(c, req.Reason, why)
	if !ok {
		return req, "", false
	}
	if !requireOnBehalfOfFits(c, req.onBehalfOf()) {
		return req, "", false
	}
	return req, actor, true
}

func (o *OpsAPI) requireReasonAndActor(c *gin.Context, reason, why string) (string, bool) {
	if strings.TrimSpace(reason) == "" {
		writeError(c, billing.ErrInvalidRequest("reason is required: "+why))
		return "", false
	}
	actor, ok := opsActor(c)
	if !ok {
		writeMissingOpsActor(c)
		return "", false
	}
	return actor, true
}

func (o *OpsAPI) PostInboxReplay(c *gin.Context) {
	req, actor, ok := o.bindOpsAction(c,
		"an unattributed replay is indistinguishable from a bug")
	if !ok {
		return
	}
	ev, err := o.Store.ReplayInboxEvent(c.Request.Context(),
		c.Param("providerEventId"), actor, req.onBehalfOf(), req.Reason, o.now())
	if err != nil {
		writeError(c, err)
		return
	}
	log.Warn().
		Str("event_id", ev.ProviderEventID).
		Str("actor", actor).
		Str("on_behalf_of", req.onBehalfOf()).
		Str("reason", req.Reason).
		Msg("operator re-opened a provider inbox event")
	c.JSON(http.StatusOK, gin.H{"event": opsInboxToDTO(ev, o.now()), "replayed": true})
}

func (o *OpsAPI) PostDepositClose(c *gin.Context) {
	req, actor, ok := o.bindOpsAction(c,
		"a manual close is a financial decision and it is audited")
	if !ok {
		return
	}
	dep, err := o.Store.CloseDepositManually(c.Request.Context(), billing.CloseDepositCommand{
		DepositID:  c.Param("depositId"),
		Actor:      actor,
		OnBehalfOf: req.onBehalfOf(),
		Reason:     req.Reason,
		Now:        o.now(),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	log.Warn().
		Str("deposit_id", dep.DepositID).
		Str("billing_subject_id", dep.SubjectID).
		Str("actor", actor).
		Str("on_behalf_of", req.onBehalfOf()).
		Str("reason", req.Reason).
		Str("payment_status", string(dep.PaymentStatus)).
		Msg("operator manually closed a deposit")
	c.JSON(http.StatusOK, gin.H{"deposit": opsDepositToDTO(dep, o.now()), "closed": true})
}

func (o *OpsAPI) PostDepositReconcile(c *gin.Context) {
	req, actor, ok := o.bindOpsAction(c, "this verb can move money, so it is audited")
	if !ok {
		return
	}
	if o.Reconciler == nil {
		writeError(c, billing.ErrInternal("no reconciler is wired into the ops surface", nil))
		return
	}
	depositID := c.Param("depositId")
	candidate := strings.TrimSpace(req.CheckoutSessionID)
	candidateIntent := strings.TrimSpace(req.ProviderPaymentID)
	if candidate != "" && candidateIntent != "" {
		writeError(c, billing.ErrInvalidRequest("offer either checkout_session_id or provider_payment_id, not both"))
		return
	}
	if _, err := o.Store.RecordOperatorReconcile(c.Request.Context(), billing.OperatorReconcileCommand{
		DepositID: depositID, Actor: actor, OnBehalfOf: req.onBehalfOf(), Reason: req.Reason,
		CandidateSessionID: candidate, CandidatePaymentIntentID: candidateIntent, Now: o.now(),
	}); err != nil {
		writeError(c, err)
		return
	}
	log.Warn().
		Str("deposit_id", depositID).
		Str("actor", actor).
		Str("on_behalf_of", req.onBehalfOf()).
		Str("reason", req.Reason).
		Str("candidate_session_id", candidate).
		Str("candidate_payment_id", candidateIntent).
		Msg("operator asked for an authoritative provider re-read")

	dep, err := o.Reconciler.ReconcileNow(c.Request.Context(), depositID,
		billing.ReconcileCandidate{SessionID: candidate, PaymentIntentID: candidateIntent})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"deposit":    opsDepositToDTO(dep, o.now()),
		"reconciled": true,
		"credited":   dep.CreditedPrincipal.IsPositive(),
	})
}

func (o *OpsAPI) GetDisputes(c *gin.Context) {
	now := o.now()
	q := billing.DisputeQuery{
		OpenOnly:  strings.TrimSpace(c.Query("state")) != "all",
		SubjectID: strings.TrimSpace(c.Query("billing_subject_id")),
		Now:       now,
		Limit:     intQuery(c, "limit", 100),
	}
	q.MinAge = ageQuery(c)
	rows, err := o.Disputes.ListDisputes(c.Request.Context(), q)
	if err != nil {
		writeError(c, err)
		return
	}
	out := make([]opsDisputeResponse, 0, len(rows))
	var oldest float64
	var frozen int
	for _, r := range rows {
		dto := opsDisputeToDTO(r, now)
		if dto.AgeSeconds > oldest {
			oldest = dto.AgeSeconds
		}
		if dto.WalletFrozen {
			frozen++
		}
		out = append(out, dto)
	}
	c.JSON(http.StatusOK, gin.H{
		"disputes": out, "count": len(out),
		"frozen_wallets": frozen, "oldest_age_seconds": oldest, "as_of": now,
	})
}

func (o *OpsAPI) GetFreezeHolds(c *gin.Context) {
	now := o.now()
	subject := c.Param("billingSubjectId")
	activeOnly := strings.TrimSpace(c.Query("history")) == ""
	holds, err := o.Disputes.ListFreezeHolds(c.Request.Context(), subject, activeOnly)
	if err != nil {
		writeError(c, err)
		return
	}
	out := make([]opsFreezeHoldResponse, 0, len(holds))
	active := 0
	for _, h := range holds {
		if h.Active() {
			active++
		}
		out = append(out, opsFreezeHoldToDTO(h, now))
	}
	c.JSON(http.StatusOK, gin.H{
		"billing_subject_id": subject,
		"holds":              out,
		"active_holds":       active,
		"frozen":             active > 0,
		"as_of":              now,
	})
}

func (o *OpsAPI) PostDisputeClose(c *gin.Context) {
	req, actor, ok := o.bindOpsAction(c,
		"closing a dispute can compensate a reversal, so it is audited")
	if !ok {
		return
	}
	if o.DisputeCloser == nil {
		writeError(c, billing.ErrInternal("no dispute closer is wired into the ops surface", nil))
		return
	}
	disputeID := c.Param("disputeId")
	if err := o.Disputes.RecordDisputeOpsAction(c.Request.Context(), billing.DisputeOpsAuditCommand{
		Action:     "dispute_manual_close",
		DisputeID:  disputeID,
		Actor:      actor,
		OnBehalfOf: req.onBehalfOf(),
		Reason:     req.Reason,
		Now:        o.now(),
	}); err != nil {
		writeError(c, err)
		return
	}
	res, err := o.DisputeCloser.CloseDisputeManually(c.Request.Context(), disputeID, actor, req.Reason)
	if err != nil {
		writeError(c, err)
		return
	}
	log.Warn().
		Str("dispute_id", disputeID).
		Str("actor", actor).
		Str("on_behalf_of", req.onBehalfOf()).
		Str("reason", req.Reason).
		Str("state", string(res.Dispute.State)).
		Bool("compensated", res.Compensated).
		Bool("debited", res.Debited).
		Msg("operator manually closed a dispute")
	c.JSON(http.StatusOK, gin.H{
		"dispute_id":     res.Dispute.DisputeID,
		"state":          string(res.Dispute.State),
		"compensated":    res.Compensated,
		"debited":        res.Debited,
		"thawed_wallet":  res.ThawedWallet,
		"freeze_holds":   res.RemainingFreezes,
		"wallet_frozen":  res.Wallet.Frozen(),
		"closed":         res.Dispute.State.Terminal(),
		"as_of":          o.now(),
		"compensated_at": res.Dispute.CompensatedAt,
	})
}

func (o *OpsAPI) PostDisputeWriteOff(c *gin.Context) {
	req, actor, ok := o.bindOpsAction(c, "this decides whether the customer owes written-off credit, so it is audited")
	if !ok {
		return
	}
	decision := billing.WriteOffDecision(req.Decision)
	if !decision.Valid() {
		writeError(c, billing.ErrInvalidRequest("decision must be customer_debt or platform_loss"))
		return
	}
	if o.DisputeCloser == nil {
		writeError(c, billing.ErrInternal("no dispute closer is wired into the ops surface", nil))
		return
	}
	disputeID := c.Param("disputeId")
	res, err := o.DisputeCloser.DecideWriteOff(c.Request.Context(), billing.DisputeOpsAuditCommand{
		Action:     "dispute_write_off",
		DisputeID:  disputeID,
		Actor:      actor,
		OnBehalfOf: req.onBehalfOf(),
		Reason:     req.Reason,
		Detail:     map[string]any{"decision": req.Decision},
		Now:        o.now(),
	}, decision)
	if err != nil {
		writeError(c, err)
		return
	}
	log.Warn().
		Str("dispute_id", disputeID).
		Str("actor", actor).
		Str("on_behalf_of", req.onBehalfOf()).
		Str("reason", req.Reason).
		Str("decision", req.Decision).
		Str("debt_created", res.Reversal.DebtCreated.String()).
		Str("platform_loss", res.Plan.PlatformLoss.String()).
		Msg("operator decided who bears a chargeback's written-off credit")
	c.JSON(http.StatusOK, gin.H{
		"dispute_id":           res.Dispute.DisputeID,
		"state":                string(res.Dispute.State),
		"decision":             req.Decision,
		"debited_amount":       res.Dispute.DebitedAmount.String(),
		"platform_loss_amount": res.Dispute.PlatformLossAmount.String(),
		"debt_created":         res.Reversal.DebtCreated.String(),
		"wallet_frozen":        res.Wallet.Frozen(),
		"as_of":                o.now(),
	})
}

func (o *OpsAPI) PostFreezeOverride(c *gin.Context) {
	req, actor, ok := o.bindOpsAction(c,
		"an override releases holds this process did not place")
	if !ok {
		return
	}
	subject := c.Param("billingSubjectId")
	if err := o.Disputes.RecordDisputeOpsAction(c.Request.Context(), billing.DisputeOpsAuditCommand{
		Action:     "wallet_freeze_override",
		DisputeID:  subject,
		Actor:      actor,
		OnBehalfOf: req.onBehalfOf(),
		Reason:     req.Reason,
		Now:        o.now(),
	}); err != nil {
		writeError(c, err)
		return
	}
	res, err := o.Disputes.ReleaseFreezeHold(c.Request.Context(), billing.ReleaseFreezeHoldCommand{
		SubjectID: subject,
		Reason:    req.Reason,
		Actor:     actor,
		Force:     true,
		Now:       o.now(),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	log.Warn().
		Str("billing_subject_id", subject).
		Str("actor", actor).
		Str("on_behalf_of", req.onBehalfOf()).
		Str("reason", req.Reason).
		Strs("released_holds", res.ReleasedHolds).
		Bool("thawed", res.ThawedWallet).
		Msg("operator overrode a wallet freeze")
	c.JSON(http.StatusOK, gin.H{
		"billing_subject_id": subject,
		"released_holds":     res.ReleasedHolds,
		"thawed":             res.ThawedWallet,
		"frozen":             res.Wallet.Frozen(),
		"as_of":              o.now(),
	})
}

const maxOpsQueryLimit = 1000

const maxOpsQueryAge = 10 * 365 * 24 * time.Hour

func intQuery(c *gin.Context, name string, def int) int {
	raw := strings.TrimSpace(c.Query(name))
	if raw == "" {
		return def
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v < 0 {
		return def
	}
	return min(v, maxOpsQueryLimit)
}

func ageQuery(c *gin.Context) time.Duration {
	secs, err := strconv.ParseInt(strings.TrimSpace(c.Query("min_age_seconds")), 10, 64)
	if err != nil || secs <= 0 {
		return 0
	}
	return time.Duration(min(secs, int64(maxOpsQueryAge/time.Second))) * time.Second
}
