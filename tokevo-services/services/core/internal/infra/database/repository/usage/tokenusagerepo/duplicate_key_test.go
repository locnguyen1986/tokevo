package tokenusagerepo

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/lib/pq"

	"tokevo/core/internal/domain/usage/tokenusage"
)

func TestAsDuplicateKey_OnlyMapsTokenUsageIndexes(t *testing.T) {
	for _, tc := range []struct {
		name       string
		constraint string
		wantMapped bool
	}{
		{"execution id index", "uq_token_usage_execution_id", true},
		{"otlp request id index", "uq_token_usage_otlp_request_id", true},
		{"proxy request id index", "uq_token_usage_proxy_request_id", true},
		{"pre-000059 global index", "idx_token_usage_request_id", true},
		{"a rollup table constraint", "token_usage_5min_pkey", false},
		{"an unnamed constraint", "", false},
		{"something entirely unrelated", "users_email_key", false},
	} {
		t.Run("pgx/"+tc.name, func(t *testing.T) {
			in := &pgconn.PgError{Code: uniqueViolation, ConstraintName: tc.constraint}
			got := asDuplicateKey(in)
			if mapped := errors.Is(got, tokenusage.ErrDuplicateKey); mapped != tc.wantMapped {
				t.Fatalf("mapped = %v, want %v (constraint %q)", mapped, tc.wantMapped, tc.constraint)
			}
			if !errors.Is(got, error(in)) {
				t.Error("the driver error was dropped from the chain")
			}
		})

		t.Run("lib-pq/"+tc.name, func(t *testing.T) {
			in := &pq.Error{Code: uniqueViolation, Constraint: tc.constraint}
			got := asDuplicateKey(in)
			if mapped := errors.Is(got, tokenusage.ErrDuplicateKey); mapped != tc.wantMapped {
				t.Fatalf("mapped = %v, want %v (constraint %q)", mapped, tc.wantMapped, tc.constraint)
			}
		})
	}
}

func TestAsDuplicateKey_IgnoresOtherSQLSTATEs(t *testing.T) {
	for _, code := range []string{"23503", "23502", "40001"} {
		in := &pgconn.PgError{Code: code, ConstraintName: "uq_token_usage_execution_id"}
		if errors.Is(asDuplicateKey(in), tokenusage.ErrDuplicateKey) {
			t.Errorf("SQLSTATE %s must not be read as a duplicate key", code)
		}
	}
}

func TestAsDuplicateKey_PassesThroughNilAndPlainErrors(t *testing.T) {
	if asDuplicateKey(nil) != nil {
		t.Error("nil must stay nil")
	}
	plain := errors.New("connection reset by peer")
	if got := asDuplicateKey(plain); !errors.Is(got, plain) {
		t.Error("a plain error must pass through unchanged")
	}
}
