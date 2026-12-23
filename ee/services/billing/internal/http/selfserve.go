package httpapi

import (
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"tokevo/billing/internal/app/deposits"
	"tokevo/billing/internal/domain/billing"
)

type BillingConfigAPI struct {
	Config       selfServeConfig
	Currency     string
	Providers    *billing.ProviderRegistry
	ClientConfig func(billing.PaymentProvider) map[string]any
}

func (a *BillingConfigAPI) GetConfig(c *gin.Context) {
	currency := a.Currency
	if currency == "" {
		currency = "USD"
	}
	providers := gin.H{}
	defaultProvider := ""
	if a.Providers != nil {
		defaultProvider = string(a.Providers.DefaultName())
		a.Providers.Each(func(p billing.PaymentProvider) {
			cfg := map[string]any{}
			if a.ClientConfig != nil {
				cfg = a.ClientConfig(p)
			}
			providers[string(p.Name())] = cfg
		})
	}
	publishable := strings.TrimSpace(a.Config.PublishableKey)
	if defaultProvider != "" && defaultProvider != string(billing.ProviderStripe) {
		publishable = ""
	}
	c.JSON(http.StatusOK, gin.H{
		"card_entry":       string(a.Config.cardEntry()),
		"publishable_key":  publishable,
		"currency":         currency,
		"receipt_mode":     a.Config.receiptMode().WireValue(),
		"default_provider": defaultProvider,
		"providers":        providers,
	})
}

type SelfServeAPI struct {
	Service         *deposits.Service
	SubjectResolver *SubjectResolver
}

type setupIntentRequest struct {
	ClientOperationKey string `json:"client_operation_key"`
}

func (a *SelfServeAPI) PostSetupIntent(c *gin.Context) {
	subjectID, err := a.SubjectResolver.Resolve(c)
	if err != nil {
		writeError(c, err)
		return
	}
	var req setupIntentRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, billing.ErrInvalidRequest("malformed JSON body"))
		return
	}
	key := strings.TrimSpace(req.ClientOperationKey)
	if key == "" {
		key = strings.TrimSpace(c.GetHeader("Idempotency-Key"))
	}
	email := ""
	if claims := claimsFrom(c); claims != nil {
		email = claims.TokevoPrincipalEmail
	}
	res, err := a.Service.CreateSetupIntent(c.Request.Context(), subjectID, key, email)
	if err != nil {
		writeError(c, err)
		return
	}
	status := http.StatusCreated
	if res.Replayed {
		status = http.StatusOK
	}
	c.JSON(status, res)
}

type paymentMethodResponse struct {
	PaymentMethodID         string    `json:"payment_method_id"`
	Provider                string    `json:"provider"`
	ProviderPaymentMethodID string    `json:"provider_payment_method_id"`
	Brand                   string    `json:"brand"`
	Last4                   string    `json:"last4"`
	ExpMonth                int       `json:"exp_month"`
	ExpYear                 int       `json:"exp_year"`
	IsDefault               bool      `json:"is_default"`
	AttachedAt              time.Time `json:"attached_at"`
}

func paymentMethodToDTO(p billing.PaymentMethod) paymentMethodResponse {
	return paymentMethodResponse{
		PaymentMethodID:         p.PaymentMethodID,
		Provider:                string(p.Provider),
		ProviderPaymentMethodID: p.ProviderPaymentMethodID,
		Brand:                   p.Brand,
		Last4:                   p.Last4,
		ExpMonth:                p.ExpMonth,
		ExpYear:                 p.ExpYear,
		IsDefault:               p.IsDefault,
		AttachedAt:              p.AttachedAt,
	}
}

func (a *SelfServeAPI) GetPaymentMethods(c *gin.Context) {
	subjectID, err := a.SubjectResolver.Resolve(c)
	if err != nil {
		writeError(c, err)
		return
	}
	cards, err := a.Service.ListPaymentMethods(c.Request.Context(), subjectID)
	if err != nil {
		writeError(c, err)
		return
	}
	out := make([]paymentMethodResponse, 0, len(cards))
	for _, p := range cards {
		out = append(out, paymentMethodToDTO(p))
	}
	c.JSON(http.StatusOK, gin.H{"payment_methods": out})
}

func (a *SelfServeAPI) PutDefaultPaymentMethod(c *gin.Context) {
	subjectID, err := a.SubjectResolver.Resolve(c)
	if err != nil {
		writeError(c, err)
		return
	}
	pm, err := a.Service.SetDefaultPaymentMethod(c.Request.Context(), subjectID, c.Param("paymentMethodId"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, paymentMethodToDTO(pm))
}

func (a *SelfServeAPI) DeletePaymentMethod(c *gin.Context) {
	subjectID, err := a.SubjectResolver.Resolve(c)
	if err != nil {
		writeError(c, err)
		return
	}
	if _, err := a.Service.DetachPaymentMethod(c.Request.Context(), subjectID, c.Param("paymentMethodId")); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

type autoTopupResponse struct {
	Enabled              bool         `json:"enabled"`
	Threshold            string       `json:"threshold"`
	Amount               string       `json:"amount"`
	Failures             int          `json:"failures"`
	DisabledReason       string       `json:"disabled_reason"`
	LastAttemptAt        *time.Time   `json:"last_attempt_at"`
	LastDepositID        string       `json:"last_deposit_id"`
	DefaultPaymentMethod *cardSummary `json:"default_payment_method"`
}

func autoTopupToDTO(p billing.AutoTopupPolicy) autoTopupResponse {
	out := autoTopupResponse{
		Enabled:        p.Enabled,
		Threshold:      p.Threshold.String(),
		Amount:         p.Amount.String(),
		Failures:       p.Failures,
		DisabledReason: p.DisabledReason,
		LastAttemptAt:  p.LastAttemptAt,
		LastDepositID:  p.LastDepositID,
	}
	if p.DefaultCard != nil {
		out.DefaultPaymentMethod = &cardSummary{Brand: p.DefaultCard.Brand, Last4: p.DefaultCard.Last4}
	}
	return out
}

func (a *SelfServeAPI) GetAutoTopup(c *gin.Context) {
	subjectID, err := a.SubjectResolver.Resolve(c)
	if err != nil {
		writeError(c, err)
		return
	}
	policy, err := a.Service.ReadAutoTopup(c.Request.Context(), subjectID)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, autoTopupToDTO(policy))
}

type autoTopupRequest struct {
	Enabled   bool   `json:"enabled"`
	Threshold string `json:"threshold"`
	Amount    string `json:"amount"`
}

func (a *SelfServeAPI) PutAutoTopup(c *gin.Context) {
	subjectID, err := a.SubjectResolver.Resolve(c)
	if err != nil {
		writeError(c, err)
		return
	}
	var req autoTopupRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, billing.ErrInvalidRequest("malformed JSON body: amounts are decimal strings"))
		return
	}
	policy, err := a.Service.SetAutoTopup(c.Request.Context(), deposits.SetAutoTopupRequest{
		SubjectID: subjectID, Enabled: req.Enabled, Threshold: req.Threshold, Amount: req.Amount,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, autoTopupToDTO(policy))
}

func mountSelfServeRoutes(group *gin.RouterGroup, dep *depositWiring) {
	group.GET("/deposits/:depositId/receipt", dep.api.GetReceipt)
	if dep.selfServ == nil {
		return
	}
	group.POST("/payment-methods/setup-intents", dep.selfServ.PostSetupIntent)
	group.GET("/payment-methods", dep.selfServ.GetPaymentMethods)
	group.PUT("/payment-methods/:paymentMethodId/default", dep.selfServ.PutDefaultPaymentMethod)
	group.DELETE("/payment-methods/:paymentMethodId", dep.selfServ.DeletePaymentMethod)
	group.GET("/auto-topup", dep.selfServ.GetAutoTopup)
	group.PUT("/auto-topup", dep.selfServ.PutAutoTopup)
}

func subjectKindsOf(store billing.Store) billing.SubjectKindReader {
	if r, ok := store.(billing.SubjectKindReader); ok {
		return r
	}
	return nil
}
