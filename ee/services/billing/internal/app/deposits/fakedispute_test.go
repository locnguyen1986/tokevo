package deposits_test

import (
	"net/http"
	"strings"
	"time"

	"tokevo/billing/internal/domain/billing"
)

type fakeDispute struct {
	ID            string
	ChargeID      string
	IntentID      string
	Status        string
	Reason        string
	AmountMinor   int64
	Currency      string
	Livemode      bool
	Created       int64
	EvidenceDueBy int64
	Metadata      map[string]string
}

type fakeRefund struct {
	ID          string
	ChargeID    string
	AmountMinor int64
	Currency    string
	Status      string
	Created     int64
	Metadata    map[string]string
}

func (f *fakeStripe) openDispute(sessionID, disputeID, status string, amountMinor int64) *fakeDispute {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := f.sessionsByID[sessionID]
	if s == nil {
		f.t.Fatalf("fake stripe: no session %s", sessionID)
	}
	if s.ChargeID == "" {
		f.t.Fatalf("fake stripe: session %s has no charge to dispute", sessionID)
	}
	s.Disputed = true
	d := &fakeDispute{
		ID:            disputeID,
		ChargeID:      s.ChargeID,
		IntentID:      s.PaymentIntentID,
		Status:        status,
		Reason:        "fraudulent",
		AmountMinor:   amountMinor,
		Currency:      strings.ToUpper(s.Currency),
		Livemode:      s.Livemode,
		Created:       time.Now().Unix(),
		EvidenceDueBy: time.Now().Add(14 * 24 * time.Hour).Unix(),
	}
	f.disputes[disputeID] = d
	f.disputesByCharge[s.ChargeID] = append(f.disputesByCharge[s.ChargeID], disputeID)
	return d
}

func (f *fakeStripe) plantForeignDispute(disputeID, chargeID string, amountMinor int64, metadata map[string]string) *fakeDispute {
	f.mu.Lock()
	defer f.mu.Unlock()
	d := &fakeDispute{
		ID:          disputeID,
		ChargeID:    chargeID,
		Status:      "needs_response",
		Reason:      "fraudulent",
		AmountMinor: amountMinor,
		Currency:    "USD",
		Created:     time.Now().Unix(),
		Metadata:    metadata,
	}
	f.disputes[disputeID] = d
	f.disputesByCharge[chargeID] = append(f.disputesByCharge[chargeID], disputeID)
	return d
}

func (f *fakeStripe) setDisputeStatus(disputeID, status string) *fakeDispute {
	f.mu.Lock()
	defer f.mu.Unlock()
	d := f.disputes[disputeID]
	if d == nil {
		f.t.Fatalf("fake stripe: no dispute %s", disputeID)
	}
	d.Status = status
	if status == "won" {
		if s := f.sessionsByCharge[d.ChargeID]; s != nil {
			s.Disputed = false
		}
	}
	return d
}

func (f *fakeStripe) refundCharge(sessionID, refundID string, amountMinor int64, status string) *fakeRefund {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := f.sessionsByID[sessionID]
	if s == nil || s.ChargeID == "" {
		f.t.Fatalf("fake stripe: session %s has no charge to refund", sessionID)
	}
	if status == "succeeded" {
		s.AmountRefunded += amountMinor
	}
	r := &fakeRefund{
		ID: refundID, ChargeID: s.ChargeID, AmountMinor: amountMinor,
		Currency: strings.ToUpper(s.Currency), Status: status, Created: time.Now().Unix(),
	}
	f.refundsByCharge[s.ChargeID] = append(f.refundsByCharge[s.ChargeID], r)
	return r
}

func (f *fakeStripe) dropRefundsOnCharge(chargeID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.refundsByCharge[chargeID] {
		if r.Status == "succeeded" {
			if s := f.sessionsByCharge[chargeID]; s != nil {
				s.AmountRefunded -= r.AmountMinor
			}
		}
	}
	delete(f.refundsByCharge, chargeID)
}

func (f *fakeStripe) plantTaggedRefund(
	sessionID, refundID, orderID string, amountMinor int64, status string,
) *fakeRefund {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := f.sessionsByID[sessionID]
	if s == nil || s.ChargeID == "" {
		f.t.Fatalf("fake stripe: session %s has no charge to refund", sessionID)
	}
	if status == "succeeded" {
		s.AmountRefunded += amountMinor
	}
	r := &fakeRefund{
		ID: refundID, ChargeID: s.ChargeID, AmountMinor: amountMinor,
		Currency: strings.ToUpper(s.Currency), Status: status, Created: time.Now().Unix(),
		Metadata: map[string]string{billing.RefundOrderMetadataKey: orderID},
	}
	f.refundsByCharge[s.ChargeID] = append(f.refundsByCharge[s.ChargeID], r)
	return r
}

func (f *fakeStripe) failRefundEnumeration(v bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failRefundList = v
}

func (f *fakeStripe) plantOrphanRefund(refundID, chargeID string, amountMinor int64) *fakeRefund {
	f.mu.Lock()
	defer f.mu.Unlock()
	r := &fakeRefund{
		ID: refundID, ChargeID: chargeID, AmountMinor: amountMinor,
		Currency: "USD", Status: "succeeded", Created: time.Now().Unix(),
	}
	f.refundsByCharge[chargeID] = append(f.refundsByCharge[chargeID], r)
	return r
}

func (f *fakeStripe) failRefundEnumerationAfter(pages int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failRefundListAfter = pages
	f.refundLists = 0
}

func (f *fakeStripe) refundPagesServed() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.refundLists
}

func (f *fakeStripe) hideRefundCharge(v bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.refundHidesCharge = v
}

func (f *fakeStripe) hideRefundMetadata(v bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.refundHidesMetadata = v
}

func (f *fakeStripe) refundMetadata(r *fakeRefund) map[string]string {
	if f.refundHidesMetadata || len(r.Metadata) == 0 {
		return map[string]string{}
	}
	out := make(map[string]string, len(r.Metadata))
	for k, v := range r.Metadata {
		out[k] = v
	}
	return out
}

func (f *fakeStripe) refundObjectsOnCharge(chargeID string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.refundsByCharge[chargeID])
}

func (f *fakeStripe) failPendingRefund(refundID string) *fakeRefund {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, rs := range f.refundsByCharge {
		for _, r := range rs {
			if r.ID == refundID {
				r.Status = "failed"
				return r
			}
		}
	}
	f.t.Fatalf("fake stripe: no refund %s to fail", refundID)
	return nil
}

func (f *fakeStripe) failDisputeReads(v bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failDisputeRead = v
}

func (f *fakeStripe) readDispute(w http.ResponseWriter, id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.disputeReads++
	if f.failDisputeRead {
		f.stripeError(w, http.StatusInternalServerError, "api_error", "",
			"the fake was asked to fail dispute reads")
		return
	}
	d := f.disputes[id]
	if d == nil {
		f.stripeError(w, http.StatusNotFound, "invalid_request_error", "resource_missing",
			"no such dispute: "+id)
		return
	}
	writeJSON(w, f.disputeJSON(d))
}

func (f *fakeStripe) listDisputes(w http.ResponseWriter, chargeID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.disputeLists++
	data := []any{}
	for _, id := range f.disputesByCharge[chargeID] {
		if d := f.disputes[id]; d != nil {
			data = append(data, f.disputeJSON(d))
		}
	}
	writeJSON(w, map[string]any{
		"object": "list", "url": "/v1/disputes", "has_more": false, "data": data,
	})
}

func (f *fakeStripe) listRefunds(w http.ResponseWriter, chargeID, startingAfter string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.refundLists++
	if f.failRefundList ||
		(f.failRefundListAfter > 0 && f.refundLists > f.failRefundListAfter) {
		f.stripeError(w, http.StatusInternalServerError, "api_error", "",
			"the fake was asked to fail refund enumeration")
		return
	}
	all := f.refundsByCharge[chargeID]
	from := 0
	if startingAfter != "" {
		for i, r := range all {
			if r.ID == startingAfter {
				from = i + 1
				break
			}
		}
	}
	data := []any{}
	if from < len(all) {
		r := all[from]
		data = append(data, map[string]any{
			"id": r.ID, "object": "refund", "amount": r.AmountMinor,
			"currency": strings.ToLower(r.Currency), "status": r.Status,
			"created": r.Created, "charge": r.ChargeID,
			"metadata": f.refundMetadata(r),
		})
	}
	writeJSON(w, map[string]any{
		"object": "list", "url": "/v1/refunds", "has_more": from+1 < len(all), "data": data,
	})
}

func (f *fakeStripe) readRefund(w http.ResponseWriter, id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.refundReads++
	if f.failRefundRead {
		f.stripeError(w, http.StatusInternalServerError, "api_error", "",
			"the fake was asked to fail refund reads")
		return
	}
	for _, list := range f.refundsByCharge {
		for _, r := range list {
			if r.ID != id {
				continue
			}
			out := map[string]any{
				"id": r.ID, "object": "refund", "amount": r.AmountMinor,
				"currency": strings.ToLower(r.Currency), "status": r.Status,
				"created": r.Created, "metadata": f.refundMetadata(r),
			}
			if s := f.sessionsByCharge[r.ChargeID]; s != nil && !f.refundHidesCharge {
				out["charge"] = f.chargeJSON(s, nil)
				out["payment_intent"] = s.PaymentIntentID
			} else if s != nil {
				out["payment_intent"] = s.PaymentIntentID
			}
			writeJSON(w, out)
			return
		}
	}
	f.stripeError(w, http.StatusNotFound, "invalid_request_error", "resource_missing",
		"no such refund: "+id)
}

func (f *fakeStripe) readCharge(w http.ResponseWriter, id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.chargeReads++
	s := f.sessionsByCharge[id]
	if s == nil {
		f.stripeError(w, http.StatusNotFound, "invalid_request_error", "resource_missing",
			"no such charge: "+id)
		return
	}
	writeJSON(w, f.chargeJSON(s, nil))
}

func (f *fakeStripe) disputeJSON(d *fakeDispute) map[string]any {
	out := map[string]any{
		"id":       d.ID,
		"object":   "dispute",
		"status":   d.Status,
		"reason":   d.Reason,
		"amount":   d.AmountMinor,
		"currency": strings.ToLower(d.Currency),
		"livemode": d.Livemode,
		"created":  d.Created,
		"evidence_details": map[string]any{
			"due_by": d.EvidenceDueBy, "has_evidence": false, "past_due": false,
		},
	}
	if d.IntentID != "" {
		out["payment_intent"] = d.IntentID
	}
	if s := f.sessionsByCharge[d.ChargeID]; s != nil {
		out["charge"] = f.chargeJSON(s, d.Metadata)
	} else {
		if len(d.Metadata) == 0 {
			out["charge"] = d.ChargeID
		} else {
			out["charge"] = map[string]any{
				"id": d.ChargeID, "object": "charge", "created": d.Created, "metadata": d.Metadata,
				"amount": d.AmountMinor, "currency": strings.ToLower(d.Currency),
			}
		}
	}
	return out
}

func (f *fakeStripe) chargeJSON(s *fakeSession, metaOverride map[string]string) map[string]any {
	meta := s.Metadata
	if metaOverride != nil {
		meta = metaOverride
	}
	refunds := f.refundsByCharge[s.ChargeID]
	embedded := []any{}
	if len(refunds) > 0 {
		r := refunds[0]
		embedded = append(embedded, map[string]any{
			"id": r.ID, "object": "refund", "amount": r.AmountMinor,
			"currency": strings.ToLower(r.Currency), "status": r.Status,
			"created": r.Created, "charge": r.ChargeID,
			"metadata": f.refundMetadata(r),
		})
	}
	out := map[string]any{
		"id":              s.ChargeID,
		"object":          "charge",
		"amount":          s.AmountTotal,
		"amount_refunded": s.AmountRefunded,
		"refunded":        s.AmountRefunded >= s.AmountTotal && s.AmountTotal > 0,
		"disputed":        s.Disputed,
		"currency":        strings.ToLower(s.Currency),
		"livemode":        s.Livemode,
		"metadata":        meta,
		"payment_intent":  s.PaymentIntentID,
		"refunds": map[string]any{
			"object": "list", "url": "/v1/charges/" + s.ChargeID + "/refunds",
			"has_more": len(refunds) > 1, "data": embedded,
		},
	}
	if s.CustomerID != "" {
		out["customer"] = s.CustomerID
	}
	if s.BalanceTxnID != "" {
		out["balance_transaction"] = s.BalanceTxnID
	}
	return out
}

func disputeEvent(eventID, eventType string, d *fakeDispute) []byte {
	obj := map[string]any{
		"id":       d.ID,
		"object":   "dispute",
		"status":   d.Status,
		"reason":   d.Reason,
		"amount":   d.AmountMinor,
		"currency": strings.ToLower(d.Currency),
		"livemode": d.Livemode,
		"created":  d.Created,
		"charge":   d.ChargeID,
	}
	if d.IntentID != "" {
		obj["payment_intent"] = d.IntentID
	}
	return eventEnvelope(eventID, eventType, d.Livemode, obj)
}

func chargeRefundedEvent(eventID string, s *fakeSession, livemode bool, metadata map[string]string) []byte {
	meta := s.Metadata
	if metadata != nil {
		meta = metadata
	}
	return eventEnvelope(eventID, "charge.refunded", livemode, map[string]any{
		"id":              s.ChargeID,
		"object":          "charge",
		"amount":          s.AmountTotal,
		"amount_refunded": s.AmountRefunded,
		"refunded":        s.AmountRefunded >= s.AmountTotal,
		"disputed":        s.Disputed,
		"currency":        strings.ToLower(s.Currency),
		"livemode":        livemode,
		"metadata":        meta,
		"payment_intent":  s.PaymentIntentID,
	})
}

func chargeRefundUpdatedEvent(eventID string, r *fakeRefund) []byte {
	return eventEnvelope(eventID, "charge.refund.updated", false, map[string]any{
		"id":       r.ID,
		"object":   "refund",
		"amount":   r.AmountMinor,
		"currency": strings.ToLower(r.Currency),
		"status":   r.Status,
		"charge":   r.ChargeID,
		"created":  r.Created,
	})
}

func refundUpdatedEventWithoutCharge(eventID string, r *fakeRefund, intentID string) []byte {
	obj := map[string]any{
		"id":       r.ID,
		"object":   "refund",
		"amount":   r.AmountMinor,
		"currency": strings.ToLower(r.Currency),
		"status":   r.Status,
		"created":  r.Created,
	}
	if intentID != "" {
		obj["payment_intent"] = intentID
	}
	return eventEnvelope(eventID, "charge.refund.updated", false, obj)
}
