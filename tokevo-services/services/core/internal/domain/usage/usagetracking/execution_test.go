package usagetracking

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"github.com/shopspring/decimal"

	"tokevo/core/internal/domain/usage/tokenusage"
)

func TestNewExecutionIDMintsDistinctUUIDs(t *testing.T) {
	const n = 128
	seen := map[uuid.UUID]bool{}
	for i := 0; i < n; i++ {
		got := NewExecutionID()
		if got == nil {
			t.Fatal("NewExecutionID returned nil")
		}
		if *got == uuid.Nil {
			t.Fatal("NewExecutionID produced the nil UUID")
		}
		if seen[*got] {
			t.Fatalf("NewExecutionID repeated %s; execution ids must be unique per execution", got)
		}
		seen[*got] = true
	}
}

func TestExecutionIDColumnIsCanonicalText(t *testing.T) {
	if got := executionIDColumn(nil); got != nil {
		t.Fatalf("nil id must stay NULL, got %q", *got)
	}

	parsed := uuid.MustParse("3F2504E0-4F89-41D3-9A0C-0305E82C3301")
	got := executionIDColumn(&parsed)
	if got == nil {
		t.Fatal("expected a value")
	}
	if *got != "3f2504e0-4f89-41d3-9a0c-0305e82c3301" {
		t.Fatalf("expected canonical lower-case text, got %q", *got)
	}
}

func TestExecutionIDColumnTreatsNilUUIDAsAbsent(t *testing.T) {
	zero := uuid.Nil
	if got := executionIDColumn(&zero); got != nil {
		t.Fatalf("uuid.Nil must be written as NULL, not %q", *got)
	}
	if hasExecutionID(UsageEvent{ExecutionID: &zero}) {
		t.Fatal("hasExecutionID must treat uuid.Nil as absent so it is still reported")
	}
	if !hasExecutionID(UsageEvent{ExecutionID: NewExecutionID()}) {
		t.Fatal("a freshly minted id must count as present")
	}
}

func TestRecordRepairsTheNilUUID(t *testing.T) {
	tokenRepo := &recordingTokenRepo{}
	svc := NewService(tokenusage.NewService(tokenRepo), nil, nil, zerolog.Nop())

	zero := uuid.Nil
	if err := svc.Record(context.Background(), UsageEvent{
		UserID:           42,
		ExecutionID:      &zero,
		Model:            "gpt-5",
		Provider:         "tokevo",
		Source:           "proxy",
		InputTokens:      10,
		RecordTokenUsage: true,
	}); err != nil {
		t.Fatalf("record: %v", err)
	}
	got := tokenRepo.created[0].ExecutionID
	if got == nil {
		t.Fatal("expected a synthesized id, got NULL (which has no uniqueness guard)")
	}
	if *got == uuid.Nil.String() {
		t.Fatal("the all-zeros uuid was written; it collides across requests")
	}
}

func TestPoolServerUsageCannotBeDuplicatedByOTLP(t *testing.T) {
	repo := &recordingTokenRepo{}
	finalizer := &recordingFinalizer{}
	svc := NewService(tokenusage.NewService(repo), finalizer, nil, zerolog.Nop())
	group := "server-reservation"
	event := UsageEvent{UserID: 42, ExecutionID: NewExecutionID(), Model: "claude-sonnet", Provider: "anthropic",
		Source: "proxy", CredentialSource: "pool", InputTokens: 10, OutputTokens: 2,
		RecordTokenUsage: true, UsageLimitReservationGroupID: &group}
	if err := svc.Record(context.Background(), event); err != nil {
		t.Fatal(err)
	}
	if len(repo.created) != 1 || finalizer.calls != 1 {
		t.Fatal("server inference was not recorded/finalized once")
	}
	for _, source := range []string{SourceOTLP, " OTLP "} {
		event.Source = source
		if err := svc.Record(context.Background(), event); !errors.Is(err, ErrClientTelemetryNotUsage) {
			t.Fatalf("accepted OTLP: %v", err)
		}
		if svc.Submit(event) {
			t.Fatal("accepted OTLP into the usage journal/writer")
		}
	}
	journal := &reviewJournal{}
	svc.ConfigureJournal(journal)
	if svc.Submit(event) || len(journal.entries) != 0 {
		t.Fatal("client report entered the durable usage journal")
	}
	if err := svc.Record(context.Background(), event); !errors.Is(err, ErrClientTelemetryNotUsage) || len(journal.entries) != 0 {
		t.Fatal("Record admitted client telemetry with a journal configured")
	}
	if len(repo.created) != 1 || finalizer.calls != 1 {
		t.Fatal("client report duplicated server metering or quota finalization")
	}
}

func TestRecordWritesExecutionIDToTokenUsage(t *testing.T) {
	tokenRepo := &recordingTokenRepo{}
	svc := NewService(tokenusage.NewService(tokenRepo), nil, nil, zerolog.Nop())

	execID := NewExecutionID()
	err := svc.Record(context.Background(), UsageEvent{
		UserID:           42,
		ExecutionID:      execID,
		Model:            "gpt-5",
		Provider:         "tokevo",
		InputTokens:      10,
		RecordTokenUsage: true,
		CostUSD:          decimal.NewFromFloat(0.01),
		HasExplicitCost:  true,
	})
	if err != nil {
		t.Fatalf("record: %v", err)
	}
	if len(tokenRepo.created) != 1 {
		t.Fatalf("expected 1 row, got %d", len(tokenRepo.created))
	}
	got := tokenRepo.created[0].ExecutionID
	if got == nil {
		t.Fatal("token_usage row carries no execution_id; buildTokenUsage dropped it")
	}
	if *got != execID.String() {
		t.Fatalf("expected execution_id %q, got %q", execID.String(), *got)
	}
}

func TestRecordSynthesizesAMissingExecutionID(t *testing.T) {
	tokenRepo := &recordingTokenRepo{}
	svc := NewService(tokenusage.NewService(tokenRepo), nil, nil, zerolog.Nop())

	err := svc.Record(context.Background(), UsageEvent{
		UserID:           42,
		Model:            "gpt-5",
		Provider:         "tokevo",
		Source:           "proxy",
		InputTokens:      10,
		RecordTokenUsage: true,
	})
	if err != nil {
		t.Fatalf("record must not fail on a missing execution id: %v", err)
	}
	if len(tokenRepo.created) != 1 {
		t.Fatalf("expected the row to still be recorded, got %d", len(tokenRepo.created))
	}
	got := tokenRepo.created[0].ExecutionID
	if got == nil {
		t.Fatal("a NULL execution_id leaves the row with no uniqueness guard at all; " +
			"one must have been synthesized")
	}
	if _, err := uuid.Parse(*got); err != nil {
		t.Fatalf("synthesized id %q is not a uuid: %v", *got, err)
	}
}

func TestRecordReusesTheSyntheticIDAcrossRetries(t *testing.T) {
	repo := &idWitnessRepo{failures: 2}
	svc := NewService(tokenusage.NewService(repo), nil, nil, zerolog.Nop())

	if err := svc.Record(context.Background(), UsageEvent{
		UserID:           42,
		Model:            "gpt-5",
		Provider:         "tokevo",
		Source:           "proxy",
		InputTokens:      10,
		RecordTokenUsage: true,
	}); err != nil {
		t.Fatalf("record: %v", err)
	}

	if len(repo.seen) != 3 {
		t.Fatalf("expected 3 insert attempts, got %d", len(repo.seen))
	}
	first := repo.seen[0]
	if first == "" {
		t.Fatal("the first attempt carried no execution_id")
	}
	for i, got := range repo.seen {
		if got != first {
			t.Fatalf("attempt %d used execution_id %q but attempt 0 used %q; a per-attempt "+
				"mint defeats uq_token_usage_execution_id exactly as NULL would", i, got, first)
		}
	}
}

type idWitnessRepo struct {
	recordingTokenRepo
	failures int
	seen     []string
}

func (r *idWitnessRepo) CreateBatchWithRollups(ctx context.Context, usages []*tokenusage.TokenUsage) (int64, error) {
	for _, u := range usages {
		if err := r.Create(ctx, u); err != nil {
			return 0, err
		}
	}
	return int64(len(usages)), nil
}

func (r *idWitnessRepo) Create(ctx context.Context, usage *tokenusage.TokenUsage) error {
	id := ""
	if usage.ExecutionID != nil {
		id = *usage.ExecutionID
	}
	r.seen = append(r.seen, id)
	if len(r.seen) <= r.failures {
		return errors.New("transient db error")
	}
	return r.recordingTokenRepo.Create(ctx, usage)
}

func TestIsDuplicateTokenUsageKey(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"execution_id index by name", errors.New(
			`ERROR: duplicate key value violates unique constraint "uq_token_usage_execution_id"`), true},
		{"upper-case driver text", errors.New(
			`Duplicate key value violates unique constraint "UQ_TOKEN_USAGE_EXECUTION_ID"`), true},
		{"otlp request_id index", errors.New(
			`duplicate key value violates unique constraint "uq_token_usage_otlp_request_id"`), true},
		{"proxy request_id index", errors.New(
			`duplicate key value violates unique constraint "uq_token_usage_proxy_request_id"`), true},
		{"pre-000079 global index", errors.New(
			`duplicate key value violates unique constraint "idx_token_usage_request_id"`), true},
		{"unnamed constraint but a known column", errors.New(
			"duplicate key value: execution_id already present"), true},
		{"an INSERT echoed in an unrelated error", errors.New(
			`syntax error at or near ")" in INSERT INTO token_usage (execution_id, request_id)`), false},
		{"a duplicate-key violation on some other index", errors.New(
			`duplicate key value violates unique constraint "uq_something_else"`), false},
		{"an unrelated failure", errors.New("connection reset by peer"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := isDuplicateTokenUsageKey(tc.err); got != tc.want {
				t.Fatalf("isDuplicateTokenUsageKey = %v, want %v", got, tc.want)
			}
		})
	}
}

type duplicateKeyRepo struct {
	recordingTokenRepo
	attempts int
	index    string
}

func (r *duplicateKeyRepo) CreateBatchWithRollups(ctx context.Context, usages []*tokenusage.TokenUsage) (int64, error) {
	for _, u := range usages {
		if err := r.Create(ctx, u); err != nil {
			return 0, err
		}
	}
	return int64(len(usages)), nil
}

func (r *duplicateKeyRepo) Create(context.Context, *tokenusage.TokenUsage) error {
	r.attempts++
	idx := r.index
	if idx == "" {
		idx = "uq_token_usage_execution_id"
	}
	return fmt.Errorf(
		`ERROR: duplicate key value violates unique constraint %q`, idx)
}

func TestRecordReportsADuplicateWithoutGuessingOwnership(t *testing.T) {
	for _, idx := range []string{
		"uq_token_usage_execution_id",
		"uq_token_usage_proxy_request_id",
	} {
		t.Run(idx, func(t *testing.T) {
			repo := &duplicateKeyRepo{index: idx}
			finalizer := &recordingFinalizer{}
			svc := NewService(tokenusage.NewService(repo), finalizer, nil, zerolog.Nop())

			group := "grp_1"
			err := svc.Record(context.Background(), UsageEvent{
				UserID:                       42,
				ExecutionID:                  NewExecutionID(),
				Model:                        "gpt-5",
				Provider:                     "tokevo",
				InputTokens:                  10,
				RecordTokenUsage:             true,
				UsageLimitReservationGroupID: &group,
			})
			if err == nil {
				t.Fatal("a refused duplicate must be reported, not silently called success")
			}
			if !errors.Is(err, errKeyConflict) {
				t.Errorf("expected errKeyConflict so the lost-row alert stays meaningful, got: %v", err)
			}
			if !errors.Is(err, errNoRetry) {
				t.Errorf("expected errNoRetry: retrying a taken key cannot change the answer")
			}
			if repo.attempts != 1 {
				t.Errorf("expected the loop to abandon after 1 attempt, got %d", repo.attempts)
			}
			if finalizer.calls != 0 {
				t.Errorf("expected no finalize from Record on a failed write, got %d", finalizer.calls)
			}
		})
	}
}

func TestWithRetryAbandonsANoRetryError(t *testing.T) {
	svc := NewService(nil, nil, nil, zerolog.Nop())

	calls := 0
	err := svc.withRetry(context.Background(), "test", func() error {
		calls++
		return fmt.Errorf("wrapped: %w", errNoRetry)
	})
	if err == nil {
		t.Fatal("expected the sentinel error to be returned")
	}
	if calls != 1 {
		t.Fatalf("expected exactly 1 attempt for a non-retryable error, got %d", calls)
	}

	calls = 0
	err = svc.withRetry(context.Background(), "test", func() error {
		calls++
		return errors.New("transient")
	})
	if err == nil {
		t.Fatal("expected the transient error to be returned after retries")
	}
	if want := len(recordRetryBackoff) + 1; calls != want {
		t.Fatalf("expected %d attempts for a retryable error, got %d", want, calls)
	}
}
