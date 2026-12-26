package autosetup

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"tokevo/contract/utils/platformerrors"
	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/people/organization"
	"tokevo/core/internal/domain/routing/modelrouter"
)

type fake struct {
	live       []*domainmodel.ProviderModel
	classifier string
	virtual    map[string]*domainmodel.VirtualModel
	policy     *modelrouter.Policy
	org        *organization.Organization
	refuses    map[string]bool
	platform   bool
	tried      []string
	trying     sync.Mutex
}

func (f *fake) LiveModels(context.Context) ([]*domainmodel.ProviderModel, error) { return f.live, nil }
func (f *fake) ClassifierModel(context.Context) (string, error)                  { return f.classifier, nil }

type virtuals struct{ *fake }

func (f virtuals) Get(ctx context.Context, id string) (*domainmodel.VirtualModel, error) {
	if vm := f.virtual[id]; vm != nil {
		return vm, nil
	}
	return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeNotFound, "none", nil, "x")
}

func (f virtuals) Create(_ context.Context, in domainmodel.VirtualModelInput) (*domainmodel.VirtualModel, error) {
	f.virtual[in.PublicID] = &domainmodel.VirtualModel{PublicID: in.PublicID, Candidates: in.Candidates}
	return f.virtual[in.PublicID], nil
}

type policies struct{ *fake }

func (f policies) Get(context.Context, *uint) (*modelrouter.Policy, error) { return f.policy, nil }
func (f policies) Save(_ context.Context, p *modelrouter.Policy) (*modelrouter.Policy, error) {
	p.Normalize()
	f.policy = p
	return p, p.Validate()
}

func (f *fake) GetOrganizationByID(context.Context, uint) (*organization.Organization, error) {
	return f.org, nil
}

func (f *fake) UpdateOrganizationInternalModel(_ context.Context, _ uint, model string) (string, error) {
	f.org.InternalModel = model
	return model, nil
}

func (f *fake) UpdateOrganizationFeatures(_ context.Context, _ uint, on map[string]bool) (map[string]bool, error) {
	if f.org.EnabledFeatures == nil {
		f.org.EnabledFeatures = map[string]bool{}
	}
	for key, value := range on {
		f.org.EnabledFeatures[key] = value
	}
	return f.org.EnabledFeatures, nil
}

func (f *fake) RequiresOrganizationModel() bool { return !f.platform }
func (f *fake) Try(_ context.Context, _ uint, model string) error {
	f.trying.Lock()
	f.tried = append(f.tried, model)
	f.trying.Unlock()
	if f.refuses[model] {
		return errors.New("cannot write")
	}
	return nil
}

func model(id string, price domainmodel.MicroUSD) *domainmodel.ProviderModel {
	return &domainmodel.ProviderModel{ModelPublicID: id, Pricing: domainmodel.Pricing{Lines: []domainmodel.PriceLine{
		{Unit: domainmodel.Per1KPromptTokens, Amount: price}, {Unit: domainmodel.Per1KCompletionTokens, Amount: price},
	}}}
}

func setup(models ...*domainmodel.ProviderModel) (*fake, *Service) {
	f := &fake{live: models, virtual: map[string]*domainmodel.VirtualModel{}, org: &organization.Organization{ID: 7}, refuses: map[string]bool{}}
	return f, NewService(f, virtuals{f}, policies{f}, f, f)
}

func TestRoutingAddsWhatIsMissingAndKeepsTheRest(t *testing.T) {
	f, s := setup(model("anthropic/claude-sonnet-4.5", 9), model("openai/gpt-5-mini", 1))
	plan, err := s.Routing(t.Context(), true)
	require.NoError(t, err)
	require.Empty(t, f.virtual, "a dry run saves nothing")

	got, err := s.Routing(t.Context(), false)
	require.NoError(t, err)
	require.Equal(t, plan.Groups, got.Groups)
	require.Equal(t, []string{"anthropic/claude-sonnet-4.5", "openai/gpt-5-mini"}, f.virtual[BestModelID].Candidates)
	require.Equal(t, []string{"openai/gpt-5-mini", "anthropic/claude-sonnet-4.5"}, f.virtual[FastModelID].Candidates)
	require.Equal(t, NotPossible, got.Groups[2].Change)
	require.Contains(t, got.Groups[2].Reason, "classifier")

	f.virtual[BestModelID].Candidates = []string{"mine"}
	f.classifier = "jev/jev-latest"
	got, err = s.Routing(t.Context(), false)
	require.NoError(t, err)
	require.Equal(t, []string{"mine"}, f.virtual[BestModelID].Candidates)
	require.Equal(t, []string{Kept, Kept, Added}, []string{got.Groups[0].Change, got.Groups[1].Change, got.Groups[2].Change})
	require.True(t, f.policy.Enabled)
	require.Equal(t, []string{"openai/gpt-5-mini"}, f.policy.Tiers[0].Models)
	require.Equal(t, []string{"anthropic/claude-sonnet-4.5"}, f.policy.Tiers[1].Models)

	got, err = s.Routing(t.Context(), false)
	require.NoError(t, err)
	require.Equal(t, Kept, got.Groups[2].Change)
}

func TestRoutingWithOneModel(t *testing.T) {
	f, s := setup(model("only", 1))
	f.classifier = "jev/jev-latest"
	got, err := s.Routing(t.Context(), false)
	require.NoError(t, err)
	for _, group := range got.Groups {
		require.Equal(t, NotPossible, group.Change, group.ID)
		require.NotEmpty(t, group.Reason)
	}
	require.Empty(t, f.virtual)
	require.Nil(t, f.policy)
}

func TestInsightsPicksTheCheapestModelThatCanWrite(t *testing.T) {
	f, s := setup(model("dear", 9), model("cheap", 1), model("middle", 5))
	f.refuses["cheap"] = true

	plan, err := s.Insights(t.Context(), 7, InsightsInput{DryRun: true, Summaries: true})
	require.NoError(t, err)
	require.Equal(t, "cheap", plan.Writer)
	require.Empty(t, f.tried, "a dry run asks no model")
	require.Empty(t, f.org.InternalModel)
	require.Nil(t, f.org.EnabledFeatures)

	got, err := s.Insights(t.Context(), 7, InsightsInput{})
	require.NoError(t, err)
	require.Equal(t, "middle", got.Writer)
	require.Equal(t, Added, got.WriterChange)
	require.Equal(t, []TriedWriter{{Model: "cheap", Error: "cannot write"}}, got.Tried)
	require.Equal(t, "middle", f.org.InternalModel)
	require.Equal(t, map[string]bool{organization.FeatureInsights: true}, f.org.EnabledFeatures, "summaries read prompts, so they need their own yes")

	got, err = s.Insights(t.Context(), 7, InsightsInput{Summaries: true})
	require.NoError(t, err)
	require.Equal(t, Kept, got.WriterChange)
	require.Equal(t, []string{organization.FeatureInsightsPromptSummaries}, got.Changed)
	require.Len(t, f.tried, 3, "a writer that was kept is not tried again")

	got, err = s.Insights(t.Context(), 7, InsightsInput{})
	require.NoError(t, err)
	require.Empty(t, got.Changed)
	require.True(t, got.Summaries, "nothing is turned off")
}

func TestInsightsWithoutAWriter(t *testing.T) {
	f, s := setup(model("a", 1))
	f.refuses["a"] = true
	got, err := s.Insights(t.Context(), 7, InsightsInput{Summaries: true})
	require.NoError(t, err)
	require.Equal(t, NotPossible, got.WriterChange)
	require.NotEmpty(t, got.Reason)
	require.Equal(t, []string{organization.FeatureInsights}, got.Changed)
	require.False(t, got.Summaries)

	f, s = setup()
	f.platform = true
	got, err = s.Insights(t.Context(), 7, InsightsInput{Summaries: true})
	require.NoError(t, err)
	require.Equal(t, Kept, got.WriterChange, "the server's own writer stays")
	require.True(t, got.Summaries)
}
