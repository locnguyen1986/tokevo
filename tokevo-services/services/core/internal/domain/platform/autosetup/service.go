package autosetup

import (
	"context"
	"slices"
	"sync"
	"time"

	"tokevo/contract/utils/platformerrors"
	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/people/organization"
	"tokevo/core/internal/domain/routing/modelrouter"
)

const (
	FastModelID = "tokevo/fast"
	BestModelID = "tokevo/best"

	Added       = "added"
	Kept        = "kept"
	NotPossible = "not_possible"

	strongTier = "A capable model is needed: ordinary and hard coding, debugging, refactoring, design, security review, " +
		"maths, long documents, research and anything with more than one step."

	maxWritersTried = 5
	writerTimeout   = 20 * time.Second
)

type Models interface {
	LiveModels(ctx context.Context) ([]*domainmodel.ProviderModel, error)
	ClassifierModel(ctx context.Context) (string, error)
}

type VirtualModels interface {
	Get(ctx context.Context, publicID string) (*domainmodel.VirtualModel, error)
	Create(ctx context.Context, in domainmodel.VirtualModelInput) (*domainmodel.VirtualModel, error)
}

type Policies interface {
	Get(ctx context.Context, organizationID *uint) (*modelrouter.Policy, error)
	Save(ctx context.Context, p *modelrouter.Policy) (*modelrouter.Policy, error)
}

type Organizations interface {
	GetOrganizationByID(ctx context.Context, id uint) (*organization.Organization, error)
	UpdateOrganizationInternalModel(ctx context.Context, orgID uint, model string) (string, error)
	UpdateOrganizationFeatures(ctx context.Context, orgID uint, partial map[string]bool) (map[string]bool, error)
}

type Writer interface {
	RequiresOrganizationModel() bool
	Try(ctx context.Context, organizationID uint, model string) error
}

type Service struct {
	models   Models
	virtual  VirtualModels
	policies Policies
	orgs     Organizations
	writer   Writer
}

func NewService(models Models, virtual VirtualModels, policies Policies, orgs Organizations, writer Writer) *Service {
	return &Service{models: models, virtual: virtual, policies: policies, orgs: orgs, writer: writer}
}

type ModelGroup struct {
	ID string `json:"id" example:"tokevo/best"`
	// Change is "added", "kept" when the id was already there, or
	// "not_possible" with a reason.
	Change string   `json:"change" enums:"added,kept,not_possible"`
	Models []string `json:"models"`
	Reason string   `json:"reason,omitempty"`
}

type RoutingResult struct {
	DryRun bool         `json:"dry_run"`
	Groups []ModelGroup `json:"groups"`
}

type groupPlan struct {
	id, name, description string
	models                []string
}

func (s *Service) Routing(ctx context.Context, dryRun bool) (*RoutingResult, error) {
	live, err := s.models.LiveModels(ctx)
	if err != nil {
		return nil, err
	}
	fast, best := domainmodel.FirstOf(domainmodel.CheapestModels(live)), domainmodel.FirstOf(domainmodel.StrongestModels(live))
	out := &RoutingResult{DryRun: dryRun}
	for _, plan := range []groupPlan{
		{BestModelID, "Best", "The strongest models. If the first one is busy or down, the next one answers.", best},
		{FastModelID, "Fast", "The cheapest models. If the first one is busy or down, the next one answers.", fast},
	} {
		group, err := s.group(ctx, plan, dryRun)
		if err != nil {
			return nil, err
		}
		out.Groups = append(out.Groups, group)
	}
	auto, err := s.auto(ctx, fast, best, dryRun)
	if err != nil {
		return nil, err
	}
	out.Groups = append(out.Groups, auto)
	return out, nil
}

func (s *Service) group(ctx context.Context, plan groupPlan, dryRun bool) (ModelGroup, error) {
	existing, err := s.virtual.Get(ctx, plan.id)
	if err == nil && existing != nil {
		return ModelGroup{ID: plan.id, Change: Kept, Models: existing.Candidates}, nil
	}
	if err != nil && !platformerrors.IsErrorType(err, platformerrors.ErrorTypeNotFound) {
		return ModelGroup{}, err
	}
	if len(plan.models) < 2 {
		return ModelGroup{ID: plan.id, Change: NotPossible, Models: []string{}, Reason: "It needs two chat models with a price."}, nil
	}
	if !dryRun {
		_, err := s.virtual.Create(ctx, domainmodel.VirtualModelInput{PublicID: plan.id, DisplayName: plan.name, Description: plan.description, Candidates: plan.models})
		if platformerrors.IsErrorType(err, platformerrors.ErrorTypeConflict) {
			return ModelGroup{ID: plan.id, Change: NotPossible, Models: []string{}, Reason: "Another model already uses this id."}, nil
		}
		if err != nil {
			return ModelGroup{}, err
		}
	}
	return ModelGroup{ID: plan.id, Change: Added, Models: plan.models}, nil
}

func (s *Service) auto(ctx context.Context, fast, best []string, dryRun bool) (ModelGroup, error) {
	out := ModelGroup{ID: domainmodel.VirtualAutoModelID, Change: NotPossible, Models: []string{}}
	existing, err := s.policies.Get(ctx, nil)
	if err != nil {
		return out, err
	}
	if existing != nil {
		out.Change = Kept
		for _, tier := range existing.Tiers {
			out.Models = append(out.Models, tier.Models...)
		}
		return out, nil
	}
	classifier, err := s.models.ClassifierModel(ctx)
	if err != nil {
		return out, err
	}
	if classifier == "" {
		out.Reason = "It needs a classifier model from a Jev (TypeSafe) provider."
		return out, nil
	}
	if len(fast) == 0 || len(best) == 0 || fast[0] == best[0] {
		out.Reason = "It needs two chat models with a price."
		return out, nil
	}
	tiers := modelrouter.DefaultTiers()
	cheap := tiers[0]
	cheap.Models = fast[:1]
	strong := modelrouter.Tier{Name: "strong", Description: strongTier}
	strong.Models = slices.DeleteFunc(slices.Clone(best), func(model string) bool { return model == fast[0] })
	policy := &modelrouter.Policy{
		Enabled: true, ClassifierModel: classifier, MinConfidence: modelrouter.DefaultMinConfidence, ClassifierTimeout: modelrouter.DefaultClassifierTimeout,
		TaskMinConfidence: modelrouter.DefaultTaskMinConfidence, Tiers: []modelrouter.Tier{cheap, strong},
	}
	if dryRun {
		err = s.checkPolicy(policy)
	} else {
		_, err = s.policies.Save(ctx, policy)
	}
	if err != nil {
		return out, err
	}
	out.Change, out.Models = Added, append(slices.Clone(cheap.Models), strong.Models...)
	return out, nil
}

func (s *Service) checkPolicy(policy *modelrouter.Policy) error {
	policy.Normalize()
	return policy.Validate()
}

type InsightsInput struct {
	DryRun bool `json:"dry_run"`
	// Summaries also turns on prompt summaries, which read what people type.
	Summaries bool `json:"summaries"`
}

type TriedWriter struct {
	Model string `json:"model"`
	Error string `json:"error"`
}

type InsightsResult struct {
	DryRun bool `json:"dry_run"`
	// Writer is the model that writes summaries. Empty with writer_change
	// "kept" means the server's own default writes them.
	Writer       string        `json:"writer"`
	WriterChange string        `json:"writer_change" enums:"added,kept,not_possible"`
	Tried        []TriedWriter `json:"tried"`
	Reason       string        `json:"reason,omitempty"`
	Insights     bool          `json:"insights"`
	Summaries    bool          `json:"summaries"`
	// Changed lists the features this call turned on, or would turn on.
	Changed []string `json:"changed"`
}

func (s *Service) Insights(ctx context.Context, organizationID uint, in InsightsInput) (*InsightsResult, error) {
	org, err := s.orgs.GetOrganizationByID(ctx, organizationID)
	if err != nil {
		return nil, err
	}
	out := &InsightsResult{DryRun: in.DryRun, Tried: []TriedWriter{}, Changed: []string{},
		Insights: org.FeatureEnabled(organization.FeatureInsights), Summaries: org.FeatureEnabled(organization.FeatureInsightsPromptSummaries)}
	if err := s.chooseWriter(ctx, org, in.DryRun, out); err != nil {
		return nil, err
	}
	turnOn := map[string]bool{}
	if !out.Insights {
		turnOn[organization.FeatureInsights] = true
		out.Changed = append(out.Changed, organization.FeatureInsights)
		out.Insights = true
	}
	if in.Summaries && !out.Summaries && out.WriterChange != NotPossible {
		turnOn[organization.FeatureInsightsPromptSummaries] = true
		out.Changed = append(out.Changed, organization.FeatureInsightsPromptSummaries)
		out.Summaries = true
	}
	if len(turnOn) > 0 && !in.DryRun {
		if _, err := s.orgs.UpdateOrganizationFeatures(ctx, organizationID, turnOn); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *Service) chooseWriter(ctx context.Context, org *organization.Organization, dryRun bool, out *InsightsResult) error {
	if org.InternalModel != "" || !s.writer.RequiresOrganizationModel() {
		out.Writer, out.WriterChange = org.InternalModel, Kept
		return nil
	}
	live, err := s.models.LiveModels(ctx)
	if err != nil {
		return err
	}
	cheapest := domainmodel.CheapestModels(live)
	cheapest = cheapest[:min(maxWritersTried, len(cheapest))]
	var failures []error
	if !dryRun {
		if failures = s.tryAll(ctx, org.ID, cheapest); ctx.Err() != nil {
			return ctx.Err()
		}
	}
	for i, model := range cheapest {
		if !dryRun {
			if err := failures[i]; err != nil {
				out.Tried = append(out.Tried, TriedWriter{Model: model, Error: err.Error()})
				continue
			}
			if _, err := s.orgs.UpdateOrganizationInternalModel(ctx, org.ID, model); err != nil {
				return err
			}
		}
		out.Writer, out.WriterChange = model, Added
		return nil
	}
	out.WriterChange, out.Reason = NotPossible, "It needs a chat model with a price."
	if len(out.Tried) > 0 {
		out.Reason = "None of the cheapest models could write a summary."
	}
	return nil
}

func (s *Service) tryAll(ctx context.Context, organizationID uint, models []string) []error {
	failures := make([]error, len(models))
	var wait sync.WaitGroup
	for i, model := range models {
		wait.Go(func() { failures[i] = s.try(ctx, organizationID, model) })
	}
	wait.Wait()
	return failures
}

func (s *Service) try(ctx context.Context, organizationID uint, model string) error {
	ctx, cancel := context.WithTimeout(ctx, writerTimeout)
	defer cancel()
	return s.writer.Try(ctx, organizationID, model)
}
