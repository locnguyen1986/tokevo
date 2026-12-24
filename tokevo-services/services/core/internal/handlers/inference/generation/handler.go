package generation

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"tokevo/contract"
	"tokevo/contract/utils/platformerrors"
	"tokevo/core/internal/domain/billing/billinggeneration"
	"tokevo/core/internal/responses"
)

type Handler struct {
	repo billinggeneration.Repository
}

func NewHandler(repo billinggeneration.Repository) *Handler {
	return &Handler{repo: repo}
}

// GetGeneration godoc
//
//	@Summary		Look up one generation
//	@Description	Returns the billing and metering record for one generation, keyed on the canonical execution id returned in every inference response (`execution_id`, and the `X-Tokevo-Execution-Id` response header).
//	@Tags			Billing
//	@Produce		json
//	@Param			id	query		string	true	"Execution id (UUID)"
//	@Success		200	{object}	envelope
//	@Failure		400	{object}	responses.ErrorResponse	"id is missing or is not a UUID"
//	@Failure		404	{object}	responses.ErrorResponse	"no such generation for the caller's organization"
//	@Router			/v1/generation [get]
func (h *Handler) GetGeneration(c *gin.Context) {
	raw := strings.TrimSpace(c.Query("id"))
	if raw == "" {
		responses.HandleNewError(c, platformerrors.ErrorTypeValidation,
			"id is required: pass the execution_id returned in the inference response",
			"6c2f9b84-5d31-4e70-bf16-83a4c9e07d52")
		return
	}
	executionID, err := uuid.Parse(raw)
	if err != nil {
		responses.HandleNewError(c, platformerrors.ErrorTypeValidation,
			"id must be a UUID (the execution_id from the inference response)",
			"0b7d3a15-4e28-49c6-9f03-2d61b8a5e7c4")
		return
	}

	scope, ok := h.scopeOf(c)
	if !ok {
		return
	}

	gen, err := h.repo.Get(c.Request.Context(), scope, executionID)
	if err != nil {
		responses.HandleError(c, err, "failed to read the generation")
		return
	}
	if gen == nil {
		responses.HandleNewError(c, platformerrors.ErrorTypeNotFound,
			"no such generation", "8e5c1d70-9a46-4b23-85f7-1c0e6b4d92a3")
		return
	}
	c.JSON(http.StatusOK, envelope{Data: toDTO(*gen)})
}

// ListGenerations godoc
//
//	@Summary		Search generations by client request id
//	@Description	Returns every generation the caller's organization correlated under one caller-supplied `client_request_id`, newest first. The value is deliberately NOT unique (A0 EX-5), so the answer is always a list.
//	@Tags			Billing
//	@Produce		json
//	@Param			client_request_id	query		string	true	"The caller-supplied correlation value"
//	@Param			limit				query		int		false	"Page size (default 50, max 200)"
//	@Success		200					{object}	listEnvelope
//	@Failure		400					{object}	responses.ErrorResponse	"client_request_id is missing"
//	@Router			/v1/generations [get]
func (h *Handler) ListGenerations(c *gin.Context) {
	clientRequestID := strings.TrimSpace(c.Query("client_request_id"))
	if clientRequestID == "" {
		responses.HandleNewError(c, platformerrors.ErrorTypeValidation,
			"client_request_id is required",
			"4a90e6c3-1b57-4d82-9e04-7f2c58a3b61d")
		return
	}

	scope, ok := h.scopeOf(c)
	if !ok {
		return
	}

	limit := billinggeneration.DefaultListLimit
	if raw := strings.TrimSpace(c.Query("limit")); raw != "" {
		parsed, convErr := strconv.Atoi(raw)
		if convErr != nil || parsed <= 0 {
			responses.HandleNewError(c, platformerrors.ErrorTypeValidation,
				"limit must be a positive integer",
				"2d4b7f81-6c09-4e35-a7b2-93f051c8d64e")
			return
		}
		if parsed > billinggeneration.MaxListLimit {
			parsed = billinggeneration.MaxListLimit
		}
		limit = parsed
	}

	gens, err := h.repo.ListByClientRequestID(c.Request.Context(), scope, clientRequestID, limit)
	if err != nil {
		responses.HandleError(c, err, "failed to search generations")
		return
	}

	data := make([]generationDTO, 0, len(gens))
	for i := range gens {
		data = append(data, toDTO(gens[i]))
	}
	c.JSON(http.StatusOK, listEnvelope{Data: data, HasMore: len(data) == limit})
}

func (h *Handler) scopeOf(c *gin.Context) (billinggeneration.Scope, bool) {
	ar, ok := contract.AuthorizedRequestFromContext(c)
	if !ok || ar.Principal.OrgID <= 0 {
		responses.HandleNewError(c, platformerrors.ErrorTypeForbidden,
			"no active organization", "7b13f5e2-0c68-4a91-8d47-2e5906c3b8fa")
		return billinggeneration.Scope{}, false
	}

	scope := billinggeneration.Scope{
		OrganizationID:   uint(ar.Principal.OrgID),
		BillingSubjectID: strings.TrimSpace(ar.Principal.BillingSubjectID),
	}
	if scope.BillingSubjectID == "" {
		h.warnPayerClaimAbsent(c, ar.Principal.OrgID)
	}
	return scope, true
}

func (h *Handler) warnPayerClaimAbsent(_ *gin.Context, orgID int64) {
	log.Warn().
		Str("event", "billing.payer_claim_absent").
		Int64("organization_id", orgID).
		Msg("[generation] this caller carries a numeric organization but no signed " +
			"billing-subject claim, so no billed generation is readable; core no longer derives " +
			"the readable subject from the numeric claim (BS-3/PB-8)")
}
