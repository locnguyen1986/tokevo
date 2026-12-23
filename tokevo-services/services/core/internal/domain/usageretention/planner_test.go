package usageretention

import (
	"testing"
	"time"
)

func TestUpcomingMonths(t *testing.T) {
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	months := UpcomingMonths(now, 1)
	if len(months) != 2 {
		t.Fatalf("len = %d", len(months))
	}
	if !months[0].Equal(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)) || !months[1].Equal(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("months = %v", months)
	}
	if got := len(UpcomingMonths(now, -3)); got != 1 {
		t.Fatalf("negative ahead: len = %d", got)
	}
}
