package model

import (
	"context"
	"time"

	"tokevo/core/internal/domain/platform/query"

	decimal "github.com/shopspring/decimal"
)

type SupportedParameters struct {
	Names   []string                    `json:"names"`   // e.g., ["include_reasoning","max_tokens",...]
	Default map[string]*decimal.Decimal `json:"default"` // temperature/top_p/frequency_penalty, null allowed
}

// Architecture metadata.
type Architecture struct {
	Modality         string   `json:"modality"` // "text+image->text"
	InputModalities  []string `json:"input_modalities"`
	OutputModalities []string `json:"output_modalities"`
	Tokenizer        string   `json:"tokenizer"`     // "GPT" / "SentencePiece" / etc.
	InstructType     *string  `json:"instruct_type"` // nullable
}

type ModelCatalogStatus string

const (
	ModelCatalogStatusInit    ModelCatalogStatus = "init"    // default status when creating entry
	ModelCatalogStatusFilled  ModelCatalogStatus = "filled"  // may update from Provider like OpenRouter
	ModelCatalogStatusUpdated ModelCatalogStatus = "updated" // manually updated by admin (cannot be auto-updated anymore
)

type Lifecycle string

const (
	LifecycleDraft   Lifecycle = "draft"
	LifecycleLive    Lifecycle = "live"
	LifecycleRetired Lifecycle = "retired"
)

func (l Lifecycle) Valid() bool {
	switch l {
	case LifecycleDraft, LifecycleLive, LifecycleRetired:
		return true
	}
	return false
}

func CanTransition(from, to Lifecycle) bool {
	switch {
	case from == LifecycleDraft && to == LifecycleLive,
		from == LifecycleLive && to == LifecycleRetired,
		from == LifecycleRetired && to == LifecycleLive:
		return true
	}
	return false
}

type ModelCatalog struct {
	ID                  uint                `json:"id"`
	OrganizationID      uint                `json:"organization_id"`
	PublicID            string              `json:"public_id"`
	ModelDisplayName    string              `json:"model_display_name,omitempty"`
	Description         *string             `json:"description,omitempty"`
	SupportedParameters SupportedParameters `json:"supported_parameters"`
	Architecture        Architecture        `json:"architecture"`
	Tags                []string            `json:"tags,omitempty"`
	Notes               *string             `json:"notes,omitempty"`
	ContextLength       *int                `json:"context_length,omitempty"`
	IsModerated         *bool               `json:"is_moderated,omitempty"`
	Active              *bool               `json:"active,omitempty"`
	Extras              map[string]any      `json:"extras,omitempty"`
	Status              ModelCatalogStatus  `json:"status"`
	Experimental        bool                `json:"experimental"`
	SupportsImages      bool                `json:"supports_images"`
	SupportsEmbeddings  bool                `json:"supports_embeddings"`
	SupportsReasoning   bool                `json:"supports_reasoning"`
	SupportsInstruct    bool                `json:"supports_instruct"`
	SupportsAudio       bool                `json:"supports_audio"`
	SupportsVideo       bool                `json:"supports_video"`
	SupportsTools       bool                `json:"supports_tools"`
	SupportsBrowser     bool                `json:"supports_browser"`
	Family              string              `json:"family,omitempty"`
	Lifecycle           Lifecycle           `json:"lifecycle"`
	LastSyncedAt        *time.Time
	CreatedAt           time.Time `json:"created_at"`
	UpdatedAt           time.Time `json:"updated_at"`
}

func (m *ModelCatalog) Listed() bool {
	return m != nil && (m.Active == nil || *m.Active)
}

type ModelCatalogFilter struct {
	IDs                *[]uint
	PublicID           *string
	IsModerated        *bool
	Active             *bool
	Status             *ModelCatalogStatus
	LastSyncedAfter    *time.Time
	LastSyncedBefore   *time.Time
	Experimental       *bool
	SupportsImages     *bool
	SupportsEmbeddings *bool
	SupportsReasoning  *bool
	SupportsInstruct   *bool
	SupportsAudio      *bool
	SupportsVideo      *bool
	SupportsTools      *bool
	SupportsBrowser    *bool
	Family             *string
}

const (
	ModelCatalogColumnDisplayName         = "model_display_name"
	ModelCatalogColumnDescription         = "description"
	ModelCatalogColumnSupportedParameters = "supported_parameters"
	ModelCatalogColumnArchitecture        = "architecture"
	ModelCatalogColumnTags                = "tags"
	ModelCatalogColumnNotes               = "notes"
	ModelCatalogColumnContextLength       = "context_length"
	ModelCatalogColumnIsModerated         = "is_moderated"
	ModelCatalogColumnStatus              = "status"
	ModelCatalogColumnExtras              = "extras"
	ModelCatalogColumnExperimental        = "experimental"
	ModelCatalogColumnSupportsImages      = "supports_images"
	ModelCatalogColumnSupportsEmbeddings  = "supports_embeddings"
	ModelCatalogColumnSupportsReasoning   = "supports_reasoning"
	ModelCatalogColumnSupportsInstruct    = "supports_instruct"
	ModelCatalogColumnSupportsAudio       = "supports_audio"
	ModelCatalogColumnSupportsVideo       = "supports_video"
	ModelCatalogColumnSupportsTools       = "supports_tools"
	ModelCatalogColumnSupportsBrowser     = "supports_browser"
	ModelCatalogColumnFamily              = "family"
)

var ModelCatalogEditableColumns = []string{
	ModelCatalogColumnDisplayName, ModelCatalogColumnDescription, ModelCatalogColumnSupportedParameters,
	ModelCatalogColumnArchitecture, ModelCatalogColumnTags, ModelCatalogColumnNotes, ModelCatalogColumnContextLength,
	ModelCatalogColumnIsModerated, ModelCatalogColumnStatus, ModelCatalogColumnExtras, ModelCatalogColumnExperimental,
	ModelCatalogColumnSupportsImages, ModelCatalogColumnSupportsEmbeddings,
	ModelCatalogColumnSupportsReasoning, ModelCatalogColumnSupportsInstruct, ModelCatalogColumnSupportsAudio,
	ModelCatalogColumnSupportsVideo, ModelCatalogColumnSupportsTools, ModelCatalogColumnSupportsBrowser,
	ModelCatalogColumnFamily,
}

type ModelCatalogRepository interface {
	Create(ctx context.Context, catalog *ModelCatalog) error
	Update(ctx context.Context, catalog *ModelCatalog) error
	SetPublicID(ctx context.Context, id uint, publicID string) error
	DeleteByID(ctx context.Context, id uint) error
	FindByID(ctx context.Context, id uint) (*ModelCatalog, error)
	FindByPublicID(ctx context.Context, publicID string) (*ModelCatalog, error)
	FindByFilter(ctx context.Context, filter ModelCatalogFilter, p *query.Pagination) ([]*ModelCatalog, error)
	Count(ctx context.Context, filter ModelCatalogFilter) (int64, error)
	BatchUpdateActive(ctx context.Context, filter ModelCatalogFilter, active bool) (int64, error)
	UpdateEditableColumns(ctx context.Context, catalog *ModelCatalog, columns []string) error
	FindByIDs(ctx context.Context, ids []uint) ([]*ModelCatalog, error)
	FindByPublicIDs(ctx context.Context, publicIDs []string) ([]*ModelCatalog, error)
	SetLifecycle(ctx context.Context, id uint, l Lifecycle) error
	LockForUpdate(ctx context.Context, id uint) error
}
