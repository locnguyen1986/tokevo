package jevclassifier

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"tokevo/contract/utils/platformerrors"
	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/limits/trafficlimit"
	"tokevo/core/internal/domain/routing/modelrouter"
	"tokevo/core/internal/infra/inference"
)

type Resolver interface {
	SelectProviderModelForModelPublicID(ctx context.Context, modelPublicID string) (*domainmodel.ProviderModel, *domainmodel.Provider, error)
}

type Forwarder interface {
	ForwardPassthrough(ctx context.Context, w http.ResponseWriter, req inference.PassthroughRequest) (int, *inference.PassthroughUsage, error)
}

const maxAnswerBytes = 64 << 10

type Classifier struct {
	resolver  Resolver
	forwarder Forwarder
}

var _ modelrouter.Classifier = (*Classifier)(nil)

func New(resolver Resolver, forwarder Forwarder) *Classifier {
	return &Classifier{resolver: resolver, forwarder: forwarder}
}

func (c *Classifier) Classify(ctx context.Context, req modelrouter.ClassifyRequest) (*modelrouter.Classification, error) {
	if c == nil || c.resolver == nil || c.forwarder == nil {
		return nil, errors.New("classifier routing is not available")
	}
	pm, provider, err := c.resolver.SelectProviderModelForModelPublicID(ctx, req.Model)
	if err != nil {
		return nil, fmt.Errorf("classifier %q: %w", req.Model, err)
	}
	if pm == nil || provider == nil {
		return nil, fmt.Errorf("classifier %q has no active provider", req.Model)
	}
	if provider.Kind != domainmodel.ProviderJev {
		return nil, fmt.Errorf("classifier %q is served by a %q provider, not jev", req.Model, provider.Kind)
	}
	upstream := strings.TrimSpace(pm.ProviderOriginalModelID)
	if upstream == "" {
		upstream = req.Model
	}
	questions := make(map[string]modelrouter.ChoiceQuestion, 1+len(req.Extra))
	for id, q := range req.Extra {
		questions[id] = q
	}
	questions[modelrouter.TierQuestionID] = req.Question
	body, err := json.Marshal(modelrouter.SystemOneRequest{
		State:     req.State,
		Model:     upstream,
		Questions: questions,
	})
	if err != nil {
		return nil, err
	}
	started := time.Now()
	status, raw, err := c.forward(ctx, inference.PassthroughRequest{
		Provider:       provider,
		Path:           domainmodel.JevSystemOnePath,
		Method:         http.MethodPost,
		Body:           body,
		Header:         http.Header{"Content-Type": {"application/json"}, "Accept": {"application/json"}},
		Model:          upstream,
		CapacityTokens: trafficlimit.SystemOneTokenReservation(body),
	}, req.Timeout)
	latency := time.Since(started)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("classifier answered HTTP %d: %s", status, snippet(raw))
	}
	var resp modelrouter.SystemOneResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("classifier answer is not System One JSON: %w", err)
	}
	answer, ok := resp.Answers[modelrouter.TierQuestionID]
	if !ok || answer.Choice == "" {
		return nil, errors.New("classifier answer has no tier choice")
	}
	var extra map[string]modelrouter.ChoiceAnswer
	for id := range req.Extra {
		if a, ok := resp.Answers[id]; ok {
			if extra == nil {
				extra = make(map[string]modelrouter.ChoiceAnswer, len(req.Extra))
			}
			extra[id] = a
		}
	}
	return &modelrouter.Classification{
		Choice:        answer.Choice,
		Confidence:    answer.Confidence,
		Probabilities: answer.Probabilities,
		Version:       resp.Model,
		InputTokens:   resp.Usage.InputTokens,
		Latency:       latency,
		Extra:         extra,
	}, nil
}

type forwardResult struct {
	status int
	err    error
}

func (c *Classifier) forward(ctx context.Context, req inference.PassthroughRequest, timeout time.Duration) (int, []byte, error) {
	if timeout <= 0 {
		timeout = modelrouter.DefaultClassifierTimeout
	}
	w := inference.NewMemoryWriter(maxAnswerBytes)
	done := make(chan forwardResult, 1)
	go func() {
		status, _, err := c.forwarder.ForwardPassthrough(ctx, w, req)
		done <- forwardResult{status: status, err: err}
	}()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case res := <-done:
		if res.err != nil {
			return 0, nil, res.err
		}
		return res.status, w.Bytes(), nil
	case <-timer.C:
		return 0, nil, &modelrouter.ClassifierTimeoutError{Timeout: timeout}
	case <-ctx.Done():
		return 0, nil, ctx.Err()
	}
}

func snippet(raw []byte) string {
	s := strings.TrimSpace(string(raw))
	if len(s) > 160 {
		s = s[:160]
	}
	return s
}

type Catalog struct {
	resolver CatalogResolver
}

type CatalogResolver interface {
	SelectProviderModelForModelPublicIDIncludingInactive(ctx context.Context, modelPublicID string) (*domainmodel.ProviderModel, *domainmodel.Provider, error)
}

var _ modelrouter.Catalog = (*Catalog)(nil)

func NewCatalog(resolver CatalogResolver) *Catalog {
	return &Catalog{resolver: resolver}
}

func (c *Catalog) ProviderKind(ctx context.Context, modelPublicID string) (domainmodel.ProviderKind, bool, error) {
	pm, provider, err := c.resolver.SelectProviderModelForModelPublicIDIncludingInactive(ctx, modelPublicID)
	if err != nil {
		if platformerrors.IsErrorType(err, platformerrors.ErrorTypeNotFound) {
			return "", false, nil
		}
		return "", false, err
	}
	if pm == nil || provider == nil {
		return "", false, nil
	}
	return provider.Kind, true, nil
}
