package httpapi

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"tokevo/billing/internal/infrastructure/stripegw"
)

const testWebhookSecret = "whsec_httpapi_test_secret"

func webhookRouter(t *testing.T, api *WebhookAPI) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST(api.Path(), api.PostWebhook)
	return r
}

func testStripeWebhookAPI(t *testing.T, secret string) *WebhookAPI {
	t.Helper()
	gw, err := stripegw.New(stripegw.Config{SecretKey: "sk_test_abc", WebhookSecret: secret, Band: stripegw.BandTest})
	if err != nil {
		t.Fatal(err)
	}
	return &WebhookAPI{Provider: gw}
}

func signedEvent(t *testing.T, payload []byte, secret string, at time.Time) *http.Request {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/v1/billing/webhooks/stripe",
		strings.NewReader(string(payload)))
	req.Header.Set("Stripe-Signature", signStripePayload(payload, secret, at))
	req.Header.Set("Content-Type", "application/json")
	return req
}

func testEventPayload(t *testing.T, id string, livemode bool) []byte {
	t.Helper()
	body, err := json.Marshal(map[string]any{
		"id": id, "object": "event", "type": "checkout.session.completed",
		"api_version": "2024-06-20.acacia", "created": time.Now().Unix(),
		"livemode": livemode,
		"data": map[string]any{"object": map[string]any{
			"id": "cs_test_x", "object": "checkout.session",
			"status": "complete", "payment_status": "unpaid",
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func TestWebhookRefusesAnUnsignedRequest(t *testing.T) {
	api := testStripeWebhookAPI(t, testWebhookSecret)
	r := webhookRouter(t, api)

	cases := map[string]func() *http.Request{
		"no signature header": func() *http.Request {
			return httptest.NewRequest(http.MethodPost, "/v1/billing/webhooks/stripe",
				strings.NewReader(string(testEventPayload(t, "evt_a", false))))
		},
		"garbage signature": func() *http.Request {
			req := httptest.NewRequest(http.MethodPost, "/v1/billing/webhooks/stripe",
				strings.NewReader(string(testEventPayload(t, "evt_b", false))))
			req.Header.Set("Stripe-Signature", "t=1,v1=deadbeef")
			return req
		},
		"signed with the wrong secret": func() *http.Request {
			return signedEvent(t, testEventPayload(t, "evt_c", false), "whsec_attacker", time.Now())
		},
		"signature outside the tolerance window": func() *http.Request {
			return signedEvent(t, testEventPayload(t, "evt_d", false),
				testWebhookSecret, time.Now().Add(-24*time.Hour))
		},
		"body tampered after signing": func() *http.Request {
			payload := testEventPayload(t, "evt_e", false)
			req := signedEvent(t, payload, testWebhookSecret, time.Now())
			req.Body = httptest.NewRequest(http.MethodPost, "/",
				strings.NewReader(strings.Replace(string(payload), "unpaid", "paid", 1))).Body
			return req
		},
	}
	for name, build := range cases {
		t.Run(name, func(t *testing.T) {
			w := httptest.NewRecorder()
			r.ServeHTTP(w, build())
			if w.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400", w.Code)
			}
			body := w.Body.String()
			if !strings.Contains(body, "webhook.invalid_signature") {
				t.Errorf("body = %s, want the terse invalid-signature code", body)
			}
			for _, leak := range []string{"tolerance", "expected", "whsec"} {
				if strings.Contains(strings.ToLower(body), leak) {
					t.Errorf("the refusal leaks %q: %s", leak, body)
				}
			}
		})
	}
}

func TestWebhookRefusesABandMismatchWith400(t *testing.T) {
	api := testStripeWebhookAPI(t, testWebhookSecret)
	r := webhookRouter(t, api)

	w := httptest.NewRecorder()
	r.ServeHTTP(w, signedEvent(t, testEventPayload(t, "evt_live", true), testWebhookSecret, time.Now()))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (a 5xx would make Stripe retry forever)", w.Code)
	}
	if !strings.Contains(w.Body.String(), "webhook.livemode_mismatch") {
		t.Errorf("body = %s, want the livemode-mismatch code", w.Body.String())
	}

	w = httptest.NewRecorder()
	unsigned := httptest.NewRequest(http.MethodPost, "/v1/billing/webhooks/stripe",
		strings.NewReader(string(testEventPayload(t, "evt_live2", true))))
	r.ServeHTTP(w, unsigned)
	if !strings.Contains(w.Body.String(), "webhook.invalid_signature") {
		t.Errorf("an unsigned live event must get the generic signature refusal, got %s", w.Body.String())
	}
}

func TestWebhookRefusesAnOversizedBody(t *testing.T) {
	api := testStripeWebhookAPI(t, testWebhookSecret)
	r := webhookRouter(t, api)

	huge := strings.Repeat("x", MaxWebhookBody+4096)
	req := httptest.NewRequest(http.MethodPost, "/v1/billing/webhooks/stripe", strings.NewReader(huge))
	req.Header.Set("Stripe-Signature", "t=1,v1=deadbeef")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413", w.Code)
	}
	if !strings.Contains(w.Body.String(), "webhook.too_large") {
		t.Errorf("body = %s, want the too-large code", w.Body.String())
	}
}

func TestVerifyEventToleratesAnAPIVersionSkew(t *testing.T) {
	payload := testEventPayload(t, "evt_skew", false)
	ev, err := stripegw.VerifyEvent(payload, signStripePayload(payload, testWebhookSecret, time.Now()), testWebhookSecret)
	if err != nil {
		t.Fatalf("an event from an older API version must still verify: %v", err)
	}
	if ev.ID != "evt_skew" {
		t.Errorf("event id = %q", ev.ID)
	}
	if _, err := stripegw.VerifyEvent(payload, "t=1,v1=deadbeef", testWebhookSecret); err == nil {
		t.Fatal("a bad signature must still be refused")
	}
}

func TestVerifyEventRefusesAnEmptySecret(t *testing.T) {
	payload := testEventPayload(t, "evt_nosecret", false)
	if _, err := stripegw.VerifyEvent(payload, "t=1,v1=x", ""); err == nil {
		t.Fatal("verification with an empty signing secret must be refused")
	}
	if _, err := stripegw.VerifyEvent(payload, "t=1,v1=x", "   "); err == nil {
		t.Fatal("a whitespace secret is an empty secret")
	}
}

func signStripePayload(payload []byte, secret string, at time.Time) string {
	ts := strconv.FormatInt(at.Unix(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts + "."))
	mac.Write(payload)
	return "t=" + ts + ",v1=" + hex.EncodeToString(mac.Sum(nil))
}
