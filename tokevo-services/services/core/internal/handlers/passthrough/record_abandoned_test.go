package passthrough

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"tokevo/core/internal/infra/inference"
)

// abandoningForwarder answers like an upstream 529 that its caller asked to
// have handed back: nothing written, an AbandonedError.
type abandoningForwarder struct{}

func (abandoningForwarder) ForwardPassthrough(_ context.Context, _ http.ResponseWriter, req inference.PassthroughRequest) (int, *inference.PassthroughUsage, error) {
	if req.AbandonOnRejection != nil && req.AbandonOnRejection(529) {
		return 0, nil, &inference.AbandonedError{Status: 529, ErrorBody: `{"type":"error","error":{"type":"overloaded_error"}}`}
	}
	return 529, &inference.PassthroughUsage{}, nil
}

// ADR-0005 VM-6: a virtual model's abandoned attempt is recorded as the failed
// request it was, so its settlement releases the hold; BYOK's (RecordAbandoned
// unset) records nothing, as before.
func TestForward_RecordsAnAbandonedAttemptOnlyWhenAsked(t *testing.T) {
	for _, recordIt := range []bool{true, false} {
		var recorded []int
		var errorClass string
		record := func(status int, usage *inference.PassthroughUsage, _ UsageIdentity) bool {
			recorded = append(recorded, status)
			if usage != nil {
				errorClass = usage.ErrorClass
			}
			return false
		}
		c, rec := newCtx(`{"model":"m","messages":[]}`, true)
		_, err := Forward(context.Background(), c, abandoningForwarder{}, passthroughProvider(true), "/messages", record,
			Admission{AbandonOnRejection: func(int) bool { return true }, RecordAbandoned: recordIt})
		var abandoned *AbandonedError
		if !errors.As(err, &abandoned) || abandoned.Status != 529 {
			t.Fatalf("record=%v: want the 529 handed back, got %v", recordIt, err)
		}
		if rec.Body.Len() != 0 {
			t.Fatalf("record=%v: nothing may reach the client: %q", recordIt, rec.Body.String())
		}
		if recordIt && (len(recorded) != 1 || recorded[0] != 529 || errorClass != "fallback") {
			t.Fatalf("want one failure row for 529, got %v class=%q", recorded, errorClass)
		}
		if !recordIt && len(recorded) != 0 {
			t.Fatalf("BYOK's abandoned attempt must record nothing: %v", recorded)
		}
	}
}
