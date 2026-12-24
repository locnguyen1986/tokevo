package deposits_test

import (
	"context"
	"strings"
	"testing"
)

func TestConcurrentOverlappingFeeWindowsCannotBothCommit(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	pool := h.pool(t)

	if _, err := pool.Exec(ctx,
		`UPDATE fee_schedules SET effective_to = '2026-01-01' WHERE fee_schedule_id = 'launch-usd-v1'`); err != nil {
		t.Fatalf("retire the seeded schedule: %v", err)
	}

	insert := `
INSERT INTO fee_schedules
  (fee_schedule_id, version, currency, effective_from, effective_to, percentage_rate,
   min_fee_minor, min_principal_minor, max_principal_minor, minor_unit_scale, rounding_mode)
VALUES ($1, $2, 'USD', $3, $4, 0.06, 80, 500, 2500000, 2, 'half_up')`

	first, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = first.Rollback(ctx) }()
	second, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = second.Rollback(ctx) }()

	if _, err := first.Exec(ctx, insert, "race-usd-a", 2, "2026-06-01", "2027-06-01"); err != nil {
		t.Fatalf("the first insert must succeed: %v", err)
	}

	verdict := make(chan error, 1)
	go func() {
		_, e := second.Exec(ctx, insert, "race-usd-b", 3, "2027-01-01", "2028-01-01")
		verdict <- e
	}()

	if err := first.Commit(ctx); err != nil {
		t.Fatalf("commit the first: %v", err)
	}
	serr := <-verdict
	if serr == nil {
		t.Fatal("both concurrent inserts were accepted; the overlap rule is not enforced by the data")
	}
	if !strings.Contains(strings.ToLower(serr.Error()), "fee_schedules_no_overlap") {
		t.Errorf("the refusal should name the exclusion constraint, got: %v", serr)
	}

	var n int
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM fee_schedules WHERE fee_schedule_id IN ('race-usd-a','race-usd-b')`).
		Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Errorf("%d of the two racing schedules committed, want exactly 1", n)
	}
}

func TestAbuttingFeeWindowsAreStillAllowed(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	pool := h.pool(t)

	if _, err := pool.Exec(ctx,
		`UPDATE fee_schedules SET effective_to = '2027-01-01' WHERE fee_schedule_id = 'launch-usd-v1'`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
INSERT INTO fee_schedules
  (fee_schedule_id, version, currency, effective_from, percentage_rate,
   min_fee_minor, min_principal_minor, max_principal_minor, minor_unit_scale, rounding_mode)
VALUES ('abut-usd-v2', 2, 'USD', '2027-01-01', 0.06, 80, 500, 2500000, 2, 'half_up')`); err != nil {
		t.Fatalf("an abutting successor must be permitted: %v", err)
	}
	if _, err := pool.Exec(ctx, `
INSERT INTO fee_schedules
  (fee_schedule_id, version, currency, effective_from, effective_to, percentage_rate,
   min_fee_minor, min_principal_minor, max_principal_minor, minor_unit_scale, rounding_mode)
VALUES ('gap-eur-v1', 1, 'EUR', '2030-01-01', '2031-01-01', 0.05, 100, 500, 1000000, 2, 'ceil')`); err != nil {
		t.Fatalf("a gapped window in another currency must be permitted: %v", err)
	}
}
