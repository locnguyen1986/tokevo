package insightsummarizer

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/rs/zerolog/log"

	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/insights/insightsummary"
	"tokevo/core/internal/domain/limits/trafficlimit"
	"tokevo/core/internal/domain/routing/claudepool"
	"tokevo/core/internal/domain/routing/credentialsource"
	"tokevo/core/internal/infra/inference"
)

var errBusy = errors.New("the provider is busy")

const busyPause = 1500 * time.Millisecond

type ModelResolver interface {
	SelectProviderModelForModelPublicID(ctx context.Context, modelPublicID string) (*domainmodel.ProviderModel, *domainmodel.Provider, error)
}

type OrganizationModels interface {
	ResolveInternalModel(ctx context.Context, orgID *uint) string
}

type Forwarder interface {
	ForwardPassthrough(ctx context.Context, w http.ResponseWriter, req inference.PassthroughRequest) (int, *inference.PassthroughUsage, error)
}

type PoolSession interface {
	Credential() *credentialsource.Credential
	Observe(ctx context.Context, obs claudepool.Observation)
	Next(ctx context.Context, obs claudepool.Observation) (*credentialsource.Credential, bool)
}

type PoolSessions interface {
	Begin(ctx context.Context, req claudepool.BeginRequest) PoolSession
}

func ClaudePoolSessions(svc *claudepool.Service) PoolSessions { return claudePoolSessions{svc: svc} }

type claudePoolSessions struct{ svc *claudepool.Service }

func (p claudePoolSessions) Begin(ctx context.Context, req claudepool.BeginRequest) PoolSession {
	sess := p.svc.Begin(ctx, req)
	if sess == nil {
		return nil
	}
	return sess
}

const (
	summaryMaxTokens   = 4096
	summaryTemperature = 0.2
	maxAnswerBytes     = 1 << 20
)

type Routed struct {
	orgs         OrganizationModels
	resolver     ModelResolver
	forwarder    Forwarder
	pool         PoolSessions
	defaultModel string
	external     *Client
	timeout      time.Duration
}

var _ insightsummary.Generator = (*Routed)(nil)

func NewRouted(orgs OrganizationModels, resolver ModelResolver, forwarder Forwarder, pool PoolSessions, defaultModel string, external *Client, timeout time.Duration) *Routed {
	if timeout <= 0 {
		timeout = 90 * time.Second
	}
	return &Routed{orgs: orgs, resolver: resolver, forwarder: forwarder, pool: pool, defaultModel: strings.TrimSpace(defaultModel), external: external, timeout: timeout}
}

func (r *Routed) RequiresOrganizationModel() bool {
	return r.external == nil && r.defaultModel == ""
}

func (r *Routed) Available(ctx context.Context, organizationID uint) bool {
	if !r.RequiresOrganizationModel() {
		return true
	}
	return r.organizationModel(ctx, organizationID) != ""
}

func (r *Routed) organizationModel(ctx context.Context, organizationID uint) string {
	if r.orgs == nil || organizationID == 0 {
		return ""
	}
	id := organizationID
	return strings.TrimSpace(r.orgs.ResolveInternalModel(ctx, &id))
}

func (r *Routed) Complete(ctx context.Context, organizationID uint, system, user string) (string, string, error) {
	if model := r.organizationModel(ctx, organizationID); model != "" {
		return r.routed(ctx, organizationID, model, system, user)
	}
	if r.external != nil {
		text, err := r.external.Complete(ctx, system, user)
		return text, r.external.Model(), err
	}
	if r.defaultModel != "" {
		return r.routed(ctx, organizationID, r.defaultModel, system, user)
	}
	return "", "", insightsummary.ErrNoModel
}

func (r *Routed) Try(ctx context.Context, organizationID uint, model string) error {
	for {
		_, _, err := r.routed(ctx, organizationID, model, "Answer with the single word: ready.", "Are you ready?")
		if !errors.Is(err, errBusy) {
			return err
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(busyPause):
		}
	}
}

func (r *Routed) routed(ctx context.Context, organizationID uint, model, system, user string) (string, string, error) {
	if r.resolver == nil || r.forwarder == nil {
		return "", "", fmt.Errorf("summary model %q: provider routing is not available", model)
	}
	providerModel, provider, err := r.resolver.SelectProviderModelForModelPublicID(ctx, model)
	if err != nil {
		return "", "", fmt.Errorf("summary model %q: %w", model, err)
	}
	if providerModel == nil || provider == nil {
		return "", "", fmt.Errorf("summary model %q has no active provider", model)
	}
	upstream := strings.TrimSpace(providerModel.ProviderOriginalModelID)
	if upstream == "" {
		upstream = model
	}
	d := dialectFor(provider)
	body, err := d.request(upstream, system, user)
	if err != nil {
		return "", "", err
	}

	var sess PoolSession
	if r.pool != nil && d.kind == dialectAnthropic.kind {
		orgID := organizationID
		sess = r.pool.Begin(ctx, claudepool.BeginRequest{
			OrgID:             &orgID,
			ProviderKind:      string(provider.Kind),
			ProviderEndpoints: providerEndpointURLs(provider),
			Shape:             claudepool.RequestShape{Model: model, UpstreamModel: upstream, FirstSystemBlock: system},
		})
	}
	req := inference.PassthroughRequest{
		Provider:       provider,
		Path:           d.path,
		Method:         http.MethodPost,
		Body:           body,
		Header:         http.Header{"Content-Type": {"application/json"}, "Accept": {"application/json"}},
		Model:          upstream,
		CapacityTokens: trafficlimit.TokenReservation(body),
	}
	observedFinal := false
	if sess != nil {
		req.Credential = sess.Credential()
		req.RetryCredential = func(status int, header http.Header, errorBody string) (*credentialsource.Credential, bool) {
			obs := claudepool.ObservationFromResponse(status, header, errorBody)
			sess.Observe(ctx, obs)
			next, ok := sess.Next(ctx, obs)
			if !ok {
				observedFinal = true
			}
			return next, ok
		}
	}

	status, usage, raw, err := r.forward(ctx, req)
	if err == nil && status == http.StatusBadRequest && rejectedParameter.MatchString(string(raw)) {
		if req.Body, err = d.plain(upstream, system, user); err == nil {
			status, usage, raw, err = r.forward(ctx, req)
		}
	}
	if err != nil {
		var refusal *trafficlimit.Refusal
		if errors.As(err, &refusal) {
			err = fmt.Errorf("%w: %w", errBusy, err)
		}
		return "", "", fmt.Errorf("summary model %q via %s: %w", model, provider.DisplayName, err)
	}
	if sess != nil && !observedFinal {
		sess.Observe(ctx, claudepool.ObservationFromResponse(status, usage.ResponseHeader, usage.ErrorBody))
	}
	text, err := d.parse(raw, status)
	if err != nil && status == http.StatusTooManyRequests {
		err = fmt.Errorf("%w: %w", errBusy, err)
	}
	if err != nil {
		return "", "", fmt.Errorf("summary model %q via %s: %w", model, provider.DisplayName, err)
	}
	log.Debug().Str("model", model).Str("provider", provider.DisplayName).Str("dialect", d.kind).
		Str("credential", string(credentialsource.SourceOf(usage.Credential))).
		Int("prompt_tokens", usage.PromptTokens).Int("completion_tokens", usage.CompletionTokens).
		Msg("[insights-summary] model answered")
	return text, model, nil
}

type forwardResult struct {
	status int
	usage  *inference.PassthroughUsage
	err    error
}

func (r *Routed) forward(ctx context.Context, req inference.PassthroughRequest) (int, *inference.PassthroughUsage, []byte, error) {
	w := inference.NewMemoryWriter(maxAnswerBytes)
	done := make(chan forwardResult, 1)
	go func() {
		status, usage, err := r.forwarder.ForwardPassthrough(ctx, w, req)
		done <- forwardResult{status: status, usage: usage, err: err}
	}()
	timer := time.NewTimer(r.timeout)
	defer timer.Stop()
	select {
	case res := <-done:
		if res.err != nil {
			return 0, nil, nil, res.err
		}
		if res.usage == nil {
			res.usage = &inference.PassthroughUsage{}
		}
		return res.status, res.usage, w.Bytes(), nil
	case <-timer.C:
		return 0, nil, nil, fmt.Errorf("no answer within %s", r.timeout)
	case <-ctx.Done():
		return 0, nil, nil, ctx.Err()
	}
}

func providerEndpointURLs(p *domainmodel.Provider) []string {
	out := []string{}
	for _, ep := range p.GetEndpoints() {
		if ep.URL != "" {
			out = append(out, ep.URL)
		}
	}
	if p.BaseURL != "" {
		out = append(out, p.BaseURL)
	}
	return out
}
