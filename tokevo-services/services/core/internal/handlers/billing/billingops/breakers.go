package billingops

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog"

	"tokevo/core/internal/application/audit"
	"tokevo/core/internal/domain/billing/billingbreaker"
	"tokevo/core/internal/domain/billing/billingroute"
	middleware "tokevo/core/internal/middleware"
)

const maxTrippedBreakers = 200

// PricingBreakers is the part of the overage breaker an operator uses.
type PricingBreakers interface {
	ListTripped(ctx context.Context, limit int) ([]billingbreaker.State, error)
	Clear(ctx context.Context, key billingbreaker.Key, by string) (bool, error)
}

type auditWriter interface {
	Log(ctx context.Context, entry audit.AdminAuditEntry)
}

// BreakerHandler lists the pricing versions that stopped admitting requests
// after a charge exceeded its hold, and clears one after a person reviewed it.
type BreakerHandler struct {
	breakers PricingBreakers
	audit    auditWriter
	log      zerolog.Logger
}

// NewBreakerHandler builds the handler.
func NewBreakerHandler(breakers PricingBreakers, auditLog auditWriter, log zerolog.Logger) *BreakerHandler {
	return &BreakerHandler{
		breakers: breakers, audit: auditLog,
		log: log.With().Str("component", "billing-pricing-breakers").Logger(),
	}
}

type breakerDTO struct {
	Producer       string    `json:"producer"`
	Provider       string    `json:"provider"`
	PricingVersion string    `json:"pricing_version"`
	TrippedAt      time.Time `json:"tripped_at"`
	LastOverageAt  time.Time `json:"last_overage_at"`
	Overages       int64     `json:"overages"`
	ExcessTotal    string    `json:"excess_total"`
	Reason         string    `json:"reason"`
}

// List returns the tripped breakers, newest first.
func (h *BreakerHandler) List(c *gin.Context) {
	states, err := h.breakers.ListTripped(c.Request.Context(), maxTrippedBreakers)
	if err != nil {
		h.log.Error().Err(err).Msg("could not list tripped pricing breakers")
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "the pricing breakers could not be read; retry"})
		return
	}
	out := make([]breakerDTO, 0, len(states))
	for _, s := range states {
		out = append(out, breakerDTO{
			Producer: string(s.Key.Producer), Provider: s.Key.Provider, PricingVersion: s.Key.PricingVersion,
			TrippedAt: s.TrippedAt, LastOverageAt: s.LastOverageAt, Overages: s.Overages,
			ExcessTotal: s.ExcessTotal.String(), Reason: s.Reason,
		})
	}
	c.JSON(http.StatusOK, gin.H{"breakers": out})
}

// clearBreakerRequest has no actor field: the actor is the verified principal.
type clearBreakerRequest struct {
	Producer       string `json:"producer"`
	Provider       string `json:"provider"`
	PricingVersion string `json:"pricing_version"`
	Reason         string `json:"reason"`
}

// Clear lets one tripped pricing version admit requests again.
func (h *BreakerHandler) Clear(c *gin.Context) {
	var body clearBreakerRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}
	key := billingbreaker.Key{
		Producer:       billingroute.Producer(strings.TrimSpace(body.Producer)),
		Provider:       strings.TrimSpace(body.Provider),
		PricingVersion: strings.TrimSpace(body.PricingVersion),
	}
	reason := strings.TrimSpace(body.Reason)
	if !key.Valid() || reason == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "producer, provider, pricing_version and reason are required"})
		return
	}
	actor := actorOf(c)
	if actor == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "clearing a breaker must be attributable to a verified principal"})
		return
	}
	cleared, err := h.breakers.Clear(c.Request.Context(), key, actor)
	if err != nil {
		h.log.Error().Err(err).Str("breaker", key.String()).Msg("could not clear a pricing breaker")
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "the breaker could not be cleared; retry"})
		return
	}
	if !cleared {
		c.JSON(http.StatusNotFound, gin.H{"error": "no tripped breaker matches this producer, provider and pricing version"})
		return
	}
	principal, _ := middleware.PrincipalFromContext(c)
	h.audit.Log(c.Request.Context(), audit.AdminAuditEntry{
		AdminUserID: principal.ID,
		AdminEmail:  principal.Email,
		Action:      "clear_pricing_breaker",
		Resource:    "billing_pricing_breaker",
		ResourceID:  key.String(),
		Payload:     gin.H{"reason": reason},
		StatusCode:  http.StatusOK,
		IPAddress:   c.ClientIP(),
		UserAgent:   c.Request.UserAgent(),
	})
	c.JSON(http.StatusOK, gin.H{
		"producer": string(key.Producer), "provider": key.Provider, "pricing_version": key.PricingVersion, "cleared_by": actor,
	})
}
