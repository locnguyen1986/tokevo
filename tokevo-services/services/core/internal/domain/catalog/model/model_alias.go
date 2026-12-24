package model

import (
	"context"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog/log"

	"tokevo/contract/utils/platformerrors"
	"tokevo/core/internal/domain/platform/query"
)

type ModelAlias struct {
	ModelPublicID string    `json:"model_public_id"`
	Alias         string    `json:"alias"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
	Shadowed      bool      `json:"shadowed,omitempty"`
}

type ModelAliasRepository interface {
	List(ctx context.Context) ([]*ModelAlias, error)
	FindByAlias(ctx context.Context, alias string) (*ModelAlias, error)
	FindByModelPublicID(ctx context.Context, modelPublicID string) (*ModelAlias, error)
	Upsert(ctx context.Context, alias *ModelAlias) error
	Delete(ctx context.Context, modelPublicID string) error
}

type modelExistence interface {
	Count(ctx context.Context, filter ProviderModelFilter) (int64, error)
	FindByFilter(ctx context.Context, filter ProviderModelFilter, p *query.Pagination) ([]*ProviderModel, error)
}

const MaxModelAliasLength = 160

const VirtualAutoModelID = "tokevo/auto"

var aliasPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._:/-]*(\[[a-z0-9]+\])?$`)

func NormalizeAliasKey(value string) string {
	return strings.ToLower(strings.TrimSpace(value))
}

func ValidateAlias(alias string) error {
	key := NormalizeAliasKey(alias)
	switch {
	case key == "":
		return &ValidationError{Field: "alias", Message: "alias is required"}
	case len(key) > MaxModelAliasLength:
		return &ValidationError{Field: "alias", Message: "alias is too long"}
	case !aliasPattern.MatchString(key):
		return &ValidationError{Field: "alias", Message: "alias must look like a model id: lowercase letters, digits, . _ : / - and at most one trailing [tag]"}
	case key == VirtualAutoModelID:
		return &ValidationError{Field: "alias", Message: "alias cannot be " + VirtualAutoModelID + ": it is the auto-routing virtual model"}
	}
	return nil
}

type ModelAliasService struct {
	repo           ModelAliasRepository
	models         modelExistence
	warnedShadowed sync.Map
	virtual        interface {
		isVirtualID(ctx context.Context, key string) (bool, error)
	}
}

func NewModelAliasService(repo ModelAliasRepository, models ProviderModelRepository) *ModelAliasService {
	return &ModelAliasService{repo: repo, models: models}
}

func newModelAliasServiceWith(repo ModelAliasRepository, models modelExistence) *ModelAliasService {
	return &ModelAliasService{repo: repo, models: models}
}

func (s *ModelAliasService) Set(ctx context.Context, modelPublicID, alias string) (*ModelAlias, error) {
	modelPublicID = strings.TrimSpace(modelPublicID)
	if modelPublicID == "" {
		return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation, "model public id is required", nil, "6f1d3a52-0b7e-4c1a-9a51-2d9e6b1c7f01")
	}
	if err := ValidateAlias(alias); err != nil {
		return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation, err.Error(), err, "6f1d3a52-0b7e-4c1a-9a51-2d9e6b1c7f02")
	}
	key := NormalizeAliasKey(alias)
	if key == NormalizeAliasKey(modelPublicID) {
		return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation, "alias must differ from the model's own id", nil, "6f1d3a52-0b7e-4c1a-9a51-2d9e6b1c7f03")
	}

	targetCount, err := s.models.Count(ctx, ProviderModelFilter{ModelPublicID: &modelPublicID})
	if err != nil {
		return nil, platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to look up the alias target")
	}
	if targetCount == 0 {
		return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeNotFound, "model not found: "+modelPublicID, nil, "6f1d3a52-0b7e-4c1a-9a51-2d9e6b1c7f04")
	}

	clashCount, err := s.models.Count(ctx, ProviderModelFilter{ModelPublicID: &key})
	if err != nil {
		return nil, platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to check the alias against model ids")
	}
	if clashCount > 0 {
		return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeConflict, "alias collides with an existing model id: "+key, nil, "6f1d3a52-0b7e-4c1a-9a51-2d9e6b1c7f05")
	}

	if s.virtual != nil {
		virtual, err := s.virtual.isVirtualID(ctx, key)
		if err != nil {
			return nil, platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to check the alias against virtual models")
		}
		if virtual {
			return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeConflict, "alias collides with a virtual model: "+key, nil, "6f1d3a52-0b7e-4c1a-9a51-2d9e6b1c7f08")
		}
	}

	existing, err := s.repo.FindByAlias(ctx, key)
	if err != nil && !platformerrors.IsErrorType(err, platformerrors.ErrorTypeNotFound) {
		return nil, platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to check the alias for collisions")
	}
	if existing != nil && existing.ModelPublicID != modelPublicID {
		return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeConflict, "alias already points at "+existing.ModelPublicID, nil, "6f1d3a52-0b7e-4c1a-9a51-2d9e6b1c7f06")
	}

	record := &ModelAlias{ModelPublicID: modelPublicID, Alias: key}
	if err := s.repo.Upsert(ctx, record); err != nil {
		return nil, platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to save the model alias")
	}
	return record, nil
}

func (s *ModelAliasService) Clear(ctx context.Context, modelPublicID string) error {
	modelPublicID = strings.TrimSpace(modelPublicID)
	if modelPublicID == "" {
		return platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation, "model public id is required", nil, "6f1d3a52-0b7e-4c1a-9a51-2d9e6b1c7f07")
	}
	return s.repo.Delete(ctx, modelPublicID)
}

func (s *ModelAliasService) Get(ctx context.Context, modelPublicID string) (*ModelAlias, error) {
	return s.repo.FindByModelPublicID(ctx, strings.TrimSpace(modelPublicID))
}

func (s *ModelAliasService) List(ctx context.Context) ([]*ModelAlias, error) {
	aliases, err := s.repo.List(ctx)
	if err != nil {
		return nil, err
	}
	shadowed, err := s.shadowed(ctx, aliases)
	if err != nil {
		return nil, err
	}
	for _, alias := range aliases {
		if alias != nil {
			alias.Shadowed = shadowed[alias.Alias]
		}
	}
	return aliases, nil
}

func (s *ModelAliasService) AliasesByModel(ctx context.Context) (map[string]string, error) {
	aliases, err := s.repo.List(ctx)
	if err != nil {
		return nil, err
	}
	shadowed, err := s.shadowed(ctx, aliases)
	if err != nil {
		return nil, err
	}
	byModel := make(map[string]string, len(aliases))
	for _, alias := range aliases {
		if alias == nil || alias.Alias == "" {
			continue
		}
		if shadowed[alias.Alias] {
			if _, seen := s.warnedShadowed.LoadOrStore(alias.ModelPublicID+" -> "+alias.Alias, struct{}{}); !seen {
				log.Warn().Str("model_public_id", alias.ModelPublicID).Str("alias", alias.Alias).
					Msg("[models] alias is shadowed by a provider model id; listing the model under its id (logged once per process)")
			}
			continue
		}
		byModel[alias.ModelPublicID] = alias.Alias
	}
	return byModel, nil
}

func (s *ModelAliasService) shadowed(ctx context.Context, aliases []*ModelAlias) (map[string]bool, error) {
	ids := make([]string, 0, len(aliases))
	for _, alias := range aliases {
		if alias != nil && alias.Alias != "" {
			ids = append(ids, alias.Alias)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := s.models.FindByFilter(ctx, ProviderModelFilter{ModelPublicIDs: &ids}, nil)
	if err != nil {
		return nil, platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to check aliases against model ids")
	}
	out := make(map[string]bool, len(rows))
	for _, row := range rows {
		if row != nil {
			out[row.ModelPublicID] = true
		}
	}
	return out, nil
}

func (s *ModelAliasService) Resolve(ctx context.Context, requested string) (string, bool, error) {
	key := NormalizeAliasKey(requested)
	if key == "" {
		return "", false, nil
	}
	alias, err := s.repo.FindByAlias(ctx, key)
	if err != nil {
		if platformerrors.IsErrorType(err, platformerrors.ErrorTypeNotFound) {
			return "", false, nil
		}
		return "", false, err
	}
	if alias == nil || alias.ModelPublicID == "" {
		return "", false, nil
	}
	return alias.ModelPublicID, true, nil
}
