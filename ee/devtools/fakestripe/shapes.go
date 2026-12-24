package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

func (s *server) deliver(event map[string]any) map[string]any {
	payload, _ := json.Marshal(event)
	if s.webhookURL == "" {
		return map[string]any{"delivered": false, "event": event}
	}
	ts := time.Now().Unix()
	mac := hmac.New(sha256.New, []byte(s.webhookSecret))
	fmt.Fprintf(mac, "%d.%s", ts, payload)
	sig := fmt.Sprintf("t=%d,v1=%s", ts, hex.EncodeToString(mac.Sum(nil)))

	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, s.webhookURL, bytes.NewReader(payload))
	if err != nil {
		return map[string]any{"delivered": false, "error": err.Error(), "event_id": event["id"]}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Stripe-Signature", sig)
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return map[string]any{"delivered": false, "error": err.Error(), "event_id": event["id"]}
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<10))
	return map[string]any{
		"delivered": true, "event_id": event["id"], "event_type": event["type"],
		"webhook_status": resp.StatusCode, "webhook_body": string(body),
	}
}

func (s *server) deliverAsync(events []map[string]any) {
	for _, ev := range events {
		go func(ev map[string]any) {
			res := s.deliver(ev)
			log.Printf("fakestripe: %v -> %v", ev["type"], res["webhook_status"])
		}(ev)
	}
}

func (s *server) sessionJSON(sess *session, expand []string) map[string]any {
	out := map[string]any{
		"id": sess.ID, "object": "checkout.session", "url": sess.URL,
		"status": sess.Status, "payment_status": sess.PaymentStatus,
		"amount_total": sess.AmountMinor, "currency": strings.ToLower(sess.Currency),
		"livemode": s.livemode, "expires_at": sess.ExpiresAt,
		"metadata": sess.Metadata,
	}
	if sess.CustomerID != "" {
		out["customer"] = map[string]any{"id": sess.CustomerID, "object": "customer"}
	}
	wantIntent := sess.IntentID != ""
	if !wantIntent {
		return out
	}
	pi := map[string]any{"id": sess.IntentID, "object": "payment_intent"}
	if ch := s.charges[sess.ChargeID]; ch != nil && expandedAny(expand, "payment_intent.latest_charge") {
		pi["latest_charge"] = s.chargeJSON(ch, expand)
	}
	out["payment_intent"] = pi
	return out
}

func (s *server) chargeJSON(ch *charge, expand []string) map[string]any {
	status := firstNonEmpty(ch.Status, "succeeded")
	created := ch.Created
	if created == 0 {
		created = time.Now().Unix()
	}
	out := map[string]any{
		"id": ch.ID, "object": "charge", "amount": ch.AmountMinor,
		"amount_refunded": ch.RefundedMinor, "currency": strings.ToLower(ch.Currency),
		"disputed": ch.Disputed, "livemode": s.livemode,
		"created":        created,
		"status":         status,
		"paid":           status == "succeeded",
		"description":    orNil(ch.Description),
		"customer":       orNil(ch.CustomerID),
		"payment_method": orNil(ch.PaymentMethodID),
		"payment_intent": map[string]any{"id": ch.IntentID, "object": "payment_intent"},
		"payment_method_details": map[string]any{
			"type": "card", "card": cardJSON(chargeCard(ch)),
		},
		"receipt_url": nil,
	}
	if status == "succeeded" {
		out["receipt_url"] = s.publicURL + "/receipts/" + ch.ID
	} else {
		out["failure_code"] = ch.FailureCode
		out["failure_message"] = ch.FailureMessage
	}
	if ch.BalanceTxnID != "" {
		out["balance_transaction"] = map[string]any{
			"id": ch.BalanceTxnID, "object": "balance_transaction",
		}
	}
	if expandedAny(expand, "refunds") {
		data := []any{}
		for _, ref := range s.refunds {
			if ref.ChargeID == ch.ID {
				data = append(data, s.refundJSON(ref, false))
			}
		}
		out["refunds"] = map[string]any{"object": "list", "has_more": false, "data": data}
	}
	return out
}

func chargeCard(ch *charge) card {
	if ch.Card.Last4 == "" {
		return defaultCard
	}
	return ch.Card
}

func (s *server) refundJSON(ref *refund, withCharge bool) map[string]any {
	out := map[string]any{
		"id": ref.ID, "object": "refund", "amount": ref.AmountMinor,
		"currency": strings.ToLower(ref.Currency), "status": ref.Status,
		"created": ref.Created, "metadata": ref.Metadata,
	}
	if withCharge {
		if ch := s.charges[ref.ChargeID]; ch != nil {
			out["charge"] = map[string]any{
				"id": ch.ID, "object": "charge", "created": ch.Created,
				"livemode": s.livemode,
			}
			out["payment_intent"] = map[string]any{"id": ch.IntentID, "object": "payment_intent"}
		}
	} else {
		out["charge"] = ref.ChargeID
	}
	return out
}

func (s *server) disputeJSON(d *dispute) map[string]any {
	return map[string]any{
		"id": d.ID, "object": "dispute", "charge": d.ChargeID,
		"amount": d.AmountMinor, "currency": strings.ToLower(d.Currency),
		"status": d.Status, "reason": d.Reason, "created": d.Created,
		"livemode": s.livemode,
	}
}

func (s *server) customerJSON(c *customer) map[string]any {
	return map[string]any{
		"id": c.ID, "object": "customer", "livemode": s.livemode,
		"email": c.Email, "name": c.Name, "metadata": nonNil(c.Metadata),
		"created": c.Created, "default_source": nil,
		"invoice_settings": map[string]any{
			"default_payment_method": orNil(c.DefaultPaymentMethodID),
		},
	}
}

func (s *server) paymentMethodJSON(pm *paymentMethod) map[string]any {
	return map[string]any{
		"id": pm.ID, "object": "payment_method", "type": "card",
		"livemode": s.livemode, "created": pm.Created,
		"customer": orNil(pm.CustomerID), "card": cardJSON(pm.Card),
		"metadata": map[string]string{},
	}
}

func cardJSON(c card) map[string]any {
	return map[string]any{
		"brand": c.Brand, "last4": c.Last4, "exp_month": c.ExpMonth, "exp_year": c.ExpYear,
		"funding": "credit", "country": "US",
	}
}

func (s *server) setupIntentJSON(si *setupIntent, expand []string) map[string]any {
	out := map[string]any{
		"id": si.ID, "object": "setup_intent", "client_secret": si.ClientSecret,
		"status": si.Status, "customer": orNil(si.CustomerID), "usage": si.Usage,
		"livemode": s.livemode, "metadata": nonNil(si.Metadata), "created": si.Created,
		"payment_method_types": si.PaymentMethodTypes,
		"payment_method":       nil,
		"last_setup_error":     mapOrNil(si.LastSetupError),
		"next_action":          mapOrNil(si.NextAction),
	}
	if si.PaymentMethodID != "" {
		out["payment_method"] = si.PaymentMethodID
		if pm := s.paymentMethods[si.PaymentMethodID]; pm != nil && wantsExpand(expand, "payment_method") {
			out["payment_method"] = s.paymentMethodJSON(pm)
		}
	}
	return out
}

func (s *server) paymentIntentJSON(pi *paymentIntent, expand []string) map[string]any {
	var received int64
	if pi.Status == "succeeded" {
		received = pi.AmountMinor
	}
	out := map[string]any{
		"id": pi.ID, "object": "payment_intent", "client_secret": pi.ClientSecret,
		"amount": pi.AmountMinor, "amount_received": received, "amount_capturable": int64(0),
		"currency": strings.ToLower(pi.Currency), "customer": orNil(pi.CustomerID),
		"status": pi.Status, "description": orNil(pi.Description),
		"livemode": s.livemode, "metadata": nonNil(pi.Metadata), "created": pi.Created,
		"payment_method_types": pi.PaymentMethodTypes,
		"setup_future_usage":   orNil(pi.SetupFutureUsage),
		"capture_method":       "automatic",
		"confirmation_method":  "automatic",
		"payment_method":       nil,
		"latest_charge":        nil,
		"last_payment_error":   mapOrNil(pi.LastPaymentError),
		"next_action":          mapOrNil(pi.NextAction),
	}
	if pi.PaymentMethodID != "" {
		out["payment_method"] = pi.PaymentMethodID
		if pm := s.paymentMethods[pi.PaymentMethodID]; pm != nil && wantsExpand(expand, "payment_method") {
			out["payment_method"] = s.paymentMethodJSON(pm)
		}
	}
	if pi.ChargeID != "" {
		out["latest_charge"] = pi.ChargeID
		if ch := s.charges[pi.ChargeID]; ch != nil && wantsExpand(expand, "latest_charge") {
			out["latest_charge"] = s.chargeJSON(ch, subExpand(expand, "latest_charge."))
		}
	}
	return out
}

func (s *server) eventJSON(kind string, object map[string]any) map[string]any {
	s.seq++
	return map[string]any{
		"id": fmt.Sprintf("evt_fake%s%04d", s.nonce, s.seq), "object": "event",
		"type": kind, "created": time.Now().Unix(), "livemode": s.livemode,
		"api_version": "2025-01-01",
		"data":        map[string]any{"object": object},
	}
}

func cardError(code, declineCode, msg string) map[string]any {
	out := map[string]any{
		"type": "card_error", "code": code, "message": msg,
		"doc_url": "https://stripe.com/docs/error-codes/" + strings.ReplaceAll(code, "_", "-"),
	}
	if declineCode != "" {
		out["decline_code"] = declineCode
	}
	return out
}

func (s *server) form(r *http.Request) url.Values {
	body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	vals, _ := url.ParseQuery(string(body))
	r.Body = io.NopCloser(bytes.NewReader(body))
	r.Header.Set("X-Fake-Body", string(body))
	return vals
}

func (s *server) replayed(w http.ResponseWriter, r *http.Request) bool {
	key := r.Header.Get("Idempotency-Key")
	if key == "" {
		return false
	}
	entry, ok := s.idem[s.idemKey(r, key)]
	if !ok {
		return false
	}
	if entry.body != r.Header.Get("X-Fake-Body") {
		s.idempotencyError(w, key)
		return true
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Idempotent-Replayed", "true")
	if entry.status != 0 {
		w.WriteHeader(entry.status)
	}
	_, _ = w.Write(entry.answer)
	return true
}

func (s *server) remember(r *http.Request, out map[string]any) {
	s.rememberWith(r, http.StatusOK, out)
}

func (s *server) rememberWith(r *http.Request, status int, out map[string]any) {
	key := r.Header.Get("Idempotency-Key")
	if key == "" {
		return
	}
	raw, _ := json.Marshal(out)
	raw = append(raw, '\n')
	s.idem[s.idemKey(r, key)] = idemEntry{body: r.Header.Get("X-Fake-Body"), status: status, answer: raw}
}

func (s *server) idemKey(r *http.Request, key string) string {
	return r.URL.Path + "|" + key
}

type idemEntry struct {
	body   string
	status int
	answer json.RawMessage
}

func (s *server) idempotencyError(w http.ResponseWriter, key string) {
	s.fail(w, http.StatusBadRequest, "idempotency_error", "",
		"Keys for idempotent requests can only be used with the same parameters they "+
			"were first used with. Try using a key other than "+key)
}

func (s *server) fail(w http.ResponseWriter, status int, typ, code, msg string) {
	body := map[string]any{"type": typ, "message": msg}
	if code != "" {
		body["code"] = code
	}
	writeStatusJSON(w, status, map[string]any{"error": body})
}

func writeJSON(w http.ResponseWriter, v any) {
	writeStatusJSON(w, http.StatusOK, v)
}

func writeStatusJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if corsPath(r.URL.Path) {
			h := w.Header()
			h.Set("Access-Control-Allow-Origin", "*")
			h.Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Idempotency-Key, Stripe-Version, Stripe-Account")
			h.Set("Access-Control-Max-Age", "600")
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func corsPath(p string) bool {
	return strings.HasPrefix(p, "/v1/payment_methods") ||
		strings.HasPrefix(p, "/v1/setup_intents") ||
		p == "/_control/confirm" ||
		(strings.HasPrefix(p, "/v1/payment_intents/") && strings.HasSuffix(p, "/confirm"))
}

func metadataFromForm(vals url.Values) map[string]string {
	return metadataFromFormPrefix(vals, "metadata[")
}

func metadataFromFormPrefix(vals url.Values, prefix string) map[string]string {
	out := map[string]string{}
	for k := range vals {
		if strings.HasPrefix(k, prefix) && strings.HasSuffix(k, "]") {
			out[strings.TrimSuffix(strings.TrimPrefix(k, prefix), "]")] = vals.Get(k)
		}
	}
	return out
}

func typesFromForm(vals url.Values) []string {
	idx := []int{}
	byIdx := map[int]string{}
	for k := range vals {
		if strings.HasPrefix(k, "payment_method_types[") && strings.HasSuffix(k, "]") {
			n, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(k, "payment_method_types["), "]"))
			if err == nil {
				idx = append(idx, n)
				byIdx[n] = vals.Get(k)
			}
		}
	}
	if len(idx) == 0 {
		return []string{"card"}
	}
	sort.Ints(idx)
	out := make([]string, 0, len(idx))
	for _, n := range idx {
		out = append(out, byIdx[n])
	}
	return out
}

func expandOf(r *http.Request, form url.Values) []string {
	out := []string{}
	for _, vals := range []url.Values{r.URL.Query(), form} {
		for key, v := range vals {
			if key == "expand" || key == "expand[]" || strings.HasPrefix(key, "expand[") {
				out = append(out, v...)
			}
		}
	}
	return out
}

func expandedAny(expand []string, path string) bool {
	if len(expand) == 0 {
		return true
	}
	for _, e := range expand {
		if strings.HasPrefix(e, path) || strings.HasPrefix(path, e) {
			return true
		}
	}
	return false
}

func wantsExpand(expand []string, path string) bool {
	for _, e := range expand {
		if e == path || strings.HasPrefix(e, path+".") {
			return true
		}
	}
	return false
}

func subExpand(expand []string, prefix string) []string {
	out := []string{"-"}
	for _, e := range expand {
		if strings.HasPrefix(e, prefix) {
			out = append(out, strings.TrimPrefix(e, prefix))
		}
	}
	return out
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func orNil(v string) any {
	if v == "" {
		return nil
	}
	return v
}

func mapOrNil(m map[string]any) any {
	if m == nil {
		return nil
	}
	return m
}

func nonNil(m map[string]string) map[string]string {
	if m == nil {
		return map[string]string{}
	}
	return m
}
