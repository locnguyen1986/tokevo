package messages

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/limits/usagelimits"
	"tokevo/core/internal/handlers/inference/creditgate"
	"tokevo/core/internal/handlers/inference/modelroute"
	"tokevo/core/internal/infra/inference"
	messagesrequests "tokevo/core/internal/requests/messages"
)

type stubVirtual map[string]*domainmodel.VirtualModel

func (s stubVirtual) Lookup(_ context.Context, requested string) (*domainmodel.VirtualModel, bool) {
	vm, ok := s[domainmodel.NormalizeVirtualModelID(requested)]
	return vm, ok && vm.Enabled
}

type scriptedForwarder struct {
	status map[string]int
	tried  []string
}

func (f *scriptedForwarder) ForwardPassthrough(_ context.Context, w http.ResponseWriter, req inference.PassthroughRequest) (int, *inference.PassthroughUsage, error) {
	var body struct {
		Model string `json:"model"`
	}
	_ = json.Unmarshal(req.Body, &body)
	f.tried = append(f.tried, body.Model)
	status := f.status[body.Model]
	if status == 0 {
		status = http.StatusOK
	}
	if status != http.StatusOK && req.AbandonOnRejection != nil && req.AbandonOnRejection(status) {
		return 0, nil, &inference.AbandonedError{Status: status}
	}
	w.WriteHeader(status)
	_, _ = w.Write([]byte(`{"type":"message","model":"` + body.Model + `"}`))
	return status, &inference.PassthroughUsage{}, nil
}

func virtualHandler(fwd *scriptedForwarder, vm *domainmodel.VirtualModel) *MessagesHandler {
	return &MessagesHandler{forwarder: fwd, resolver: &fakeResolver{byModel: map[string]*domainmodel.ProviderModel{
		"anthropic/claude-opus-5-5":   {ID: 1, ModelPublicID: "anthropic/claude-opus-5-5", ProviderOriginalModelID: "claude-opus-5-5"},
		"anthropic/claude-sonnet-5-5": {ID: 2, ModelPublicID: "anthropic/claude-sonnet-5-5", ProviderOriginalModelID: "claude-sonnet-5-5"},
		"anthropic/claude-haiku-5-5":  {ID: 3, ModelPublicID: "anthropic/claude-haiku-5-5", ProviderOriginalModelID: "claude-haiku-5-5"},
	}}, virtual: stubVirtual{vm.PublicID: vm}}
}

func highChain() *domainmodel.VirtualModel {
	return &domainmodel.VirtualModel{
		PublicID: "acme/high", Enabled: true, MaxAttempts: 3,
		Candidates: []string{"anthropic/claude-opus-5-5", "anthropic/claude-sonnet-5-5", "anthropic/claude-haiku-5-5"},
		FallbackOn: domainmodel.DefaultVirtualModelFallbackOn,
	}
}

const virtualBody = `{"model":"acme/high","max_tokens":64,"messages":[{"role":"user","content":"hi"}]}`

func TestVirtualModel_FallsBackDownTheChainBeforeTheFirstByte(t *testing.T) {
	gin.SetMode(gin.TestMode)
	fwd := &scriptedForwarder{status: map[string]int{"claude-opus-5-5": 529, "claude-sonnet-5-5": 429}}
	h := virtualHandler(fwd, highChain())
	c, rec := newCtx(virtualBody)
	if err := h.CreateMessage(context.Background(), c, 7); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(fwd.tried) != 3 || fwd.tried[0] != "claude-opus-5-5" || fwd.tried[2] != "claude-haiku-5-5" {
		t.Fatalf("the chain must be tried in order: %v", fwd.tried)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("the third candidate answers: %d", rec.Code)
	}
	if rec.Header().Get(modelroute.HeaderRoutedModel) != "anthropic/claude-haiku-5-5" ||
		rec.Header().Get(modelroute.HeaderFallbackAttempts) != "2" ||
		rec.Header().Get(modelroute.HeaderVirtualModel) != "acme/high" {
		t.Fatalf("attribution headers: %v", rec.Header())
	}
}

func TestVirtualModel_AStatusOutsideFallbackOnReachesTheClient(t *testing.T) {
	gin.SetMode(gin.TestMode)
	fwd := &scriptedForwarder{status: map[string]int{"claude-opus-5-5": 400}}
	h := virtualHandler(fwd, highChain())
	c, rec := newCtx(virtualBody)
	_ = h.CreateMessage(context.Background(), c, 7)
	if len(fwd.tried) != 1 || rec.Code != http.StatusBadRequest {
		t.Fatalf("a 400 must reach the client from the first candidate: tried=%v code=%d", fwd.tried, rec.Code)
	}
}

func TestVirtualModel_TheLastCandidatesErrorReachesTheClient(t *testing.T) {
	gin.SetMode(gin.TestMode)
	fwd := &scriptedForwarder{status: map[string]int{"claude-opus-5-5": 529, "claude-sonnet-5-5": 529, "claude-haiku-5-5": 529}}
	h := virtualHandler(fwd, highChain())
	c, rec := newCtx(virtualBody)
	_ = h.CreateMessage(context.Background(), c, 7)
	if len(fwd.tried) != 3 || rec.Code != 529 {
		t.Fatalf("the last candidate answers as sent: tried=%v code=%d", fwd.tried, rec.Code)
	}
	if rec.Header().Get(modelroute.HeaderFallbackAttempts) != "2" {
		t.Fatalf("attempts header: %q", rec.Header().Get(modelroute.HeaderFallbackAttempts))
	}
}

func TestVirtualModel_SkipsUnservableCandidatesAndHonoursMaxAttempts(t *testing.T) {
	gin.SetMode(gin.TestMode)
	vm := highChain()
	vm.Candidates = []string{"anthropic/claude-missing", "anthropic/claude-opus-5-5", "anthropic/claude-sonnet-5-5", "anthropic/claude-haiku-5-5"}
	vm.MaxAttempts = 2
	fwd := &scriptedForwarder{status: map[string]int{"claude-opus-5-5": 503, "claude-sonnet-5-5": 503}}
	h := virtualHandler(fwd, vm)
	c, rec := newCtx(virtualBody)
	_ = h.CreateMessage(context.Background(), c, 7)
	if len(fwd.tried) != 2 || fwd.tried[0] != "claude-opus-5-5" || rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("an unservable candidate is skipped, then two attempts at most: tried=%v code=%d", fwd.tried, rec.Code)
	}
}

func TestVirtualModel_NoServableCandidateIs503(t *testing.T) {
	gin.SetMode(gin.TestMode)
	vm := highChain()
	vm.Candidates = []string{"anthropic/claude-missing"}
	fwd := &scriptedForwarder{}
	h := virtualHandler(fwd, vm)
	c, rec := newCtx(virtualBody)
	_ = h.CreateMessage(context.Background(), c, 7)
	if len(fwd.tried) != 0 || rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("tried=%v code=%d", fwd.tried, rec.Code)
	}
}

func TestVirtualModel_CountTokensUsesTheFirstCandidateWithoutFallback(t *testing.T) {
	gin.SetMode(gin.TestMode)
	fwd := &scriptedForwarder{status: map[string]int{"claude-opus-5-5": 529}}
	h := virtualHandler(fwd, highChain())
	c, rec := newCtx(virtualBody)
	_ = h.CountTokens(context.Background(), c, 7)
	if len(fwd.tried) != 1 || rec.Code != 529 {
		t.Fatalf("count_tokens never falls back: tried=%v code=%d", fwd.tried, rec.Code)
	}
}

func overBudget(t *testing.T, model string) {
	t.Helper()
	prev := forwardAttempt
	forwardAttempt = func(h *MessagesHandler, ctx context.Context, c *gin.Context, userID uint, path string, billable bool,
		m string, req messagesrequests.AnthropicMessagesRequest, pm *domainmodel.ProviderModel, p *domainmodel.Provider,
		subject usagelimits.Subject, opts attemptOptions) (bool, error) {
		if m == model {
			return true, &usagelimits.LimitExceededError{Result: &usagelimits.CheckResult{RetryAfterSeconds: 60}}
		}
		return prev(h, ctx, c, userID, path, billable, m, req, pm, p, subject, opts)
	}
	t.Cleanup(func() { forwardAttempt = prev })
}

func TestVirtualModel_ACandidateOverItsUsageLimitFallsBack(t *testing.T) {
	gin.SetMode(gin.TestMode)
	overBudget(t, "anthropic/claude-opus-5-5")
	fwd := &scriptedForwarder{}
	h := virtualHandler(fwd, highChain())
	c, rec := newCtx(virtualBody)
	if err := h.CreateMessage(context.Background(), c, 7); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(fwd.tried) != 1 || fwd.tried[0] != "claude-sonnet-5-5" || rec.Code != http.StatusOK {
		t.Fatalf("the refused candidate is never forwarded; the next answers: tried=%v code=%d", fwd.tried, rec.Code)
	}
	if rec.Header().Get(modelroute.HeaderRoutedModel) != "anthropic/claude-sonnet-5-5" ||
		rec.Header().Get(modelroute.HeaderFallbackAttempts) != "1" {
		t.Fatalf("attribution headers: %v", rec.Header())
	}
}

func TestVirtualModel_TheLastCandidatesUsageLimitIsTheRoutes429(t *testing.T) {
	gin.SetMode(gin.TestMode)
	vm := highChain()
	vm.Candidates = []string{"anthropic/claude-opus-5-5"}
	overBudget(t, "anthropic/claude-opus-5-5")
	fwd := &scriptedForwarder{}
	h := virtualHandler(fwd, vm)
	c, rec := newCtx(virtualBody)
	err := h.CreateMessage(context.Background(), c, 7)
	var breach *usagelimits.LimitExceededError
	if !errors.As(err, &breach) || len(fwd.tried) != 0 || c.Writer.Written() {
		t.Fatalf("the breach goes back to the route unwritten: err=%v tried=%v written=%v", err, fwd.tried, c.Writer.Written())
	}
	if !creditgate.WriteAdmissionRefusal(c, err) || rec.Code != http.StatusTooManyRequests {
		t.Fatalf("route rendered %d, want 429", rec.Code)
	}
}

func TestCreateMessage_FallsBackToTheModelsTheRequestNames(t *testing.T) {
	gin.SetMode(gin.TestMode)
	fwd := &scriptedForwarder{status: map[string]int{"claude-opus-5-5": 529}}
	h := virtualHandler(fwd, highChain())
	c, rec := newCtx(`{"model":"anthropic/claude-opus-5-5","max_tokens":64,"messages":[{"role":"user","content":"hi"}]}`)
	c.Request.Header.Set(modelroute.HeaderFallbackModels, "anthropic/claude-haiku-5-5")
	if err := h.CreateMessage(context.Background(), c, 7); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(fwd.tried, ","); got != "claude-opus-5-5,claude-haiku-5-5" || rec.Code != http.StatusOK {
		t.Fatalf("tried %s, status %d", got, rec.Code)
	}
}
