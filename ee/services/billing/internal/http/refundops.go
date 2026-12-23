package httpapi

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"

	"tokevo/billing/internal/app/deposits"
	"tokevo/billing/internal/domain/billing"
)

type DepositRefunder interface {
	RefundDeposit(ctx context.Context, req deposits.RefundDepositRequest) (deposits.RefundOutcome, error)
}

type opsRefundRequest struct {
	OnBehalfOf      string `json:"on_behalf_of"`
	Actor           string `json:"actor"`
	Reason          string `json:"reason"`
	RequestedAmount string `json:"requested_amount"`
}

func (o *OpsAPI) PostDepositRefund(c *gin.Context) {
	if o.Refunder == nil {
		writeError(c, billing.ErrInternal("no refunder is wired into the ops surface", nil))
		return
	}
	var req opsRefundRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, billing.ErrInvalidRequest("malformed JSON body"))
		return
	}
	actor, ok := o.requireReasonAndActor(c, req.Reason,
		"a refund is a discretionary movement of a customer's money and an "+
			"unjustified one is indistinguishable from a bug")
	if !ok {
		return
	}
	onBehalfOf := opsActionRequest{OnBehalfOf: req.OnBehalfOf, Actor: req.Actor}.onBehalfOf()
	if !requireOnBehalfOfFits(c, onBehalfOf) {
		return
	}
	depositID := c.Param("depositId")
	out, err := o.Refunder.RefundDeposit(c.Request.Context(), deposits.RefundDepositRequest{
		DepositID:       depositID,
		Actor:           actor,
		OnBehalfOf:      onBehalfOf,
		Reason:          req.Reason,
		RequestedAmount: strings.TrimSpace(req.RequestedAmount),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	log.Warn().
		Str("deposit_id", depositID).
		Str("refund_order_id", out.Order.RefundOrderID).
		Str("actor", actor).
		Str("on_behalf_of", onBehalfOf).
		Str("reason", req.Reason).
		Bool("created", out.Created).
		Bool("settled_by_this_call", out.Settled).
		Str("state", string(out.Order.State)).
		Msg("operator refund verb ran")
	c.JSON(http.StatusOK, gin.H{
		"refund_order":         refundOrderToDTO(out.Order, o.now()),
		"created":              out.Created,
		"settled":              out.Order.State == billing.RefundOrderSucceeded,
		"settled_by_this_call": out.Settled,
		"actor":                actor,
		"on_behalf_of":         onBehalfOf,
	})
}

type opsRefundOrderResponse struct {
	RefundOrderID        string `json:"refund_order_id"`
	Provider             string `json:"provider,omitempty"`
	DepositID            string `json:"deposit_id"`
	SubjectID            string `json:"billing_subject_id"`
	State                string `json:"state"`
	Amount               string `json:"amount"`
	Currency             string `json:"currency"`
	ProviderRefundID     string `json:"provider_refund_id,omitempty"`
	ProviderRefundStatus string `json:"provider_refund_status,omitempty"`
	FailureReason        string `json:"failure_reason,omitempty"`
	Actor                string `json:"actor"`
	OnBehalfOf           string `json:"on_behalf_of,omitempty"`
	Reason               string `json:"reason"`
	AgeSeconds           int64  `json:"age_seconds"`
}

func refundOrderToDTO(o billing.RefundOrder, now time.Time) opsRefundOrderResponse {
	age := int64(0)
	if !o.CreatedAt.IsZero() && now.After(o.CreatedAt) {
		age = int64(now.Sub(o.CreatedAt) / time.Second)
	}
	return opsRefundOrderResponse{
		RefundOrderID:        o.RefundOrderID,
		Provider:             string(o.Provider),
		DepositID:            o.DepositID,
		SubjectID:            o.SubjectID,
		State:                string(o.State),
		Amount:               o.Amount.String(),
		Currency:             o.Currency,
		ProviderRefundID:     o.ProviderRefundID,
		ProviderRefundStatus: o.ProviderRefundStatus,
		FailureReason:        o.FailureReason,
		Actor:                o.Actor,
		OnBehalfOf:           o.OnBehalfOf,
		Reason:               o.Reason,
		AgeSeconds:           age,
	}
}

func (o *OpsAPI) GetRefundOrders(c *gin.Context) {
	if o.RefundReader == nil {
		writeError(c, billing.ErrInternal("no refund reader is wired into the ops surface", nil))
		return
	}
	inFlight := true
	if v := strings.TrimSpace(c.Query("in_flight")); v != "" {
		inFlight = v != "false"
	}
	orders, err := o.RefundReader.ListRefundOrders(c.Request.Context(), billing.RefundOrderQuery{
		InFlightOnly: inFlight,
		SubjectID:    strings.TrimSpace(c.Query("billing_subject_id")),
		DepositID:    strings.TrimSpace(c.Query("deposit_id")),
		Now:          o.now(),
		Limit:        200,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	now := o.now()
	out := make([]opsRefundOrderResponse, 0, len(orders))
	for _, ord := range orders {
		out = append(out, refundOrderToDTO(ord, now))
	}
	c.JSON(http.StatusOK, gin.H{"refund_orders": out, "count": len(out)})
}

type RefundOrderReader interface {
	ListRefundOrders(ctx context.Context, q billing.RefundOrderQuery) ([]billing.RefundOrder, error)
}
