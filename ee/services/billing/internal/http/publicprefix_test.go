package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"tokevo/billing/internal/infrastructure/stripegw"
)

func TestPublicPrefixCannotReachTheAuthenticatedSurface(t *testing.T) {
	jwksURL, _ := jwksFixture(t)
	cfg := baseValidConfig()
	cfg.DelegationJWKSURL = jwksURL
	cfg.DelegationAudience = "tokevo-billing"
	cfg.Stripe.SecretKey = "sk_test_abc"
	cfg.Stripe.Band = "test"
	t.Setenv("TOKEVO_DELEGATION_PERMISSIVE_REVOCATION", "1")

	gw, err := stripegw.New(stripegw.Config{SecretKey: "sk_test_abc", WebhookSecret: "whsec_x", Band: stripegw.BandTest})
	if err != nil {
		t.Fatal(err)
	}
	router, err := NewRouterWithDeposits(context.Background(), cfg, nil, &depositWiring{
		api:      &DepositAPI{},
		ops:      &OpsAPI{},
		webhooks: []*WebhookAPI{{Provider: gw}},
	})
	if err != nil {
		t.Fatalf("build router: %v", err)
	}

	attempts := []string{
		"/v1/billing/checkout/../deposits/11111111-1111-1111-1111-111111111111",
		"/v1/billing/checkout/success/../../deposits/11111111-1111-1111-1111-111111111111",
		"/v1/billing/checkout/%2e%2e/deposits/11111111-1111-1111-1111-111111111111",
		"/v1/billing/checkout/..%2fdeposits",
		"/v1/billing/deposits/11111111-1111-1111-1111-111111111111",
		"/v1/billing/credits",
		"/V1/BILLING/DEPOSITS/11111111-1111-1111-1111-111111111111",
	}
	for _, path := range attempts {
		t.Run(path, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)

			switch {
			case w.Code == http.StatusUnauthorized,
				w.Code == http.StatusNotFound,
				w.Code == http.StatusMethodNotAllowed,
				w.Code >= 300 && w.Code < 400:
			default:
				t.Fatalf("%s returned %d without a credential; body: %s",
					path, w.Code, w.Body.String())
			}
			for _, leak := range []string{"credited", "ledger_balance", "billing_subject_id", "debt"} {
				if strings.Contains(w.Body.String(), leak) {
					t.Errorf("%s leaked %q: %s", path, leak, w.Body.String())
				}
			}
		})
	}
}

func TestPublicRoutesAreExactlyTheThreeIntendedOnes(t *testing.T) {
	jwksURL, _ := jwksFixture(t)
	cfg := baseValidConfig()
	cfg.DelegationJWKSURL = jwksURL
	cfg.DelegationAudience = "tokevo-billing"
	cfg.Stripe.SecretKey = "sk_test_abc"
	cfg.Stripe.Band = "test"
	t.Setenv("TOKEVO_DELEGATION_PERMISSIVE_REVOCATION", "1")

	gw, _ := stripegw.New(stripegw.Config{SecretKey: "sk_test_abc", WebhookSecret: "whsec_x", Band: stripegw.BandTest})
	router, err := NewRouterWithDeposits(context.Background(), cfg, nil, &depositWiring{
		api:      &DepositAPI{},
		ops:      &OpsAPI{},
		webhooks: []*WebhookAPI{{Provider: gw}},
	})
	if err != nil {
		t.Fatal(err)
	}

	want := map[string]bool{
		"POST /v1/billing/webhooks/stripe":            true,
		"GET /v1/billing/checkout/success/:depositId": true,
		"GET /v1/billing/checkout/cancel/:depositId":  true,
	}
	got := map[string]bool{}
	for _, r := range router.Routes() {
		if !strings.HasPrefix(r.Path, "/v1/billing") {
			continue
		}
		key := r.Method + " " + r.Path
		if want[key] {
			got[key] = true
			continue
		}
		req := httptest.NewRequest(r.Method, strings.NewReplacer(
			":depositId", "11111111-1111-1111-1111-111111111111").Replace(r.Path), nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code == http.StatusOK {
			t.Errorf("%s answered 200 with no credential; it must be inside the JWT group", key)
		}
	}
	for key := range want {
		if !got[key] {
			t.Errorf("the intended public route %s is not registered", key)
		}
	}
}
