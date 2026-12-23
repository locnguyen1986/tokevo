package airwallexgw

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"tokevo/billing/internal/domain/billing"
)

type consentObject struct {
	ID                    string            `json:"id"`
	RequestID             string            `json:"request_id"`
	CustomerID            string            `json:"customer_id"`
	Status                string            `json:"status"`
	NextTriggeredBy       string            `json:"next_triggered_by"`
	MerchantTriggerReason string            `json:"merchant_trigger_reason"`
	ClientSecret          string            `json:"client_secret"`
	Metadata              map[string]string `json:"metadata"`
	CreatedAt             string            `json:"created_at"`
	PaymentMethod         *struct {
		ID   string `json:"id"`
		Type string `json:"type"`
		Card *struct {
			Brand       string `json:"brand"`
			Last4       string `json:"last4"`
			ExpiryMonth string `json:"expiry_month"`
			ExpiryYear  string `json:"expiry_year"`
		} `json:"card"`
	} `json:"payment_method"`
}

type consentList struct {
	Items   []consentObject `json:"items"`
	HasMore bool            `json:"has_more"`
}

func ConsentStatusToState(status string) billing.SetupState {
	switch strings.ToUpper(strings.TrimSpace(status)) {
	case "VERIFIED":
		return billing.SetupSucceeded
	case "REQUIRES_PAYMENT_METHOD", "REQUIRES_CUSTOMER_ACTION":
		return billing.SetupRequiresAction
	case "PENDING", "PAUSED":
		return billing.SetupProcessing
	case "DISABLED", "VERIFICATION_FAILED":
		return billing.SetupFailed
	}
	return billing.SetupProcessing
}

func consentUsable(status string) (usable, present bool) {
	switch strings.ToUpper(strings.TrimSpace(status)) {
	case "VERIFIED":
		return true, true
	case "DISABLED":
		return false, false
	}
	return false, true
}

func (g *Gateway) CreateSetupIntent(ctx context.Context, in billing.CreateSetupIntentInput) (billing.SetupIntent, error) {
	if strings.TrimSpace(in.IdempotencyKey) == "" {
		return billing.SetupIntent{}, errors.New("airwallexgw: refusing to create a consent without an idempotency key")
	}
	if strings.TrimSpace(in.CustomerID) == "" {
		return billing.SetupIntent{}, errors.New("airwallexgw: a consent needs the wallet's customer")
	}
	body := map[string]any{
		"request_id":              DerivedRequestID(in.IdempotencyKey),
		"customer_id":             in.CustomerID,
		"next_triggered_by":       "merchant",
		"merchant_trigger_reason": "unscheduled",
		"metadata": map[string]string{
			metaSetupOperation: in.IdempotencyKey,
			metaWalletID:       in.WalletID,
			metaSubjectID:      in.SubjectID,
			metaLivemode:       boolText(g.Livemode()),
		},
	}
	var out consentObject
	if err := g.call(ctx, "create payment consent", http.MethodPost, "/api/v1/pa/payment_consents/create", body, &out); err != nil {
		return billing.SetupIntent{}, err
	}
	if out.ID == "" {
		return billing.SetupIntent{}, errors.New("airwallexgw: consent create returned no id")
	}
	secret, err := g.customerClientSecret(ctx, in.CustomerID)
	if err != nil {
		return billing.SetupIntent{}, err
	}
	return g.consentToSetup(out, secret), nil
}

func (g *Gateway) ReadSetupIntent(ctx context.Context, consentID string) (billing.SetupIntent, error) {
	if strings.TrimSpace(consentID) == "" {
		return billing.SetupIntent{}, errors.New("airwallexgw: a consent id is required")
	}
	var out consentObject
	if err := g.call(ctx, "retrieve payment consent", http.MethodGet, "/api/v1/pa/payment_consents/"+urlEscape(consentID), nil, &out); err != nil {
		return billing.SetupIntent{}, err
	}
	secret := ""
	if out.CustomerID != "" {
		s, err := g.customerClientSecret(ctx, out.CustomerID)
		if err != nil {
			return billing.SetupIntent{}, err
		}
		secret = s
	}
	return g.consentToSetup(out, secret), nil
}

func (g *Gateway) consentToSetup(c consentObject, clientSecret string) billing.SetupIntent {
	out := billing.SetupIntent{
		Provider:     billing.ProviderAirwallex,
		ID:           c.ID,
		ClientSecret: clientSecret,
		Status:       c.Status,
		State:        ConsentStatusToState(c.Status),
		CustomerID:   c.CustomerID,
		Livemode:     g.Livemode(),
	}
	if out.State == billing.SetupSucceeded {
		out.PaymentMethodID = c.ID
	}
	return out
}

func (g *Gateway) LookupSetup(ctx context.Context, customerID, idempotencyKey string) (billing.SetupIntent, bool, error) {
	consents, err := g.listConsents(ctx, customerID)
	if err != nil {
		return billing.SetupIntent{}, false, err
	}
	for _, c := range consents {
		if c.Metadata[metaSetupOperation] == idempotencyKey {
			secret, serr := g.customerClientSecret(ctx, customerID)
			if serr != nil {
				return billing.SetupIntent{}, false, serr
			}
			return g.consentToSetup(c, secret), true, nil
		}
	}
	return billing.SetupIntent{}, false, nil
}

func (g *Gateway) listConsents(ctx context.Context, customerID string) ([]consentObject, error) {
	ctx, cancel := context.WithTimeout(ctx, providerReadTimeout)
	defer cancel()
	var out []consentObject
	for page := 0; ; page++ {
		var list consentList
		path := "/api/v1/pa/payment_consents?customer_id=" + queryEscape(customerID) + "&page_size=100&page_num=" + itoa(page)
		if err := g.call(ctx, "list payment consents", http.MethodGet, path, nil, &list); err != nil {
			return nil, err
		}
		out = append(out, list.Items...)
		if !list.HasMore {
			return out, nil
		}
		if page > 50 {
			return nil, &billing.ProtocolError{
				Code: billing.CodeProviderUnavailable, Status: http.StatusServiceUnavailable,
				Message: "airwallexgw: the consent list for customer " + customerID + " did not finish paging",
				Rule:    "P2", Retryable: true,
			}
		}
	}
}

func (g *Gateway) ListPaymentMethods(ctx context.Context, customerID string) ([]billing.ProviderPaymentMethod, error) {
	if strings.TrimSpace(customerID) == "" {
		return nil, errors.New("airwallexgw: a customer id is required")
	}
	consents, err := g.listConsents(ctx, customerID)
	if err != nil {
		return nil, err
	}
	out := []billing.ProviderPaymentMethod{}
	for _, c := range consents {
		usable, present := consentUsable(c.Status)
		if !present || emptySetupConsent(c) {
			continue
		}
		pm := g.consentToCard(c)
		pm.Usable = usable
		out = append(out, pm)
	}
	return out, nil
}

func (g *Gateway) ReadPaymentMethod(ctx context.Context, consentID string) (billing.ProviderPaymentMethod, error) {
	if strings.TrimSpace(consentID) == "" {
		return billing.ProviderPaymentMethod{}, errors.New("airwallexgw: a consent id is required")
	}
	var c consentObject
	if err := g.call(ctx, "retrieve payment consent", http.MethodGet, "/api/v1/pa/payment_consents/"+urlEscape(consentID), nil, &c); err != nil {
		return billing.ProviderPaymentMethod{}, err
	}
	usable, present := consentUsable(c.Status)
	pm := g.consentToCard(c)
	pm.Usable = usable
	if !present || emptySetupConsent(c) {
		pm.ID = ""
	}
	return pm, nil
}

func emptySetupConsent(c consentObject) bool {
	if c.PaymentMethod != nil && strings.TrimSpace(c.PaymentMethod.ID) != "" {
		return false
	}
	switch strings.ToUpper(strings.TrimSpace(c.Status)) {
	case "REQUIRES_PAYMENT_METHOD", "REQUIRES_CUSTOMER_ACTION":
		return true
	default:
		return false
	}
}

func (g *Gateway) consentToCard(c consentObject) billing.ProviderPaymentMethod {
	pm := billing.ProviderPaymentMethod{
		Provider:   billing.ProviderAirwallex,
		ID:         c.ID,
		CustomerID: c.CustomerID,
		Livemode:   g.Livemode(),
	}
	if t, err := parseAirwallexTime(c.CreatedAt); err == nil {
		pm.Created = t
	}
	if c.PaymentMethod != nil && c.PaymentMethod.Card != nil {
		card := c.PaymentMethod.Card
		pm.Brand = strings.ToLower(card.Brand)
		pm.Last4 = card.Last4
		pm.ExpMonth = atoiOr0(card.ExpiryMonth)
		pm.ExpYear = atoiOr0(card.ExpiryYear)
	}
	return pm
}

func (g *Gateway) DetachPaymentMethod(ctx context.Context, consentID string) error {
	if strings.TrimSpace(consentID) == "" {
		return errors.New("airwallexgw: a consent id is required")
	}
	return g.call(ctx, "disable payment consent", http.MethodPost,
		"/api/v1/pa/payment_consents/"+urlEscape(consentID)+"/disable",
		map[string]any{"request_id": DerivedRequestID("disable:" + consentID)}, nil)
}

func (g *Gateway) SetCustomerDefaultPaymentMethod(context.Context, string, string) error { return nil }

func (g *Gateway) ChargeableHandlesForDetachedMethod(ctx context.Context, customerID, paymentMethodID string) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, providerReadTimeout)
	defer cancel()
	if strings.TrimSpace(customerID) == "" || strings.TrimSpace(paymentMethodID) == "" {
		return nil, errors.New("airwallexgw: a customer id and a payment method id are required")
	}
	var out []string
	for page := 0; ; page++ {
		var list consentList
		path := "/api/v1/pa/payment_consents?customer_id=" + queryEscape(customerID) +
			"&payment_method_id=" + queryEscape(paymentMethodID) + "&page_size=100&page_num=" + itoa(page)
		if err := g.call(ctx, "list payment consents by method", http.MethodGet, path, nil, &list); err != nil {
			return nil, err
		}
		for _, c := range list.Items {
			pm := c.PaymentMethod
			if pm == nil || pm.ID == "" {
				var full consentObject
				if err := g.call(ctx, "retrieve payment consent", http.MethodGet, "/api/v1/pa/payment_consents/"+urlEscape(c.ID), nil, &full); err != nil {
					return nil, err
				}
				pm = full.PaymentMethod
			}
			if pm == nil || pm.ID != paymentMethodID {
				continue
			}
			out = append(out, c.ID)
		}
		if !list.HasMore {
			return out, nil
		}
		if page > 50 {
			return nil, &billing.ProtocolError{
				Code: billing.CodeProviderUnavailable, Status: http.StatusServiceUnavailable,
				Message: "airwallexgw: the consent list for method " + paymentMethodID + " did not finish paging",
				Rule:    "P2", Retryable: true,
			}
		}
	}
}

func atoiOr0(s string) int {
	n := 0
	for _, r := range strings.TrimSpace(s) {
		if r < '0' || r > '9' {
			return 0
		}
		n = n*10 + int(r-'0')
	}
	return n
}
