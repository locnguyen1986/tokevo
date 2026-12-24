package httpapi

import (
	"io"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"

	"tokevo/billing/internal/app/deposits"
	"tokevo/billing/internal/domain/billing"
)

const MaxWebhookBody = 1 << 20

type WebhookAPI struct {
	Service  *deposits.Service
	Provider billing.PaymentProvider
}

func (a *WebhookAPI) Path() string {
	return "/v1/billing/webhooks/" + string(a.Provider.Name())
}

func (a *WebhookAPI) PostWebhook(c *gin.Context) {
	raw, err := io.ReadAll(io.LimitReader(c.Request.Body, MaxWebhookBody))
	if err != nil {
		log.Warn().Err(err).Msg("[billing/webhook] could not read the request body")
		c.JSON(http.StatusBadRequest, gin.H{"error": gin.H{"code": "webhook.unreadable"}})
		return
	}
	if len(raw) == int(MaxWebhookBody) {
		log.Warn().Int("limit", MaxWebhookBody).Msg("[billing/webhook] body exceeded the limit")
		c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": gin.H{"code": "webhook.too_large"}})
		return
	}

	receivedAt := time.Now().UTC()
	if a.Service != nil {
		receivedAt = a.Service.Now()
	}
	ev, err := a.Provider.VerifyWebhook(billing.WebhookEnvelope{
		Headers:    c.Request.Header,
		Body:       raw,
		ReceivedAt: receivedAt,
	})
	if err != nil {
		log.Warn().Err(err).Str("provider", string(a.Provider.Name())).
			Msg("[billing/webhook] signature verification failed")
		if pe := billing.AsProtocolError(err); pe != nil && pe.Code == billing.CodeVerificationFailed {
			c.JSON(http.StatusBadRequest, gin.H{"error": gin.H{"code": "webhook.livemode_mismatch"}})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": gin.H{"code": "webhook.invalid_signature"}})
		return
	}

	if ev.Livemode != a.Provider.Livemode() {
		log.Error().
			Str("provider", string(a.Provider.Name())).
			Str("event_id", ev.ID).
			Str("type", ev.Type).
			Bool("event_livemode", ev.Livemode).
			Bool("adapter_livemode", a.Provider.Livemode()).
			Msg("[billing/webhook] livemode does not match the deployment band")
		c.JSON(http.StatusBadRequest, gin.H{"error": gin.H{"code": "webhook.livemode_mismatch"}})
		return
	}

	fresh, err := a.Service.Ingest(c.Request.Context(), ev)
	if err != nil {
		if pe := billing.AsProtocolError(err); pe != nil && pe.Code == billing.CodeVerificationFailed {
			c.JSON(http.StatusBadRequest, gin.H{"error": gin.H{"code": "webhook.livemode_mismatch"}})
			return
		}
		log.Error().Err(err).Str("event_id", ev.ID).Msg("[billing/webhook] could not store the event")
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": gin.H{"code": "webhook.store_failed"}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"received": true, "stored": fresh})
}
