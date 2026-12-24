package modelroute

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	domainmodel "tokevo/core/internal/domain/catalog/model"
)

type stubVirtuals map[string]*domainmodel.VirtualModel

func (s stubVirtuals) Lookup(_ context.Context, requested string) (*domainmodel.VirtualModel, bool) {
	vm, ok := s[requested]
	return vm, ok
}

type servable map[string]bool

func (s servable) SelectProviderModelForModelPublicID(_ context.Context, id string) (*domainmodel.ProviderModel, *domainmodel.Provider, error) {
	if !s[id] {
		return nil, nil, nil
	}
	return &domainmodel.ProviderModel{ModelPublicID: id}, &domainmodel.Provider{}, nil
}

func TestFirstVirtualCandidateServesTheFirstServableModel(t *testing.T) {
	gin.SetMode(gin.TestMode)
	vms := stubVirtuals{"acme/high": {PublicID: "acme/high", Enabled: true, MaxAttempts: 3,
		Candidates: []string{"a/missing", "a/opus", "a/sonnet"}}}
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	got, virtual := FirstVirtualCandidate(context.Background(), c, vms, servable{"a/opus": true, "a/sonnet": true}, "acme/high")
	if !virtual || got != "a/opus" {
		t.Fatalf("got %q virtual=%v", got, virtual)
	}
	if rec.Header().Get(HeaderRoutedModel) != "a/opus" || rec.Header().Get(HeaderVirtualModel) != "acme/high" {
		t.Fatalf("headers: %v", rec.Header())
	}
	// Not virtual: unchanged.
	if got, virtual := FirstVirtualCandidate(context.Background(), c, vms, servable{}, "a/opus"); virtual || got != "a/opus" {
		t.Fatalf("a catalog id passes through: %q %v", got, virtual)
	}
	// Nothing servable: the virtual id stays, and answers the ordinary 404.
	if got, virtual := FirstVirtualCandidate(context.Background(), c, vms, servable{}, "acme/high"); !virtual || got != "acme/high" {
		t.Fatalf("no servable candidate: %q %v", got, virtual)
	}
}

// max_attempts bounds upstream attempts; a candidate that cannot be served is
// skipped without using one.
func TestFirstVirtualCandidateSkipsWithoutSpendingAnAttempt(t *testing.T) {
	gin.SetMode(gin.TestMode)
	vms := stubVirtuals{"acme/high": {PublicID: "acme/high", Enabled: true, MaxAttempts: 1, Candidates: []string{"a/off", "a/opus"}}}
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	if got, _ := FirstVirtualCandidate(context.Background(), c, vms, servable{"a/opus": true}, "acme/high"); got != "a/opus" {
		t.Fatalf("got %q, want the servable candidate", got)
	}
}
