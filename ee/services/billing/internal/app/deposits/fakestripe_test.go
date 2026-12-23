package deposits_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeStripe struct {
	t      *testing.T
	server *httptest.Server

	mu               sync.Mutex
	customersByKey   map[string]*fakeCustomer
	sessionsByKey    map[string]*fakeSession
	sessionsByID     map[string]*fakeSession
	sessionsByCharge map[string]*fakeSession
	disputes         map[string]*fakeDispute
	disputesByCharge map[string][]string
	refundsByCharge  map[string][]*fakeRefund
	bodyByKey        map[string]string

	customerCreates int
	sessionCreates  int
	sessionReads    int
	disputeReads    int
	disputeLists    int
	chargeReads     int
	refundLists     int
	refundReads     int

	failNextSessionCreate        bool
	dropNextSessionResponse      bool
	dropNextIntentResponse       bool
	omitNextSessionPaymentIntent bool
	failSessionReads             bool
	failDisputeRead              bool

	refundControls
	selfServeState

	seq int
}

type fakeCustomer struct {
	ID    string
	Email string
}

type fakeSession struct {
	ID              string
	CustomerID      string
	AmountTotal     int64
	Currency        string
	Metadata        map[string]string
	ExpiresAt       int64
	Livemode        bool
	Status          string
	PaymentStatus   string
	PaymentIntentID string
	ChargeID        string
	BalanceTxnID    string
	AmountRefunded  int64
	Disputed        bool
}

func newFakeStripe(t *testing.T) *fakeStripe {
	t.Helper()
	f := &fakeStripe{
		t:                t,
		customersByKey:   map[string]*fakeCustomer{},
		sessionsByKey:    map[string]*fakeSession{},
		sessionsByID:     map[string]*fakeSession{},
		sessionsByCharge: map[string]*fakeSession{},
		disputes:         map[string]*fakeDispute{},
		disputesByCharge: map[string][]string{},
		refundsByCharge:  map[string][]*fakeRefund{},
		bodyByKey:        map[string]string{},
		selfServeState:   newSelfServeState(),
	}
	f.server = httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(f.server.Close)
	return f
}

func (f *fakeStripe) URL() string { return f.server.URL }

func (f *fakeStripe) handle(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	body := string(raw)
	key := r.Header.Get("Idempotency-Key")

	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/v1/customers":
		f.createCustomer(w, key, body)
	case f.handleSelfServe(w, r, key, body):
	case r.Method == http.MethodPost && r.URL.Path == "/v1/checkout/sessions":
		f.createSession(w, key, body)
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/checkout/sessions/"):
		f.readSession(w, strings.TrimPrefix(r.URL.Path, "/v1/checkout/sessions/"))
	case r.Method == http.MethodGet && r.URL.Path == "/v1/disputes":
		f.listDisputes(w, r.URL.Query().Get("charge"))
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/disputes/"):
		f.readDispute(w, strings.TrimPrefix(r.URL.Path, "/v1/disputes/"))
	case r.Method == http.MethodPost && r.URL.Path == "/v1/refunds":
		f.createRefund(w, key, body)
	case r.Method == http.MethodGet && r.URL.Path == "/v1/refunds":
		f.listRefunds(w, r.URL.Query().Get("charge"), r.URL.Query().Get("starting_after"))
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/refunds/"):
		f.readRefund(w, strings.TrimPrefix(r.URL.Path, "/v1/refunds/"))
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/charges/"):
		if f.failNextChargeRead {
			f.failNextChargeRead = false
			f.stripeError(w, http.StatusInternalServerError, "api_error", "",
				"the fake failed one charge read")
			return
		}
		f.readCharge(w, strings.TrimPrefix(r.URL.Path, "/v1/charges/"))
	default:
		f.stripeError(w, http.StatusNotFound, "invalid_request_error", "resource_missing",
			"the fake models only the endpoints this service uses; got "+r.Method+" "+r.URL.Path)
	}
}

func (f *fakeStripe) createCustomer(w http.ResponseWriter, key, body string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if key == "" {
		f.stripeError(w, http.StatusBadRequest, "invalid_request_error", "parameter_missing",
			"this fake requires an Idempotency-Key on customer creation")
		return
	}
	if existing, ok := f.customersByKey[key]; ok {
		writeJSON(w, map[string]any{"id": existing.ID, "object": "customer", "livemode": false})
		return
	}
	f.seq++
	c := &fakeCustomer{ID: fmt.Sprintf("cus_fake%03d", f.seq), Email: parseForm(body)["email"]}
	f.customersByKey[key] = c
	f.customerEmails[c.ID] = c.Email
	f.customerCreates++
	writeJSON(w, map[string]any{"id": c.ID, "object": "customer", "livemode": false})
}

func (f *fakeStripe) createSession(w http.ResponseWriter, key, body string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failNextSessionCreate {
		f.failNextSessionCreate = false
		f.stripeError(w, http.StatusInternalServerError, "api_error", "",
			"the fake was asked to fail this checkout create")
		return
	}
	if key == "" {
		f.stripeError(w, http.StatusBadRequest, "invalid_request_error", "parameter_missing",
			"this fake requires an Idempotency-Key on checkout session creation")
		return
	}
	if existing, ok := f.sessionsByKey[key]; ok {
		if prior := f.bodyByKey[key]; prior != body {
			f.stripeError(w, http.StatusBadRequest, "idempotency_error", "idempotency_key_in_use",
				"the idempotency key was reused with different parameters")
			return
		}
		writeJSON(w, sessionJSON(existing, false))
		return
	}
	form := parseForm(body)
	f.seq++
	s := &fakeSession{
		ID:              fmt.Sprintf("cs_fake%03d", f.seq),
		CustomerID:      form["customer"],
		AmountTotal:     atoi64(form["line_items[0][price_data][unit_amount]"]),
		Currency:        strings.ToUpper(form["line_items[0][price_data][currency]"]),
		Metadata:        map[string]string{},
		ExpiresAt:       atoi64(form["expires_at"]),
		Status:          "open",
		PaymentStatus:   "unpaid",
		PaymentIntentID: fmt.Sprintf("pi_fake%03d", f.seq),
	}
	for k, v := range form {
		if strings.HasPrefix(k, "metadata[") && strings.HasSuffix(k, "]") {
			s.Metadata[strings.TrimSuffix(strings.TrimPrefix(k, "metadata["), "]")] = v
		}
	}
	f.sessionsByKey[key] = s
	f.sessionsByID[s.ID] = s
	f.bodyByKey[key] = body
	f.sessionCreates++
	if f.omitNextSessionPaymentIntent {
		f.omitNextSessionPaymentIntent = false
		out := sessionJSON(s, false)
		delete(out, "payment_intent")
		writeJSON(w, out)
		return
	}
	if f.dropNextSessionResponse {
		f.dropNextSessionResponse = false
		f.stripeError(w, http.StatusInternalServerError, "api_error", "",
			"the fake created the session and lost the response")
		return
	}
	writeJSON(w, sessionJSON(s, false))
}

func (f *fakeStripe) readSession(w http.ResponseWriter, id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sessionReads++
	if f.failSessionReads {
		f.stripeError(w, http.StatusInternalServerError, "api_error", "",
			"the fake was asked to fail session reads")
		return
	}
	s, ok := f.sessionsByID[id]
	if !ok {
		f.stripeError(w, http.StatusNotFound, "invalid_request_error", "resource_missing",
			"no such checkout session: "+id)
		return
	}
	writeJSON(w, sessionJSON(s, true))
}

func sessionJSON(s *fakeSession, expand bool) map[string]any {
	out := map[string]any{
		"id":             s.ID,
		"object":         "checkout.session",
		"livemode":       s.Livemode,
		"amount_total":   s.AmountTotal,
		"currency":       strings.ToLower(s.Currency),
		"status":         s.Status,
		"payment_status": s.PaymentStatus,
		"url":            "https://checkout.stripe.test/c/pay/" + s.ID,
		"expires_at":     s.ExpiresAt,
		"metadata":       s.Metadata,
		"customer":       s.CustomerID,
		"mode":           "payment",
	}
	if !expand {
		out["payment_intent"] = s.PaymentIntentID
		return out
	}
	pi := map[string]any{"id": s.PaymentIntentID, "object": "payment_intent"}
	if s.ChargeID != "" {
		charge := map[string]any{
			"id":              s.ChargeID,
			"object":          "charge",
			"amount_refunded": s.AmountRefunded,
			"refunded":        s.AmountRefunded >= s.AmountTotal && s.AmountTotal > 0,
			"disputed":        s.Disputed,
		}
		if s.BalanceTxnID != "" {
			charge["balance_transaction"] = map[string]any{
				"id": s.BalanceTxnID, "object": "balance_transaction",
			}
		}
		pi["latest_charge"] = charge
	}
	out["payment_intent"] = pi
	return out
}

func (f *fakeStripe) pay(sessionID string) *fakeSession {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, ok := f.sessionsByID[sessionID]
	if !ok {
		f.t.Fatalf("fake stripe: no session %s", sessionID)
	}
	s.Status = "complete"
	s.PaymentStatus = "paid"
	f.seq++
	s.ChargeID = fmt.Sprintf("ch_fake%03d", f.seq)
	s.BalanceTxnID = fmt.Sprintf("txn_fake%03d", f.seq)
	f.sessionsByCharge[s.ChargeID] = s
	return s
}

func (f *fakeStripe) completeUnpaid(sessionID string) *fakeSession {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := f.sessionsByID[sessionID]
	s.Status = "complete"
	s.PaymentStatus = "unpaid"
	return s
}

func (f *fakeStripe) expire(sessionID string) *fakeSession {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := f.sessionsByID[sessionID]
	s.Status = "expired"
	s.PaymentStatus = "unpaid"
	return s
}

func (f *fakeStripe) expireKeepingPayment(sessionID string) *fakeSession {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := f.sessionsByID[sessionID]
	s.Status = "expired"
	return s
}

func (f *fakeStripe) refund(sessionID string) *fakeSession {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := f.sessionsByID[sessionID]
	if s == nil {
		f.t.Fatalf("fake stripe: no session %s", sessionID)
	}
	s.AmountRefunded = s.AmountTotal
	return s
}

func (f *fakeStripe) dispute(sessionID string) *fakeSession {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := f.sessionsByID[sessionID]
	if s == nil {
		f.t.Fatalf("fake stripe: no session %s", sessionID)
	}
	s.Disputed = true
	return s
}

func (f *fakeStripe) tamper(sessionID string, mutate func(*fakeSession)) fakeSession {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := f.sessionsByID[sessionID]
	if s == nil {
		f.t.Fatalf("fake stripe: no session %s", sessionID)
	}
	snapshot := *s
	mutate(s)
	return snapshot
}

func (f *fakeStripe) restoreSession(sessionID string, snapshot fakeSession) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if s := f.sessionsByID[sessionID]; s != nil {
		*s = snapshot
	}
}

func (f *fakeStripe) plantPaidSession(metadata map[string]string, amountMinor int64, currency string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seq++
	meta := make(map[string]string, len(metadata))
	for k, v := range metadata {
		meta[k] = v
	}
	s := &fakeSession{
		ID:              fmt.Sprintf("cs_planted%03d", f.seq),
		AmountTotal:     amountMinor,
		Currency:        strings.ToUpper(currency),
		Metadata:        meta,
		Status:          "complete",
		PaymentStatus:   "paid",
		PaymentIntentID: fmt.Sprintf("pi_planted%03d", f.seq),
		ChargeID:        fmt.Sprintf("ch_planted%03d", f.seq),
		BalanceTxnID:    fmt.Sprintf("txn_planted%03d", f.seq),
	}
	f.sessionsByID[s.ID] = s
	return s.ID
}

func (f *fakeStripe) sessionForIdempotencyKey(t *testing.T, key string) string {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	s := f.sessionsByKey[key]
	if s == nil {
		t.Fatalf("fake stripe: no session under idempotency key %q", key)
	}
	return s.ID
}

func (f *fakeStripe) session(sessionID string) *fakeSession {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.sessionsByID[sessionID]
}

func (f *fakeStripe) counts() (customers, sessionCreates, sessionReads int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.customerCreates, f.sessionCreates, f.sessionReads
}

func (f *fakeStripe) setFailNextSessionCreate() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failNextSessionCreate = true
}

func (f *fakeStripe) setOmitNextSessionPaymentIntent() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.omitNextSessionPaymentIntent = true
}

func (f *fakeStripe) setDropNextSessionResponse() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.dropNextSessionResponse = true
}

func (f *fakeStripe) sessionMetadata(sessionID string) map[string]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := f.sessionsByID[sessionID]
	if s == nil {
		return nil
	}
	out := make(map[string]string, len(s.Metadata))
	for k, v := range s.Metadata {
		out[k] = v
	}
	return out
}

func (f *fakeStripe) setFailSessionReads(v bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failSessionReads = v
}

func checkoutCompletedEvent(eventID string, s *fakeSession, livemode bool) []byte {
	return eventEnvelope(eventID, "checkout.session.completed", livemode,
		sessionEventObject(s, livemode))
}

func checkoutExpiredEvent(eventID string, s *fakeSession, livemode bool) []byte {
	return eventEnvelope(eventID, "checkout.session.expired", livemode,
		sessionEventObject(s, livemode))
}

func paymentIntentFailedEvent(eventID string, s *fakeSession, livemode bool, depositID string) []byte {
	return eventEnvelope(eventID, "payment_intent.payment_failed", livemode, map[string]any{
		"id":       s.PaymentIntentID,
		"object":   "payment_intent",
		"status":   "requires_payment_method",
		"amount":   s.AmountTotal,
		"currency": strings.ToLower(s.Currency),
		"livemode": livemode,
		"metadata": map[string]string{"tokevo_deposit_id": depositID},
		"last_payment_error": map[string]any{
			"code": "card_declined", "message": "Your card was declined.",
		},
	})
}

func unboundIntentSucceededEvent(
	eventID, intentID string, s *fakeSession, livemode bool, subjectID, depositID, binding string,
) []byte {
	meta := map[string]string{
		"tokevo_deposit_id":         depositID,
		"tokevo_billing_subject_id": subjectID,
	}
	if binding != "" {
		meta["tokevo_binding"] = binding
	}
	return eventEnvelope(eventID, "payment_intent.succeeded", livemode, map[string]any{
		"id":              intentID,
		"object":          "payment_intent",
		"status":          "succeeded",
		"amount":          s.AmountTotal,
		"amount_received": s.AmountTotal,
		"currency":        strings.ToLower(s.Currency),
		"livemode":        livemode,
		"metadata":        meta,
	})
}

func paymentIntentSucceededEventWithCharge(
	eventID string, s *fakeSession, livemode bool, subjectID, depositID, chargeID string,
) []byte {
	return eventEnvelope(eventID, "payment_intent.succeeded", livemode, map[string]any{
		"id":              s.PaymentIntentID,
		"object":          "payment_intent",
		"status":          "succeeded",
		"amount":          s.AmountTotal,
		"amount_received": s.AmountTotal,
		"currency":        strings.ToLower(s.Currency),
		"livemode":        livemode,
		"latest_charge":   chargeID,
		"metadata": map[string]string{
			"tokevo_deposit_id":         depositID,
			"tokevo_billing_subject_id": subjectID,
		},
	})
}

func paymentIntentFailedEventWithIntent(
	eventID, intentID, depositID, subjectID, binding string, amountMinor int64,
) []byte {
	meta := map[string]string{
		"tokevo_deposit_id":         depositID,
		"tokevo_billing_subject_id": subjectID,
	}
	if binding != "" {
		meta["tokevo_binding"] = binding
	}
	return eventEnvelope(eventID, "payment_intent.payment_failed", false, map[string]any{
		"id":       intentID,
		"object":   "payment_intent",
		"status":   "requires_payment_method",
		"amount":   amountMinor,
		"currency": "usd",
		"livemode": false,
		"metadata": meta,
		"last_payment_error": map[string]any{
			"code": "card_declined", "message": "Your card was declined.",
		},
	})
}

func paymentIntentSucceededEvent(eventID string, s *fakeSession, livemode bool, subjectID, depositID string) []byte {
	return eventEnvelope(eventID, "payment_intent.succeeded", livemode, map[string]any{
		"id":              s.PaymentIntentID,
		"object":          "payment_intent",
		"status":          "succeeded",
		"amount":          s.AmountTotal,
		"amount_received": s.AmountTotal,
		"currency":        strings.ToLower(s.Currency),
		"livemode":        livemode,
		"latest_charge":   s.ChargeID,
		"metadata": map[string]string{
			"tokevo_deposit_id":         depositID,
			"tokevo_billing_subject_id": subjectID,
		},
	})
}

func sessionEventObject(s *fakeSession, livemode bool) map[string]any {
	return map[string]any{
		"id":             s.ID,
		"object":         "checkout.session",
		"status":         s.Status,
		"payment_status": s.PaymentStatus,
		"amount_total":   s.AmountTotal,
		"currency":       strings.ToLower(s.Currency),
		"livemode":       livemode,
		"metadata":       s.Metadata,
		"customer":       s.CustomerID,
		"payment_intent": s.PaymentIntentID,
	}
}

func eventEnvelope(eventID, eventType string, livemode bool, object map[string]any) []byte {
	body, err := json.Marshal(map[string]any{
		"id":          eventID,
		"object":      "event",
		"api_version": "2024-06-20.acacia",
		"created":     time.Now().Unix(),
		"livemode":    livemode,
		"type":        eventType,
		"data":        map[string]any{"object": object},
	})
	if err != nil {
		panic(err)
	}
	return body
}

func writeJSON(w http.ResponseWriter, body any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(body)
}

func (f *fakeStripe) stripeError(w http.ResponseWriter, status int, typ, code, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]any{"type": typ, "code": code, "message": msg},
	})
}

func parseForm(body string) map[string]string {
	out := map[string]string{}
	for _, pair := range strings.Split(body, "&") {
		k, v, ok := strings.Cut(pair, "=")
		if !ok {
			continue
		}
		out[urlUnescape(k)] = urlUnescape(v)
	}
	return out
}

func urlUnescape(s string) string {
	s = strings.ReplaceAll(s, "+", " ")
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) {
			if v, err := strconv.ParseUint(s[i+1:i+3], 16, 8); err == nil {
				b.WriteByte(byte(v))
				i += 2
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func atoi64(s string) int64 {
	v, _ := strconv.ParseInt(s, 10, 64)
	return v
}
