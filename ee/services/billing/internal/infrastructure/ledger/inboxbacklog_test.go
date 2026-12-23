package ledger

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"tokevo/billing/internal/domain/billing"
)

func TestTruncateErrorKeepsValidUTF8(t *testing.T) {
	for pad := 0; pad < 4; pad++ {
		in := strings.Repeat("x", pad) + strings.Repeat("支", 1000)
		if out := truncateError(in); !utf8.ValidString(out) || len(out) > 2100 {
			t.Errorf("pad %d: truncated to %d bytes, valid = %v", pad, len(out), utf8.ValidString(out))
		}
	}
}

func TestInboxBacklogCountsPastAPage(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	insert := func(id string, at time.Time) {
		t.Helper()
		if _, err := h.store.InsertInboxEvent(ctx, billing.PaymentEvent{ProviderEventID: id, Provider: "stripe",
			EventType: "x", Payload: []byte(`{}`), ReceivedAt: at}); err != nil {
			t.Fatal(err)
		}
	}
	if n, oldest, err := h.store.InboxBacklog(ctx, fixedNow); err != nil || n != 0 || !oldest.IsZero() {
		t.Fatalf("empty inbox = %d, %v, %v", n, oldest, err)
	}
	const rows = 510
	for i := 0; i < rows; i++ {
		insert(fmt.Sprintf("evt_%04d", i), fixedNow.Add(-time.Duration(i)*time.Second))
	}
	insert("evt_young", fixedNow.Add(time.Second))
	n, oldest, err := h.store.InboxBacklog(ctx, fixedNow)
	if err != nil || n != rows || !oldest.Equal(fixedNow.Add(-(rows-1)*time.Second)) {
		t.Fatalf("backlog = %d since %v (%v), want %d", n, oldest, err, rows)
	}
	// The listing serves the page it was asked for, up to its bound.
	for limit, want := range map[int]int{0: 100, 505: 505, 5000: rows + 1} {
		got, err := h.store.ListInboxEvents(ctx, billing.InboxQuery{Now: fixedNow, Limit: limit})
		if err != nil || len(got) != want {
			t.Errorf("limit %d listed %d events (%v), want %d", limit, len(got), err, want)
		}
	}
}
