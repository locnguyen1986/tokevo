package model

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"tokevo/contract/utils/platformerrors"
	"tokevo/core/internal/domain/platform/query"
)

type memVirtualRepo struct {
	rows  map[string]*VirtualModel
	lists int
	fail  bool
}

func newMemVirtualRepo() *memVirtualRepo { return &memVirtualRepo{rows: map[string]*VirtualModel{}} }

func (r *memVirtualRepo) List(context.Context) ([]*VirtualModel, error) {
	r.lists++
	if r.fail {
		return nil, errors.New("db down")
	}
	out := []*VirtualModel{}
	for _, vm := range r.rows {
		c := *vm
		out = append(out, &c)
	}
	return out, nil
}
func (r *memVirtualRepo) FindByPublicID(ctx context.Context, id string) (*VirtualModel, error) {
	if vm, ok := r.rows[id]; ok {
		c := *vm
		return &c, nil
	}
	return nil, platformerrors.NewError(ctx, platformerrors.LayerRepository, platformerrors.ErrorTypeNotFound, "virtual model not found", nil, "t")
}
func (r *memVirtualRepo) Create(_ context.Context, vm *VirtualModel) error {
	c := *vm
	r.rows[vm.PublicID] = &c
	return nil
}
func (r *memVirtualRepo) Update(_ context.Context, vm *VirtualModel) error {
	c := *vm
	r.rows[vm.PublicID] = &c
	return nil
}
func (r *memVirtualRepo) Delete(ctx context.Context, id string) error {
	if _, ok := r.rows[id]; !ok {
		return platformerrors.NewError(ctx, platformerrors.LayerRepository, platformerrors.ErrorTypeNotFound, "virtual model not found", nil, "t")
	}
	delete(r.rows, id)
	return nil
}

type catalogModels map[string]bool

func (m catalogModels) Count(_ context.Context, f ProviderModelFilter) (int64, error) {
	if f.ModelPublicID != nil && m[*f.ModelPublicID] {
		return 1, nil
	}
	return 0, nil
}
func (m catalogModels) FindByFilter(context.Context, ProviderModelFilter, *query.Pagination) ([]*ProviderModel, error) {
	return nil, nil
}

func newTestVirtualService() (*VirtualModelService, *memVirtualRepo) {
	repo := newMemVirtualRepo()
	s := newVirtualModelServiceWith(repo, catalogModels{
		"anthropic/claude-opus-5-5": true, "anthropic/claude-sonnet-5-5": true, "google/gemini-x": true,
	}, nil)
	return s, repo
}

func isType(err error, t platformerrors.ErrorType) bool { return platformerrors.IsErrorType(err, t) }

func TestCreateVirtualModelAppliesDefaults(t *testing.T) {
	s, _ := newTestVirtualService()
	vm, err := s.Create(context.Background(), VirtualModelInput{
		PublicID:   " Acme/High ",
		Candidates: []string{"anthropic/claude-opus-5-5", "anthropic/claude-sonnet-5-5"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if vm.PublicID != "acme/high" || !vm.Enabled || vm.MaxAttempts != 2 {
		t.Fatalf("defaults: %+v", vm)
	}
	if len(vm.FallbackOn) != len(DefaultVirtualModelFallbackOn) || !vm.FallsBackOn(529) || vm.FallsBackOn(400) {
		t.Fatalf("default fallback set: %v", vm.FallbackOn)
	}
}

func TestCreateVirtualModelRefuses(t *testing.T) {
	cases := map[string]VirtualModelInput{
		"no namespace":     {PublicID: "high", Candidates: []string{"anthropic/claude-opus-5-5"}},
		"auto":             {PublicID: "tokevo/auto", Candidates: []string{"anthropic/claude-opus-5-5"}},
		"no candidates":    {PublicID: "acme/x"},
		"unknown model":    {PublicID: "acme/x", Candidates: []string{"anthropic/claude-imaginary"}},
		"duplicate":        {PublicID: "acme/x", Candidates: []string{"google/gemini-x", "google/gemini-x"}},
		"auto candidate":   {PublicID: "acme/x", Candidates: []string{"tokevo/auto"}},
		"400 fallback":     {PublicID: "acme/x", Candidates: []string{"google/gemini-x"}, FallbackOn: []int{400}},
		"too many attempt": {PublicID: "acme/x", Candidates: []string{"google/gemini-x"}, MaxAttempts: 9},
		"nine candidates":  {PublicID: "acme/x", Candidates: []string{"a/1", "a/2", "a/3", "a/4", "a/5", "a/6", "a/7", "a/8", "a/9"}},
	}
	for name, in := range cases {
		t.Run(name, func(t *testing.T) {
			s, _ := newTestVirtualService()
			if _, err := s.Create(context.Background(), in); !isType(err, platformerrors.ErrorTypeValidation) {
				t.Fatalf("want a validation error, got %v", err)
			}
		})
	}
}

func TestVirtualModelIDMustNotCollide(t *testing.T) {
	s, _ := newTestVirtualService()
	ctx := context.Background()
	if _, err := s.Create(ctx, VirtualModelInput{PublicID: "google/gemini-x", Candidates: []string{"anthropic/claude-opus-5-5"}}); !isType(err, platformerrors.ErrorTypeConflict) {
		t.Fatalf("an id that is a catalog model must conflict: %v", err)
	}
	if _, err := s.Create(ctx, VirtualModelInput{PublicID: "acme/high", Candidates: []string{"google/gemini-x"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, VirtualModelInput{PublicID: "acme/high", Candidates: []string{"google/gemini-x"}}); !isType(err, platformerrors.ErrorTypeConflict) {
		t.Fatalf("a second virtual model with the same id must conflict: %v", err)
	}
	_, err := s.Create(ctx, VirtualModelInput{PublicID: "acme/low", Candidates: []string{"acme/high"}})
	if !isType(err, platformerrors.ErrorTypeValidation) || !strings.Contains(err.Error(), "virtual") {
		t.Fatalf("a virtual candidate must be refused: %v", err)
	}
}

func TestAliasCannotTakeAVirtualModelID(t *testing.T) {
	s, _ := newTestVirtualService()
	ctx := context.Background()
	if _, err := s.Create(ctx, VirtualModelInput{PublicID: "acme/high", Candidates: []string{"google/gemini-x"}}); err != nil {
		t.Fatal(err)
	}
	aliases := newModelAliasServiceWith(newFakeAliasRepo(), catalogModels{"google/gemini-x": true})
	aliases.virtual = s
	if _, err := aliases.Set(ctx, "google/gemini-x", "acme/high"); !isType(err, platformerrors.ErrorTypeConflict) {
		t.Fatalf("an alias equal to a virtual model id must conflict: %v", err)
	}
}

func TestLookupServesEnabledModelsFromACachedSnapshot(t *testing.T) {
	s, repo := newTestVirtualService()
	ctx := context.Background()
	off := false
	if _, err := s.Create(ctx, VirtualModelInput{PublicID: "acme/high", Candidates: []string{"google/gemini-x"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, VirtualModelInput{PublicID: "acme/off", Enabled: &off, Candidates: []string{"google/gemini-x"}}); err != nil {
		t.Fatal(err)
	}
	if vm, ok := s.Lookup(ctx, "ACME/HIGH"); !ok || vm.PublicID != "acme/high" {
		t.Fatalf("lookup is case-insensitive: %v %v", vm, ok)
	}
	if _, ok := s.Lookup(ctx, "acme/off"); ok {
		t.Fatal("a disabled virtual model is not served")
	}
	if _, ok := s.Lookup(ctx, "claude-opus"); ok {
		t.Fatal("an id without a slash is never virtual")
	}
	lists := repo.lists
	s.Lookup(ctx, "acme/high")
	if repo.lists != lists {
		t.Fatal("a fresh snapshot must be served without a database read")
	}
	repo.fail = true
	s.now = func() time.Time { return time.Now().Add(time.Hour) }
	if _, ok := s.Lookup(ctx, "acme/high"); !ok {
		t.Fatal("a database blip must not turn a virtual model into a 404")
	}
}

func TestUpdateKeepsTheIDAndDeleteStopsServing(t *testing.T) {
	s, _ := newTestVirtualService()
	ctx := context.Background()
	if _, err := s.Create(ctx, VirtualModelInput{PublicID: "acme/high", Candidates: []string{"google/gemini-x"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Update(ctx, "acme/high", VirtualModelInput{PublicID: "acme/other", Candidates: []string{"google/gemini-x"}}); !isType(err, platformerrors.ErrorTypeValidation) {
		t.Fatalf("the id cannot change: %v", err)
	}
	vm, err := s.Update(ctx, "acme/high", VirtualModelInput{Candidates: []string{"anthropic/claude-sonnet-5-5", "google/gemini-x"}, FallbackOn: []int{503, 429, 503}})
	if err != nil {
		t.Fatal(err)
	}
	if vm.Candidates[0] != "anthropic/claude-sonnet-5-5" || len(vm.FallbackOn) != 2 || vm.FallbackOn[0] != 429 {
		t.Fatalf("updated: %+v", vm)
	}
	if got, ok := s.Lookup(ctx, "acme/high"); !ok || got.Candidates[0] != "anthropic/claude-sonnet-5-5" {
		t.Fatalf("a write here is served at once: %+v", got)
	}
	if err := s.Delete(ctx, "acme/high"); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Lookup(ctx, "acme/high"); ok {
		t.Fatal("a deleted virtual model is not served")
	}
}

func TestAJudgeNeedsAPanelOfCatalogModels(t *testing.T) {
	ctx := context.Background()
	s, _ := newTestVirtualService()
	opus, sonnet, gemini := "anthropic/claude-opus-5-5", "anthropic/claude-sonnet-5-5", "google/gemini-x"
	vm, err := s.Create(ctx, VirtualModelInput{PublicID: "acme/fused", Candidates: []string{sonnet, gemini}, Judge: " " + opus + " "})
	if err != nil || !vm.Fuses() || vm.Judge != opus {
		t.Fatalf("%+v %v", vm, err)
	}
	if _, err := s.Create(ctx, VirtualModelInput{PublicID: "acme/self", Candidates: []string{sonnet, gemini}, Judge: gemini}); err != nil {
		t.Errorf("a panel model may judge: %v", err)
	}
	for name, in := range map[string]VirtualModelInput{
		"one candidate": {Candidates: []string{sonnet}, Judge: opus},
		"five":          {Candidates: []string{sonnet, gemini, opus, "a/b", "c/d"}, Judge: opus},
		"unknown judge": {Candidates: []string{sonnet, gemini}, Judge: "acme/none"},
		"virtual judge": {Candidates: []string{sonnet, gemini}, Judge: "acme/fused"},
		"auto judge":    {Candidates: []string{sonnet, gemini}, Judge: VirtualAutoModelID},
	} {
		in.PublicID = "acme/other"
		if _, err := s.Create(ctx, in); !isType(err, platformerrors.ErrorTypeValidation) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
