package httpapi

import (
	"context"
	"github.com/rs/zerolog/log"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"tokevo/billing/internal/domain/billing"
	"tokevo/contract/billingcontract"
)

type API struct {
	Store           billing.Store
	Now             func() time.Time
	SubjectResolver *SubjectResolver
	StatusPolicy    billing.StatusPolicy
	Lifecycle       LifecycleIngest
	Currency        string
	FeeSchedules    FeeScheduleSource
	SubjectKinds    billing.SubjectKindReader
}

type FeeScheduleSource interface {
	ActiveFeeSchedule(ctx context.Context, currency string, at time.Time, isPersonal bool) (billing.FeeSchedule, error)
}

func (a *API) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now().UTC()
}

func (a *API) PostAuthorization(c *gin.Context) {
	var req authorizeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, billing.ErrInvalidRequest("malformed JSON body"))
		return
	}
	if req.ChargeEventID == "" {
		writeError(c, billing.ErrInvalidRequest("charge_event_id is required; billing never mints it (AZ-6)"))
		return
	}
	if req.Currency == "" || req.PricingVersion == "" {
		writeError(c, billing.ErrInvalidRequest("currency and pricing_version are part of the authorization's semantic core and are required"))
		return
	}
	if req.OperationEpoch.IsZero() {
		writeError(c, billing.ErrInvalidRequest("operation_epoch is required (AZ-17)"))
		return
	}
	maxAmount, err := parseAmount("max_amount", req.MaxAmount)
	if err != nil {
		writeError(c, err)
		return
	}

	res, err := a.Store.Authorize(c.Request.Context(), billing.AuthorizeCommand{
		ChargeEventID:  req.ChargeEventID,
		SubjectID:      req.SubjectID,
		MaxAmount:      maxAmount,
		Currency:       req.Currency,
		PricingVersion: req.PricingVersion,
		OperationEpoch: req.OperationEpoch.UTC(),
		OpID:           req.OpID,
		DeadlineAt:     req.DeadlineAt,
		Now:            a.now(),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	a.writeOperation(c, res)
}

func (a *API) PostResolve(c *gin.Context) {
	chargeEventID := c.Param("chargeEventId")
	if chargeEventID == "" {
		writeError(c, billing.ErrInvalidRequest("charge_event_id path parameter is required"))
		return
	}
	var req resolveRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, billing.ErrInvalidRequest("malformed JSON body"))
		return
	}
	if req.OperationEpoch.IsZero() {
		writeError(c, billing.ErrInvalidRequest("operation_epoch is required (AZ-17)"))
		return
	}
	if req.OccurredAt.IsZero() {
		writeError(c, billing.ErrInvalidRequest("occurred_at is required on a resolution (AT-19c)"))
		return
	}
	now := a.now()
	resolution, err := req.toResolution(now)
	if err != nil {
		writeError(c, err)
		return
	}
	res, err := a.Store.Resolve(c.Request.Context(), billing.ResolveCommand{
		ChargeEventID:  chargeEventID,
		Resolution:     resolution,
		OperationEpoch: req.OperationEpoch.UTC(),
		OpID:           req.OpID,
		Now:            now,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	a.writeOperation(c, res)
}

func (a *API) PostCancel(c *gin.Context) {
	chargeEventID := c.Param("chargeEventId")
	if chargeEventID == "" {
		writeError(c, billing.ErrInvalidRequest("charge_event_id path parameter is required"))
		return
	}
	var req cancelRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, billing.ErrInvalidRequest("malformed JSON body"))
		return
	}
	if req.OperationEpoch.IsZero() {
		writeError(c, billing.ErrInvalidRequest("operation_epoch is required (AZ-17)"))
		return
	}
	if strings.TrimSpace(req.CancelReason) == "" {
		writeError(c, billing.ErrInvalidRequest("cancel_reason is required"))
		return
	}
	if strings.TrimSpace(req.NonContactProof) == "" {
		writeError(c, &billing.ProtocolError{
			Code: billing.CodeInvalidRequest, Status: http.StatusUnprocessableEntity,
			Message: "non_contact_proof is required on a cancel (AZ-10)",
			Rule:    "AZ-10", Alert: billingcontract.AlertWarn, NoStore: true,
		})
		return
	}
	res, err := a.Store.Cancel(c.Request.Context(), billing.CancelCommand{
		ChargeEventID:   chargeEventID,
		CancelReason:    req.CancelReason,
		NonContactProof: req.NonContactProof,
		OperationEpoch:  req.OperationEpoch.UTC(),
		OpID:            req.OpID,
		Now:             a.now(),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	a.writeOperation(c, res)
}

func (a *API) PostStrand(c *gin.Context) {
	chargeEventID := c.Param("chargeEventId")
	if chargeEventID == "" {
		writeError(c, billing.ErrInvalidRequest("charge_event_id path parameter is required"))
		return
	}
	var req strandRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, billing.ErrInvalidRequest("malformed JSON body"))
		return
	}
	if req.OperationEpoch.IsZero() {
		writeError(c, billing.ErrInvalidRequest("operation_epoch is required (AZ-17)"))
		return
	}
	res, err := a.Store.Strand(c.Request.Context(), billing.StrandCommand{
		ChargeEventID:  chargeEventID,
		StrandReason:   req.StrandReason,
		OperationEpoch: req.OperationEpoch.UTC(),
		OpID:           req.OpID,
		Now:            a.now(),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	a.writeOperation(c, res)
}

func (a *API) writeOperation(c *gin.Context, res billing.OperationResult) {
	logRefusal(res.Alert, res.Code, res.Problem)
	if res.NoStore {
		c.Header("Cache-Control", "no-store")
	}
	if res.HTTPStatus >= 400 {
		rule, _ := splitRule(res.Problem)
		c.AbortWithStatusJSON(res.HTTPStatus, gin.H{
			"error":       errorBody{Code: res.Code, Message: refusedMessage, Rule: rule},
			"state":       string(res.State),
			"obligations": obligationsToDTO(res.Obligations),
		})
		return
	}
	var wallet *creditsResponse
	if res.Wallet.OrgPublicID != "" {
		w, err := walletToCredits(res.Wallet, a.now())
		if err != nil {
			writeError(c, err)
			return
		}
		wallet = w
	}
	c.JSON(res.HTTPStatus, operationToDTO(res, wallet))
}

func (a *API) PostLateEvidence(c *gin.Context) {
	chargeEventID := c.Param("chargeEventId")
	if chargeEventID == "" {
		writeError(c, billing.ErrInvalidRequest("charge_event_id path parameter is required"))
		return
	}
	var req lateEvidenceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, billing.ErrInvalidRequest("malformed JSON body"))
		return
	}
	revised, err := parseAmount("revised_rated", req.RevisedRated)
	if err != nil {
		writeError(c, err)
		return
	}
	lossAmount, err := parseAmount("loss_amount", req.LossAmount)
	if err != nil {
		writeError(c, err)
		return
	}

	out, err := a.Store.ApplyLateEvidence(c.Request.Context(), billing.LateEvidenceCommand{
		Evidence: billing.LateEvidence{
			EvidenceID:    req.EvidenceID,
			ExecutionID:   req.ExecutionID,
			ChargeEventID: chargeEventID,
			RevisedRated:  revised,
			LossKind:      billingcontract.LossKind(req.LossKind),
			LossAmount:    lossAmount,
		},
		Now: a.now(),
	})
	if err != nil {
		writeError(c, err)
		return
	}

	logProblem(out.Outcome.Code, out.Outcome.Problem)
	logAlert(out.Outcome.Alert, out.Outcome.Code, "AT-37", "late evidence "+out.Outcome.Code)
	if out.Outcome.HTTPStatus >= 400 {
		c.AbortWithStatusJSON(out.Outcome.HTTPStatus, errorEnvelope{Error: errorBody{
			Code: out.Outcome.Code, Message: refusedMessage, Rule: "AT-37",
		}})
		return
	}
	var wallet *creditsResponse
	if out.Wallet.OrgPublicID != "" {
		w, werr := walletToCredits(out.Wallet, a.now())
		if werr != nil {
			writeError(c, werr)
			return
		}
		wallet = w
	}
	c.JSON(out.Outcome.HTTPStatus, gin.H{
		"charge_event_id":       chargeEventID,
		"evidence_id":           req.EvidenceID,
		"code":                  out.Outcome.Code,
		"stored_result":         out.Outcome.Stored,
		"cumulative_credit":     out.Result.CumulativeCredit.String(),
		"effective_net_payment": out.Result.EffectiveNetPayment.String(),
		"cumulative_loss":       out.Result.CumulativeLoss.String(),
		"revised_rated":         out.Result.RevisedRated.String(),
		"obligations":           obligationsToDTO(out.Result.Obligations),
		"credit_effect_id":      out.CreditEffectID,
		"wallet":                wallet,
	})
}

func (a *API) GetCredits(c *gin.Context) {
	subjectID, err := a.SubjectResolver.Resolve(c)
	if err != nil {
		writeError(c, err)
		return
	}
	wallet, err := a.Store.ReadWallet(c.Request.Context(), subjectID)
	if err != nil {
		pe := billing.AsProtocolError(err)
		if pe.Code != billing.CodeWalletNotFound {
			writeError(c, err)
			return
		}
		provisioned, _, perr := a.Store.ProvisionWallet(c.Request.Context(), subjectID)
		if perr != nil {
			writeError(c, perr)
			return
		}
		wallet = provisioned
	}
	body, err := walletToCredits(wallet, a.now())
	if err != nil {
		writeError(c, err)
		return
	}
	body.Currency = a.Currency
	if a.FeeSchedules != nil && a.Currency != "" {
		personal := false
		if a.SubjectKinds != nil {
			if p, kerr := a.SubjectKinds.SubjectIsPersonal(c.Request.Context(), subjectID); kerr == nil {
				personal = p
			}
		}
		if fs, ferr := a.FeeSchedules.ActiveFeeSchedule(
			c.Request.Context(), a.Currency, a.now(), personal); ferr == nil {
			bounds, berr := feeScheduleToBounds(fs)
			if berr != nil {
				log.Error().Err(berr).Str("fee_schedule_id", fs.ID).
					Msg("active fee schedule cannot be rendered; credits omits its bounds")
			} else {
				body.Purchase = bounds
			}
		} else if pe := billing.AsProtocolError(ferr); pe.Code != billing.CodeNoFeeSchedule {
			log.Error().Err(ferr).Str("currency", a.Currency).
				Msg("reading the active fee schedule failed; credits omits its bounds")
		}
	}
	c.JSON(http.StatusOK, body)
}

func (a *API) GetSubjectStatus(c *gin.Context) {
	subjectID := c.Param("billingSubjectId")
	if err := billing.ValidateSubjectID(subjectID); err != nil {
		writeError(c, billing.ErrInvalidRequest(
			"the billing subject in the path is malformed: "+err.Error()))
		return
	}
	sampledAt := a.now().UTC()

	snap, err := a.Store.ReadSubjectStatus(c.Request.Context(), subjectID)
	if err != nil {
		pe := billing.AsProtocolError(err)
		if pe.Code == billing.CodeWalletNotFound {
			writeError(c, billing.ErrUnavailable(
				"no wallet is provisioned for billing subject "+subjectID+" yet, so its "+
					"activation state is not established"))
			return
		}
		writeError(c, err)
		return
	}
	answer, err := billing.ProjectSubjectStatus(subjectID, snap, a.StatusPolicy, sampledAt)
	if err != nil {
		writeError(c, err)
		return
	}
	if answer.LeaseDeclined != "" {
		log.Warn().
			Str("billing_subject_id", subjectID).
			Str("problem", answer.LeaseDeclined).
			Msg("no status lease issued: the lease this service built fails its own AZ-35 " +
				"bound, so core will refuse free admission for this subject")
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, subjectStatusToDTO(answer))
}

func (a *API) GetAuthorization(c *gin.Context) {
	chargeEventID := c.Param("chargeEventId")
	auth, err := a.Store.ReadAuthorization(c.Request.Context(), chargeEventID)
	if err != nil {
		writeError(c, err)
		return
	}
	if auth == nil {
		writeError(c, &billing.ProtocolError{
			Code: billingcontract.CodeUnknownAuthorization, Status: http.StatusNotFound,
			Message: "no authorization exists for this charge_event_id",
			Rule:    "AZ-16",
		})
		return
	}
	held, err := auth.HoldTotal()
	if err != nil {
		writeError(c, billing.ErrInternal("sum hold", err))
		return
	}
	body := gin.H{
		"charge_event_id":    auth.ChargeEventID,
		"billing_subject_id": auth.OrgPublicID,
		"state":              string(auth.State),
		"is_tombstone":       auth.IsTombstone,
		"max_amount":         auth.MaxAmount.String(),
		"currency":           auth.Currency,
		"pricing_version":    auth.PricingVersion,
		"operation_epoch":    auth.OperationEpoch,
		"highest_fence_seen": auth.HighestFenceSeen,
		"held":               held.String(),
		"obligations":        obligationsToDTO(auth.Obligations),
	}
	if auth.StoredResolution != nil {
		r := auth.StoredResolution
		body["resolution"] = gin.H{
			"resolution":                string(r.Kind),
			"execution_id":              r.ExecutionID,
			"client_request_id":         r.ClientRequestID,
			"rated_actual_known":        r.RatedActualKnown,
			"rated_actual":              r.RatedActual.String(),
			"customer_charge":           r.CustomerCharge.String(),
			"authorized_amount":         r.AuthorizedAmount.String(),
			"loss_kind":                 string(r.LossKind),
			"loss_amount":               r.LossAmount.String(),
			"loss_estimate":             r.LossEstimate.String(),
			"exposure_bound":            r.ExposureBound.String(),
			"release_reason":            r.ReleaseReason,
			"evidence_kind":             string(r.EvidenceKind),
			"settlement_policy_version": r.SettlementPolicyVersion,
			"fence_token":               r.FenceToken,
			"resolved_at":               r.ResolvedAt,
		}
	}
	c.JSON(http.StatusOK, body)
}
