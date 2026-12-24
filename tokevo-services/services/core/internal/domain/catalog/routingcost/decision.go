package routingcost

import (
	"context"
	"encoding/json"
	"tokevo/core/internal/domain/catalog/model"
)

const MaxRecordedCandidates = 32

type Candidate struct {
	ID    uint  `json:"provider_model_id"`
	Quote Quote `json:"quote"`
}
type Decision struct {
	CandidateCount      int             `json:"candidate_count"`
	CandidatesTruncated bool            `json:"candidates_truncated"`
	Recommended         uint            `json:"recommended_provider_model_id"`
	Policy              string          `json:"policy_version"`
	Assumptions         string          `json:"assumptions"`
	Units               Units           `json:"units"`
	Chosen              uint            `json:"chosen_provider_model_id"`
	Reason              string          `json:"reason"`
	Candidates          []Candidate     `json:"candidates"`
	ModelRoute          json.RawMessage `json:"model_route,omitempty"`
	Fusion              *FusionPart     `json:"fusion,omitempty"`
}

const (
	FusionPanel = "panel"
	FusionJudge = "judge"
)

type FusionPart struct {
	ID    string `json:"id"`
	Model string `json:"model"`
	Part  string `json:"part"`
	Of    int    `json:"of"`
}

type fusionKey struct{}

func WithFusionPart(ctx context.Context, part FusionPart) context.Context {
	return context.WithValue(ctx, fusionKey{}, &part)
}

type decisionKey struct{}
type approvalKey struct{}

func Detached(ctx context.Context) context.Context {
	return context.WithValue(ctx, decisionKey{}, (*Decision)(nil))
}

func WithApprovedModels(ctx context.Context, models []string) context.Context {
	return context.WithValue(ctx, approvalKey{}, models)
}

func WithRequest(ctx context.Context, raw []byte) context.Context {
	const output = int64(1000)
	d := &Decision{Policy: "request-quote-v1", Assumptions: "input JSON bytes / 4; expected output 1000 tokens; no cache assumed", Units: Units{model.Per1KPromptTokens: int64((len(raw) + 3) / 4), model.Per1KCompletionTokens: output}}
	d.Fusion, _ = ctx.Value(fusionKey{}).(*FusionPart)
	return context.WithValue(ctx, decisionKey{}, d)
}
func FromContext(ctx context.Context) *Decision {
	d, _ := ctx.Value(decisionKey{}).(*Decision)
	return d
}
func JSON(ctx context.Context) *string {
	if d := FromContext(ctx); d != nil {
		raw, _ := json.Marshal(d)
		s := string(raw)
		return &s
	}
	return nil
}

func ForRequest(pricing model.Pricing, units Units) Quote {
	requestOnly := len(pricing.Lines) > 0
	copied := Units{}
	for k, v := range units {
		copied[k] = v
	}
	for _, line := range pricing.Lines {
		if line.Unit != model.PerRequest {
			requestOnly = false
		}
		if line.Unit == model.PerRequest {
			copied[model.PerRequest] = 1
		}
	}
	if requestOnly {
		copied = Units{model.PerRequest: 1}
	}
	return Calculate(pricing, copied)
}

func LegacySelect(candidates []*model.ProviderModel) *model.ProviderModel {
	return model.LegacySelect(candidates)
}

func Select(ctx context.Context, candidates []*model.ProviderModel) *model.ProviderModel {
	d := FromContext(ctx)
	if d == nil {
		return LegacySelect(candidates)
	}
	units := d.Units
	d.Candidates = nil
	d.CandidateCount = 0
	d.CandidatesTruncated = false
	var best *model.ProviderModel
	var bestQuote Quote
	for _, pm := range candidates {
		if pm == nil {
			continue
		}
		q := ForRequest(pm.Pricing, units)
		d.CandidateCount++
		if len(d.Candidates) < MaxRecordedCandidates {
			d.Candidates = append(d.Candidates, Candidate{ID: pm.ID, Quote: q})
		} else {
			d.CandidatesTruncated = true
		}
		if best == nil || (q.Completeness == "complete" && (bestQuote.Completeness != "complete" || q.Amount.LessThan(bestQuote.Amount) || (q.Amount.Equal(bestQuote.Amount) && pm.Kind == model.ProviderJan && best.Kind != model.ProviderJan))) {
			best = pm
			bestQuote = q
		}
	}
	if best != nil {
		d.Chosen = best.ID
		d.Reason = "smallest_complete_quote"
		if bestQuote.Completeness != "complete" {
			d.Reason = "cost_comparison_unavailable"
		}
	}

	if best != nil {
		d.Recommended = best.ID
		allowed, _ := ctx.Value(approvalKey{}).([]string)
		approved := false
		for _, name := range allowed {
			if name != "" && name == best.ModelPublicID {
				approved = true
			}
		}
		for _, pm := range candidates {
			if pm != nil && pm.ModelPublicID != best.ModelPublicID {
				approved = false
			}
		}
		if !approved {
			best = LegacySelect(candidates)
			d.Chosen = best.ID
			d.Reason = "observation_only_pending_workload_approval"
		}
	}
	return best
}
