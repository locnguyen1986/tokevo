package websearch

import (
	"errors"
	"fmt"
)

type ErrorKind string

const (
	KindInvalidRequest     ErrorKind = "invalid_request"
	KindRateLimited        ErrorKind = "rate_limited"
	KindFetchFailed        ErrorKind = "fetch_failed"
	KindUpstream           ErrorKind = "upstream_error"
	KindBillingUnavailable ErrorKind = "billing_unavailable"
)

type Error struct {
	Kind    ErrorKind
	Message string
	Status  int
}

func (e *Error) Error() string {
	if e.Status > 0 {
		return fmt.Sprintf("%s (provider status %d): %s", e.Kind, e.Status, e.Message)
	}
	return fmt.Sprintf("%s: %s", e.Kind, e.Message)
}

func Errorf(kind ErrorKind, status int, format string, args ...any) *Error {
	return &Error{Kind: kind, Status: status, Message: fmt.Sprintf(format, args...)}
}

func AsError(err error) *Error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	return &Error{Kind: KindUpstream, Message: "the provider could not be reached"}
}

var (
	ErrUnavailable = errors.New("no web search provider is configured for this call")
)

type ProviderError struct {
	Message string
}

func (e *ProviderError) Error() string { return e.Message }
