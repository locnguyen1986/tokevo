package deposits_test

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type refundControls struct {
	refundCreates                map[string]*fakeRefundCreate
	refundSeq                    int
	refundCreateCalls            int
	nextRefundCreateStatus       string
	failNextRefundCreate         bool
	refundKeyInUse               bool
	dropNextRefundCreateResponse bool
	forceAlreadyRefunded         bool
	refundCreateOmitsCharge      bool
	refundCreateLivemode         bool
	nextRefundCreateAmountMinor  int64
	nextRefundCreateCurrency     string
	refundHidesMetadata          bool
	failRefundList               bool
	failRefundListAfter          int
	failRefundRead               bool
	failNextChargeRead           bool
	refundHidesCharge            bool
}

func (f *fakeStripe) createRefund(w http.ResponseWriter, key, body string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.refundCreateCalls++
	if key == "" {
		f.stripeError(w, http.StatusBadRequest, "invalid_request_error", "",
			"this fake requires an Idempotency-Key on refund creation")
		return
	}
	if f.failNextRefundCreate {
		f.failNextRefundCreate = false
		f.stripeError(w, http.StatusInternalServerError, "api_error", "",
			"the fake failed the refund create before storing anything")
		return
	}
	if f.refundKeyInUse {
		f.refundKeyInUse = false
		f.stripeError(w, http.StatusConflict, "idempotency_error", "idempotency_key_in_use",
			"another request with this Idempotency-Key is in progress")
		return
	}
	if f.refundCreates == nil {
		f.refundCreates = map[string]*fakeRefundCreate{}
	}
	if prior, ok := f.refundCreates[key]; ok {
		if prior.body != body {
			f.stripeError(w, http.StatusBadRequest, "idempotency_error", "",
				"a refund with this Idempotency-Key was created with a different body")
			return
		}
		writeJSON(w, f.refundJSON(prior.refund))
		return
	}

	vals, err := url.ParseQuery(body)
	if err != nil {
		f.stripeError(w, http.StatusBadRequest, "invalid_request_error", "", "unparseable body")
		return
	}
	chargeID := vals.Get("charge")
	if chargeID == "" {
		intent := vals.Get("payment_intent")
		for _, s := range f.sessionsByID {
			if s.PaymentIntentID == intent {
				chargeID = s.ChargeID
				break
			}
		}
	}
	s := f.sessionsByCharge[chargeID]
	if s == nil {
		f.stripeError(w, http.StatusNotFound, "invalid_request_error", "resource_missing",
			"no charge "+chargeID)
		return
	}
	amount, aerr := strconv.ParseInt(vals.Get("amount"), 10, 64)
	if aerr != nil || amount <= 0 {
		f.stripeError(w, http.StatusBadRequest, "invalid_request_error", "",
			"a refund needs an explicit positive amount")
		return
	}
	if f.forceAlreadyRefunded || s.AmountRefunded >= s.AmountTotal {
		f.stripeError(w, http.StatusBadRequest, "invalid_request_error", "charge_already_refunded",
			"the charge has already been refunded")
		return
	}

	status := f.nextRefundCreateStatus
	if status == "" {
		status = "succeeded"
	}
	f.nextRefundCreateStatus = ""
	booked := amount
	if f.nextRefundCreateAmountMinor != 0 {
		booked = f.nextRefundCreateAmountMinor
		f.nextRefundCreateAmountMinor = 0
	}
	currency := strings.ToUpper(s.Currency)
	if f.nextRefundCreateCurrency != "" {
		currency = strings.ToUpper(f.nextRefundCreateCurrency)
		f.nextRefundCreateCurrency = ""
	}
	f.refundSeq++
	r := &fakeRefund{
		ID:          fmt.Sprintf("re_b4b_%04d", f.refundSeq),
		ChargeID:    chargeID,
		AmountMinor: booked,
		Currency:    currency,
		Status:      status,
		Created:     time.Now().Unix(),
		Metadata:    metadataFromForm(vals),
	}
	if status == "succeeded" {
		s.AmountRefunded += booked
	}
	f.refundsByCharge[chargeID] = append(f.refundsByCharge[chargeID], r)
	f.refundCreates[key] = &fakeRefundCreate{body: body, refund: r}

	if f.dropNextRefundCreateResponse {
		f.dropNextRefundCreateResponse = false
		f.stripeError(w, http.StatusInternalServerError, "api_error", "",
			"the fake created the refund and lost the response")
		return
	}
	writeJSON(w, f.refundJSON(r))
}

func (f *fakeStripe) settlePendingRefund(refundID string) *fakeRefund {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, rs := range f.refundsByCharge {
		for _, r := range rs {
			if r.ID != refundID {
				continue
			}
			if r.Status != "succeeded" {
				r.Status = "succeeded"
				if s := f.sessionsByCharge[r.ChargeID]; s != nil {
					s.AmountRefunded += r.AmountMinor
				}
			}
			return r
		}
	}
	f.t.Fatalf("fake stripe: no refund %s to settle", refundID)
	return nil
}

func (f *fakeStripe) refundCreateCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.refundCreateCalls
}

func (f *fakeStripe) evictRefundIdempotencyKey(key string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.refundCreates[key]; !ok {
		f.t.Fatalf("fake stripe: no stored refund create under key %s to evict", key)
	}
	delete(f.refundCreates, key)
}

func (f *fakeStripe) setRefundCreateShape(
	omitCharge, livemode bool, amountMinor int64, currency string,
) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.refundCreateOmitsCharge = omitCharge
	f.refundCreateLivemode = livemode
	f.nextRefundCreateAmountMinor = amountMinor
	f.nextRefundCreateCurrency = currency
}

func metadataFromForm(vals url.Values) map[string]string {
	out := map[string]string{}
	for k := range vals {
		if strings.HasPrefix(k, "metadata[") && strings.HasSuffix(k, "]") {
			out[strings.TrimSuffix(strings.TrimPrefix(k, "metadata["), "]")] = vals.Get(k)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

type fakeRefundCreate struct {
	body   string
	refund *fakeRefund
}

func (f *fakeStripe) refundJSON(r *fakeRefund) map[string]any {
	out := map[string]any{
		"id": r.ID, "object": "refund", "amount": r.AmountMinor,
		"currency": strings.ToLower(r.Currency), "status": r.Status,
		"created": r.Created, "metadata": f.refundMetadata(r),
	}
	if f.refundCreateOmitsCharge {
		f.refundCreateOmitsCharge = false
		return out
	}
	if s := f.sessionsByCharge[r.ChargeID]; s != nil {
		out["charge"] = map[string]any{
			"id": r.ChargeID, "object": "charge", "created": r.Created, "livemode": f.refundCreateLivemode,
		}
		out["payment_intent"] = map[string]any{"id": s.PaymentIntentID, "object": "payment_intent"}
	}
	return out
}
