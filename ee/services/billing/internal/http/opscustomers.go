package httpapi

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"

	"tokevo/billing/internal/domain/billing"
)

func (o *OpsAPI) PostProviderCustomerBind(c *gin.Context) {
	if o.Customers == nil {
		writeError(c, billing.ErrInternal("no provider customer binder is wired into the ops surface", nil))
		return
	}
	var req struct {
		opsActionRequest
		ProviderCustomerID string `json:"provider_customer_id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, billing.ErrInvalidRequest("malformed JSON body"))
		return
	}
	actor, ok := o.requireReasonAndActor(c, req.Reason, "binding a provider customer by hand decides whose cards a wallet charges")
	if !ok {
		return
	}
	onBehalfOf := req.onBehalfOf()
	if !requireOnBehalfOfFits(c, onBehalfOf) {
		return
	}
	provider, ok := billing.ParseProviderName(c.Param("provider"))
	if !ok {
		writeError(c, billing.ErrInvalidRequest("unknown payment provider "+c.Param("provider")))
		return
	}
	subject := c.Param("billingSubjectId")
	customerID := strings.TrimSpace(req.ProviderCustomerID)
	if customerID == "" {
		writeError(c, billing.ErrInvalidRequest("provider_customer_id is required"))
		return
	}
	if err := o.Customers.BindParkedCustomer(c.Request.Context(), billing.BindProviderCustomerCommand{
		SubjectID: subject, Provider: provider, CustomerID: customerID,
		Actor: actor, OnBehalfOf: onBehalfOf, Reason: req.Reason, Now: o.now(),
	}); err != nil {
		writeError(c, err)
		return
	}
	log.Warn().
		Str("billing_subject_id", subject).
		Str("provider", string(provider)).
		Str("provider_customer_id", customerID).
		Str("actor", actor).
		Str("on_behalf_of", onBehalfOf).
		Str("reason", req.Reason).
		Msg("operator bound a provider customer to a parked wallet binding")
	c.JSON(http.StatusOK, gin.H{
		"billing_subject_id":   subject,
		"provider":             provider,
		"provider_customer_id": customerID,
		"bound":                true,
	})
}
