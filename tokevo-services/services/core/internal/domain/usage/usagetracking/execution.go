package usagetracking

import (
	"errors"
	"strings"

	"github.com/google/uuid"

	"tokevo/core/internal/domain/usage/tokenusage"
)

const SourceOTLP = "otlp"

var ErrClientTelemetryNotUsage = errors.New("client telemetry is not authoritative inference usage")

func isClientTelemetry(event UsageEvent) bool {
	return strings.EqualFold(strings.TrimSpace(event.Source), SourceOTLP)
}

func NewExecutionID() *uuid.UUID {
	id := uuid.New()
	return &id
}

func executionIDColumn(id *uuid.UUID) *string {
	if id == nil || *id == uuid.Nil {
		return nil
	}
	s := id.String()
	return &s
}

func hasExecutionID(event UsageEvent) bool {
	return event.ExecutionID != nil && *event.ExecutionID != uuid.Nil
}

var errNoRetry = errors.New("permanent: not retryable")

var errKeyConflict = errors.New("a token_usage row already exists for this key")

var duplicateKeyIndexNames = []string{
	"uq_token_usage_execution_id",
	"uq_token_usage_otlp_request_id",
	"uq_token_usage_proxy_request_id",
	"idx_token_usage_request_id",
}

var duplicateKeyColumns = []string{"execution_id", "request_id"}

func isDuplicateTokenUsageKey(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, tokenusage.ErrDuplicateKey) {
		return true
	}
	msg := strings.ToLower(err.Error())
	if !strings.Contains(msg, "duplicate key") {
		return false
	}
	for _, name := range duplicateKeyIndexNames {
		if strings.Contains(msg, name) {
			return true
		}
	}
	for _, col := range duplicateKeyColumns {
		if strings.Contains(msg, col) {
			return true
		}
	}
	return false
}
