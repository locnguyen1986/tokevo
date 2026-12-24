package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"tokevo/billing/internal/domain/billing"
	"tokevo/billing/internal/domain/money"
)

type fakeFeeSchedules struct {
	schedule billing.FeeSchedule
	err      error
	asked    []string
}

func (f *fakeFeeSchedules) ActiveFeeSchedule(
	_ context.Context, currency string, _ time.Time, _ bool) (billing.FeeSchedule, error) {
	f.asked = append(f.asked, currency)
	if f.err != nil {
		return billing.FeeSchedule{}, f.err
	}
	return f.schedule, nil
}

func openRouterSchedule() billing.FeeSchedule {
	return billing.FeeSchedule{
		ID: "fs_launch_usd", Version: 1, Currency: "USD",
		EffectiveFrom:     time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		RateNumerator:     55000,
		RateDenominator:   1000000,
		MinFeeMinor:       80,
		MinPrincipalMinor: 500,
		MaxPrincipalMinor: 2_500_000,
		MinorUnitScale:    2,
		RoundingMode:      money.RoundHalfUp,
	}
}

type walletOnlyStore struct {
	billing.Store
	wallet billing.Wallet
}

func (s *walletOnlyStore) ReadWallet(context.Context, string) (billing.Wallet, error) {
	return s.wallet, nil
}

type feeAwareStore struct {
	*walletOnlyStore
	fees *fakeFeeSchedules
}

func (s *feeAwareStore) ActiveFeeSchedule(
	ctx context.Context, currency string, at time.Time, isPersonal bool) (billing.FeeSchedule, error) {
	return s.fees.ActiveFeeSchedule(ctx, currency, at, isPersonal)
}

func creditsEnv(t *testing.T, fees *fakeFeeSchedules, currency string) env {
	t.Helper()
	base := &walletOnlyStore{wallet: billing.Wallet{
		OrgPublicID:     "org_00000000000000aa",
		ActivationState: billing.ActivationDisabled,
		Version:         1,
	}}
	var store billing.Store = base
	if fees != nil {
		store = &feeAwareStore{walletOnlyStore: base, fees: fees}
	}
	return newEnv(t, store, func(c *Config) { c.Stripe.Currency = currency })
}

func TestCreditsPublishesItsCurrency(t *testing.T) {
	fees := &fakeFeeSchedules{schedule: openRouterSchedule()}
	e := creditsEnv(t, fees, "USD")

	body := getCredits(t, e)
	if body["currency"] != "USD" {
		t.Fatalf("currency = %v, want USD", body["currency"])
	}
	if len(fees.asked) != 1 || fees.asked[0] != "USD" {
		t.Fatalf("the schedule was looked up for %v; it must be the configured currency", fees.asked)
	}
}

func TestCreditsPublishesTheActiveFeeScheduleBounds(t *testing.T) {
	e := creditsEnv(t, &fakeFeeSchedules{schedule: openRouterSchedule()}, "USD")
	body := getCredits(t, e)

	purchase, ok := body["purchase"].(map[string]any)
	if !ok {
		t.Fatalf("credits must publish the purchase bounds: %v", body)
	}
	for field, want := range map[string]any{
		"fee_schedule_id":      "fs_launch_usd",
		"currency":             "USD",
		"min_amount":           "5.000000000000",
		"max_amount":           "25000.000000000000",
		"min_fee":              "0.800000000000",
		"minor_unit_scale":     float64(2),
		"min_amount_minor":     float64(500),
		"max_amount_minor":     float64(2_500_000),
		"min_fee_minor":        float64(80),
		"fee_rate_numerator":   float64(55000),
		"fee_rate_denominator": float64(1000000),
		"rounding_mode":        "half_up",
		"collects_tax":         false,
	} {
		if purchase[field] != want {
			t.Errorf("purchase.%s = %#v, want %#v", field, purchase[field], want)
		}
	}

	num := purchase["fee_rate_numerator"].(float64)
	den := purchase["fee_rate_denominator"].(float64)
	if num*100/den != 5.5 {
		t.Errorf("the published rational must reconstruct 5.5%%, got %v", num*100/den)
	}
}

func TestCreditsStillAnswersWithoutAFeeSchedule(t *testing.T) {
	for _, tc := range []struct {
		name string
		fees *fakeFeeSchedules
	}{
		{"no schedule covers this currency", &fakeFeeSchedules{
			err: &billing.ProtocolError{Code: billing.CodeNoFeeSchedule,
				Status: http.StatusServiceUnavailable, Message: "no schedule"}}},
		{"the schedule table is unreadable", &fakeFeeSchedules{
			err: errors.New("connection refused")}},
		{"this build has no fee source at all", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := creditsEnv(t, tc.fees, "USD")
			body := getCredits(t, e)
			if body["currency"] != "USD" {
				t.Errorf("the currency is configuration and is always known: %v", body["currency"])
			}
			if _, present := body["purchase"]; present {
				t.Errorf("bounds must be OMITTED rather than invented: %v", body["purchase"])
			}
			if _, present := body["ledger_balance"]; !present {
				t.Error("the balance must still be readable")
			}
		})
	}
}

func getCredits(t *testing.T, e env) map[string]any {
	t.Helper()
	rr := e.call(t, http.MethodGet, "/v1/billing/credits",
		e.gatewayToken(t, "org_00000000000000aa", 7), "")
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rr.Code, rr.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return body
}
