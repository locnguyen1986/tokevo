package model

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rs/zerolog/log"

	"tokevo/contract/utils/platformerrors"
)

type VirtualModel struct {
	ID          int64     `json:"-"`
	PublicID    string    `json:"id"`
	DisplayName string    `json:"display_name"`
	Description string    `json:"description"`
	Enabled     bool      `json:"enabled"`
	Candidates  []string  `json:"candidates"`
	FallbackOn  []int     `json:"fallback_on"`
	MaxAttempts int       `json:"max_attempts"`
	Judge       string    `json:"judge,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func (vm *VirtualModel) Fuses() bool { return vm != nil && vm.Judge != "" }

const (
	MaxVirtualModelCandidates = 8
	MinFusionCandidates       = 2
	MaxFusionCandidates       = 4
	MaxVirtualModelIDLength   = 128
	MaxVirtualModelNameLength = 160
	MaxVirtualModelDescLength = 1000
)

var DefaultVirtualModelFallbackOn = []int{429, 500, 502, 503, 504, 529}

var allowedVirtualModelFallbackOn = map[int]bool{
	401: true, 403: true, 404: true, 429: true,
	500: true, 502: true, 503: true, 504: true, 529: true,
}

var virtualModelIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*/[a-z0-9][a-z0-9._/-]*$`)

func NormalizeVirtualModelID(value string) string {
	return strings.ToLower(strings.TrimSpace(value))
}

type VirtualModelInput struct {
	PublicID    string
	DisplayName string
	Description string
	Enabled     *bool
	Candidates  []string
	FallbackOn  []int
	MaxAttempts int
	Judge       string
}

type VirtualModelRepository interface {
	List(ctx context.Context) ([]*VirtualModel, error)
	FindByPublicID(ctx context.Context, publicID string) (*VirtualModel, error)
	Create(ctx context.Context, vm *VirtualModel) error
	Update(ctx context.Context, vm *VirtualModel) error
	Delete(ctx context.Context, publicID string) error
}

const virtualModelCacheTTL = 30 * time.Second

type VirtualModelService struct {
	repo    VirtualModelRepository
	models  modelExistence
	aliases ModelAliasRepository

	mu       sync.Mutex
	snapshot map[string]*VirtualModel
	loadedAt time.Time
	version  atomic.Uint64
	loadedV  uint64
	now      func() time.Time
}

func NewVirtualModelService(repo VirtualModelRepository, models ProviderModelRepository, aliases *ModelAliasService) *VirtualModelService {
	var aliasRepo ModelAliasRepository
	if aliases != nil {
		aliasRepo = aliases.repo
	}
	s := newVirtualModelServiceWith(repo, models, aliasRepo)
	if aliases != nil {
		aliases.virtual = s
	}
	return s
}

func newVirtualModelServiceWith(repo VirtualModelRepository, models modelExistence, aliases ModelAliasRepository) *VirtualModelService {
	return &VirtualModelService{repo: repo, models: models, aliases: aliases, now: time.Now}
}

func (s *VirtualModelService) List(ctx context.Context) ([]*VirtualModel, error) {
	return s.repo.List(ctx)
}

func (s *VirtualModelService) Get(ctx context.Context, publicID string) (*VirtualModel, error) {
	return s.repo.FindByPublicID(ctx, NormalizeVirtualModelID(publicID))
}

func (s *VirtualModelService) Create(ctx context.Context, in VirtualModelInput) (*VirtualModel, error) {
	vm, err := s.validate(ctx, in, "")
	if err != nil {
		return nil, err
	}
	if existing, err := s.repo.FindByPublicID(ctx, vm.PublicID); err == nil && existing != nil {
		return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeConflict, "virtual model already exists: "+vm.PublicID, nil, "3c1f0a6e-8d24-4b7a-9e51-7a0d2c4b9e01")
	} else if err != nil && !platformerrors.IsErrorType(err, platformerrors.ErrorTypeNotFound) {
		return nil, platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to check the virtual model id")
	}
	if err := s.repo.Create(ctx, vm); err != nil {
		return nil, platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to save the virtual model")
	}
	s.invalidate()
	return vm, nil
}

func (s *VirtualModelService) Update(ctx context.Context, publicID string, in VirtualModelInput) (*VirtualModel, error) {
	key := NormalizeVirtualModelID(publicID)
	existing, err := s.repo.FindByPublicID(ctx, key)
	if err != nil {
		return nil, err
	}
	if in.PublicID != "" && NormalizeVirtualModelID(in.PublicID) != key {
		return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation, "a virtual model's id cannot change; create a new one instead", nil, "3c1f0a6e-8d24-4b7a-9e51-7a0d2c4b9e02")
	}
	in.PublicID = key
	vm, err := s.validate(ctx, in, key)
	if err != nil {
		return nil, err
	}
	vm.ID, vm.CreatedAt = existing.ID, existing.CreatedAt
	if err := s.repo.Update(ctx, vm); err != nil {
		return nil, platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to save the virtual model")
	}
	s.invalidate()
	return vm, nil
}

func (s *VirtualModelService) Delete(ctx context.Context, publicID string) error {
	if err := s.repo.Delete(ctx, NormalizeVirtualModelID(publicID)); err != nil {
		return err
	}
	s.invalidate()
	return nil
}

func (s *VirtualModelService) Lookup(ctx context.Context, requested string) (*VirtualModel, bool) {
	if s == nil {
		return nil, false
	}
	key := NormalizeVirtualModelID(requested)
	if key == "" || !strings.Contains(key, "/") {
		return nil, false
	}
	snap := s.current(ctx)
	vm, ok := snap[key]
	if !ok || !vm.Enabled {
		return nil, false
	}
	return vm, true
}

func (s *VirtualModelService) Enabled(ctx context.Context) []*VirtualModel {
	if s == nil {
		return nil
	}
	snap := s.current(ctx)
	out := make([]*VirtualModel, 0, len(snap))
	for _, vm := range snap {
		if vm.Enabled {
			out = append(out, vm)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].PublicID < out[j].PublicID })
	return out
}

func (s *VirtualModelService) isVirtualID(ctx context.Context, key string) (bool, error) {
	_, err := s.repo.FindByPublicID(ctx, key)
	if err == nil {
		return true, nil
	}
	if platformerrors.IsErrorType(err, platformerrors.ErrorTypeNotFound) {
		return false, nil
	}
	return false, err
}

func (s *VirtualModelService) invalidate() { s.version.Add(1) }

func (s *VirtualModelService) current(ctx context.Context) map[string]*VirtualModel {
	s.mu.Lock()
	defer s.mu.Unlock()
	v := s.version.Load()
	if s.snapshot != nil && v == s.loadedV && s.now().Sub(s.loadedAt) < virtualModelCacheTTL {
		return s.snapshot
	}
	rows, err := s.repo.List(ctx)
	if err != nil {
		log.Warn().Err(err).Msg("[virtual-models] refresh failed; keeping the last snapshot")
		if s.snapshot == nil {
			return map[string]*VirtualModel{}
		}
		s.loadedAt = s.now().Add(-virtualModelCacheTTL + 5*time.Second)
		return s.snapshot
	}
	snap := make(map[string]*VirtualModel, len(rows))
	for _, vm := range rows {
		if vm != nil {
			snap[vm.PublicID] = vm
		}
	}
	s.snapshot, s.loadedAt, s.loadedV = snap, s.now(), v
	return snap
}

func (s *VirtualModelService) validate(ctx context.Context, in VirtualModelInput, self string) (*VirtualModel, error) {
	fail := func(msg, uuid string) (*VirtualModel, error) {
		return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation, msg, nil, uuid)
	}
	id := NormalizeVirtualModelID(in.PublicID)
	switch {
	case id == "":
		return fail("id is required", "3c1f0a6e-8d24-4b7a-9e51-7a0d2c4b9e03")
	case len(id) > MaxVirtualModelIDLength:
		return fail(fmt.Sprintf("id is longer than %d characters", MaxVirtualModelIDLength), "3c1f0a6e-8d24-4b7a-9e51-7a0d2c4b9e04")
	case !virtualModelIDPattern.MatchString(id):
		return fail("id must look like a model id with a namespace, for example acme/high: lowercase letters, digits, . _ - and /", "3c1f0a6e-8d24-4b7a-9e51-7a0d2c4b9e05")
	case id == VirtualAutoModelID:
		return fail("id cannot be "+VirtualAutoModelID+": it is the auto-routing virtual model", "3c1f0a6e-8d24-4b7a-9e51-7a0d2c4b9e06")
	}
	name := strings.TrimSpace(in.DisplayName)
	if len(name) > MaxVirtualModelNameLength {
		return fail(fmt.Sprintf("display_name is longer than %d characters", MaxVirtualModelNameLength), "3c1f0a6e-8d24-4b7a-9e51-7a0d2c4b9e07")
	}
	desc := strings.TrimSpace(in.Description)
	if len(desc) > MaxVirtualModelDescLength {
		return fail(fmt.Sprintf("description is longer than %d characters", MaxVirtualModelDescLength), "3c1f0a6e-8d24-4b7a-9e51-7a0d2c4b9e08")
	}

	if len(in.Candidates) == 0 {
		return fail("at least one candidate model is required", "3c1f0a6e-8d24-4b7a-9e51-7a0d2c4b9e09")
	}
	if len(in.Candidates) > MaxVirtualModelCandidates {
		return fail(fmt.Sprintf("at most %d candidate models are allowed", MaxVirtualModelCandidates), "3c1f0a6e-8d24-4b7a-9e51-7a0d2c4b9e10")
	}
	judge := strings.TrimSpace(in.Judge)
	if judge != "" && (len(in.Candidates) < MinFusionCandidates || len(in.Candidates) > MaxFusionCandidates) {
		return fail(fmt.Sprintf("with a judge, %d to %d candidate models are needed", MinFusionCandidates, MaxFusionCandidates), "3c1f0a6e-8d24-4b7a-9e51-7a0d2c4b9e20")
	}
	candidates := make([]string, 0, len(in.Candidates))
	seen := map[string]bool{}
	for _, raw := range in.Candidates {
		c := strings.TrimSpace(raw)
		if c == "" {
			return fail("a candidate model id is empty", "3c1f0a6e-8d24-4b7a-9e51-7a0d2c4b9e11")
		}
		if seen[c] {
			return fail("candidate "+c+" is listed twice", "3c1f0a6e-8d24-4b7a-9e51-7a0d2c4b9e12")
		}
		seen[c] = true
		if err := s.requireCatalogModel(ctx, id, "candidate", c); err != nil {
			return nil, err
		}
		candidates = append(candidates, c)
	}
	if judge != "" && !seen[judge] {
		if err := s.requireCatalogModel(ctx, id, "judge", judge); err != nil {
			return nil, err
		}
	}

	fallbackOn := in.FallbackOn
	if len(fallbackOn) == 0 {
		fallbackOn = DefaultVirtualModelFallbackOn
	}
	statuses := make([]int, 0, len(fallbackOn))
	seenStatus := map[int]bool{}
	for _, st := range fallbackOn {
		if !allowedVirtualModelFallbackOn[st] {
			return fail(fmt.Sprintf("fallback_on cannot include %d: allowed are 401, 403, 404, 429, 500, 502, 503, 504 and 529", st), "3c1f0a6e-8d24-4b7a-9e51-7a0d2c4b9e16")
		}
		if !seenStatus[st] {
			seenStatus[st] = true
			statuses = append(statuses, st)
		}
	}
	sort.Ints(statuses)

	maxAttempts := in.MaxAttempts
	if maxAttempts == 0 {
		maxAttempts = len(candidates)
	}
	if maxAttempts < 1 || maxAttempts > MaxVirtualModelCandidates {
		return fail(fmt.Sprintf("max_attempts must be between 1 and %d", MaxVirtualModelCandidates), "3c1f0a6e-8d24-4b7a-9e51-7a0d2c4b9e17")
	}

	if id != self {
		if s.models != nil {
			n, err := s.models.Count(ctx, ProviderModelFilter{ModelPublicID: &id})
			if err != nil {
				return nil, platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to check the id against model ids")
			}
			if n > 0 {
				return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeConflict, "id collides with a catalog model: "+id, nil, "3c1f0a6e-8d24-4b7a-9e51-7a0d2c4b9e18")
			}
		}
		if s.aliases != nil {
			if a, err := s.aliases.FindByAlias(ctx, id); err == nil && a != nil {
				return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeConflict, "id collides with the alias of "+a.ModelPublicID, nil, "3c1f0a6e-8d24-4b7a-9e51-7a0d2c4b9e19")
			} else if err != nil && !platformerrors.IsErrorType(err, platformerrors.ErrorTypeNotFound) {
				return nil, platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to check the id against aliases")
			}
		}
	}

	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	return &VirtualModel{
		PublicID:    id,
		DisplayName: name,
		Description: desc,
		Enabled:     enabled,
		Candidates:  candidates,
		FallbackOn:  statuses,
		MaxAttempts: maxAttempts,
		Judge:       judge,
	}, nil
}

func (vm *VirtualModel) FallsBackOn(status int) bool {
	if vm == nil {
		return false
	}
	for _, st := range vm.FallbackOn {
		if st == status {
			return true
		}
	}
	return false
}

func (s *VirtualModelService) requireCatalogModel(ctx context.Context, self, part, modelID string) error {
	invalid := func(msg, uuid string) error {
		return platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation, part+" "+modelID+msg, nil, uuid)
	}
	key := NormalizeVirtualModelID(modelID)
	if key == self || modelID == VirtualAutoModelID {
		return invalid(" is a virtual model; only catalog models can be named", "3c1f0a6e-8d24-4b7a-9e51-7a0d2c4b9e13")
	}
	virtual, err := s.isVirtualID(ctx, key)
	if err != nil {
		return platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to check "+part+" "+modelID)
	}
	if virtual {
		return invalid(" is a virtual model; only catalog models can be named", "3c1f0a6e-8d24-4b7a-9e51-7a0d2c4b9e15")
	}
	if s.models == nil {
		return nil
	}
	n, err := s.models.Count(ctx, ProviderModelFilter{ModelPublicID: &modelID})
	if err != nil {
		return platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to look up "+part+" "+modelID)
	}
	if n == 0 {
		return invalid(" is not a catalog model", "3c1f0a6e-8d24-4b7a-9e51-7a0d2c4b9e14")
	}
	return nil
}
