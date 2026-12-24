package httpapi

import (
	"strconv"
	"strings"
	"testing"

	"tokevo/billing/internal/domain/billing"
)

func TestCardEntryDefaultsToCheckoutWithoutAPublishableKey(t *testing.T) {
	c := selfServeConfig{}
	if got := c.cardEntry(); got != billing.CardEntryCheckout {
		t.Fatalf("an unconfigured deployment must keep serving Checkout, got %q", got)
	}
	if err := c.validate(); err != nil {
		t.Fatalf("an unconfigured deployment must boot: %v", err)
	}
}

func TestCardEntryDefaultsToElementsWhenAPublishableKeyExists(t *testing.T) {
	c := selfServeConfig{PublishableKey: "pk_test_example"}
	if got := c.cardEntry(); got != billing.CardEntryElements {
		t.Fatalf("a deployment holding a publishable key defaults to Elements, got %q", got)
	}
	if err := c.validate(); err != nil {
		t.Fatalf("validate: %v", err)
	}
}

func TestExplicitAirwallexElementsNeedsNoStripeKey(t *testing.T) {
	c := selfServeConfig{DefaultProvider: "airwallex", rawCardEntry: "elements", CardEntry: billing.CardEntryElements}
	if err := c.validate(); err != nil {
		t.Fatalf("Airwallex uses per-intent secrets, not a Stripe publishable key: %v", err)
	}
}

func TestExplicitElementsWithoutAPublishableKeyRefusesToBoot(t *testing.T) {
	c := selfServeConfig{rawCardEntry: string(billing.CardEntryElements)}
	c.CardEntry, _ = billing.ParseCardEntryMode(c.rawCardEntry)
	err := c.validate()
	if err == nil {
		t.Fatal("declaring elements with no publishable key must be a boot failure")
	}
	for _, want := range []string{
		"TOKEVO_BILLING_CARD_ENTRY", "TOKEVO_BILLING_STRIPE_PUBLISHABLE_KEY",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("boot error does not name %s: %v", want, err)
		}
	}
}

func TestAZeroAutoTopupMaxFailuresRefusesToBoot(t *testing.T) {
	for _, v := range []int{0, -1} {
		c := selfServeConfig{rawReceiptMode: "both", AutoTopupMaxFailures: v, rawAutoTopupMaxFailures: strconv.Itoa(v)}
		c.ReceiptMode, _ = billing.ParseReceiptMode(c.rawReceiptMode)
		err := c.validate()
		if err == nil {
			t.Fatalf("AutoTopupMaxFailures=%d must be a boot failure", v)
		}
		if !strings.Contains(err.Error(), "TOKEVO_BILLING_AUTOTOPUP_MAX_FAILURES") {
			t.Errorf("boot error must name the variable: %v", err)
		}
		if v == 0 && !strings.Contains(err.Error(), "at least 1") {
			t.Errorf("the zero's refusal must name the floor: %v", err)
		}
	}
	c := selfServeConfig{rawReceiptMode: "both", AutoTopupMaxFailures: 1, rawAutoTopupMaxFailures: "1"}
	c.ReceiptMode, _ = billing.ParseReceiptMode(c.rawReceiptMode)
	if err := c.validate(); err != nil {
		t.Fatalf("1 — off after the first decline — must boot: %v", err)
	}
	unset := selfServeConfig{rawReceiptMode: "both"}
	unset.ReceiptMode, _ = billing.ParseReceiptMode(unset.rawReceiptMode)
	if err := unset.validate(); err != nil {
		t.Fatalf("an unset field is the default, not a refusal: %v", err)
	}
}

func TestExplicitCheckoutBootsWithoutAPublishableKey(t *testing.T) {
	c := selfServeConfig{rawCardEntry: string(billing.CardEntryCheckout)}
	c.CardEntry, _ = billing.ParseCardEntryMode(c.rawCardEntry)
	if err := c.validate(); err != nil {
		t.Fatalf("checkout needs no publishable key: %v", err)
	}
	if got := c.cardEntry(); got != billing.CardEntryCheckout {
		t.Fatalf("explicit checkout must be honoured, got %q", got)
	}
}

func TestMisspelledCardEntryRefusesToBoot(t *testing.T) {
	c := selfServeConfig{rawCardEntry: "element"}
	if err := c.validate(); err == nil {
		t.Fatal("a misspelling must be a boot failure, not a silent default")
	}
}
