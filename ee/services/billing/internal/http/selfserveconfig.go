package httpapi

import (
	"errors"
	"strconv"
	"strings"

	"tokevo/billing/internal/domain/billing"
	"tokevo/contract/serviceruntime"
)

type selfServeConfig struct {
	DefaultProvider      string
	PublishableKey       string
	CardEntry            billing.CardEntryMode
	ReceiptMode          billing.ReceiptMode
	AutoTopupMaxFailures int

	rawCardEntry            string
	rawReceiptMode          string
	rawAutoTopupMaxFailures string
}

func loadSelfServeConfig() selfServeConfig {
	c := selfServeConfig{
		DefaultProvider:         serviceruntime.Env("TOKEVO_BILLING_DEFAULT_PAYMENT_PROVIDER", ""),
		PublishableKey:          serviceruntime.Env("TOKEVO_BILLING_STRIPE_PUBLISHABLE_KEY", ""),
		rawCardEntry:            serviceruntime.Env("TOKEVO_BILLING_CARD_ENTRY", ""),
		rawReceiptMode:          serviceruntime.Env("TOKEVO_BILLING_RECEIPT_MODE", "both"),
		AutoTopupMaxFailures:    serviceruntime.IntEnv("TOKEVO_BILLING_AUTOTOPUP_MAX_FAILURES", 2),
		rawAutoTopupMaxFailures: serviceruntime.Env("TOKEVO_BILLING_AUTOTOPUP_MAX_FAILURES", ""),
	}
	c.CardEntry, _ = billing.ParseCardEntryMode(c.rawCardEntry)
	c.ReceiptMode, _ = billing.ParseReceiptMode(c.rawReceiptMode)
	return c
}

func (c selfServeConfig) validate() error {
	if raw := strings.TrimSpace(c.rawCardEntry); raw != "" {
		if _, ok := billing.ParseCardEntryMode(raw); !ok {
			return errors.New("TOKEVO_BILLING_CARD_ENTRY must be \"elements\" or \"checkout\"; got " + raw)
		}
	}
	if strings.TrimSpace(c.rawCardEntry) == string(billing.CardEntryElements) &&
		c.defaultProvider() != billing.ProviderAirwallex &&
		strings.TrimSpace(c.PublishableKey) == "" {
		return errors.New(
			"TOKEVO_BILLING_CARD_ENTRY=elements with Stripe as the default requires TOKEVO_BILLING_STRIPE_PUBLISHABLE_KEY: " +
				"Stripe in-page card entry cannot be confirmed without its publishable key. Set the key, " +
				"or leave TOKEVO_BILLING_CARD_ENTRY unset to serve Checkout")
	}
	if raw := strings.TrimSpace(c.rawReceiptMode); raw != "" {
		if _, ok := billing.ParseReceiptMode(raw); !ok {
			return errors.New("TOKEVO_BILLING_RECEIPT_MODE must be \"both\", \"provider\" (alias \"stripe\") " +
				"or \"tokevo\"; got " + raw)
		}
	}
	if raw := strings.TrimSpace(c.DefaultProvider); raw != "" {
		if _, ok := billing.ParseProviderName(raw); !ok {
			return errors.New("TOKEVO_BILLING_DEFAULT_PAYMENT_PROVIDER must be \"stripe\" or \"airwallex\"; got " + raw)
		}
	}
	if c.AutoTopupMaxFailures < 0 {
		return errors.New("TOKEVO_BILLING_AUTOTOPUP_MAX_FAILURES must not be negative")
	}
	if strings.TrimSpace(c.rawAutoTopupMaxFailures) != "" && c.AutoTopupMaxFailures < 1 {
		return errors.New("TOKEVO_BILLING_AUTOTOPUP_MAX_FAILURES must be at least 1 " +
			"(the consecutive-decline count at which auto top-up switches itself off); got " +
			strconv.Itoa(c.AutoTopupMaxFailures))
	}
	return nil
}

func (c selfServeConfig) cardEntry() billing.CardEntryMode {
	if c.CardEntry == "" {
		switch c.defaultProvider() {
		case billing.ProviderAirwallex:
			return billing.CardEntryElements
		default:
			if strings.TrimSpace(c.PublishableKey) == "" {
				return billing.CardEntryCheckout
			}
			return billing.CardEntryElements
		}
	}
	return c.CardEntry
}

func (c selfServeConfig) defaultProvider() billing.ProviderName {
	p, _ := billing.ParseProviderName(c.DefaultProvider)
	return p
}

func (c selfServeConfig) receiptMode() billing.ReceiptMode {
	if c.ReceiptMode == "" {
		return billing.ReceiptModeBoth
	}
	return c.ReceiptMode
}
