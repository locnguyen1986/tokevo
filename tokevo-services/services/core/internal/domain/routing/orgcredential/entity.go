package orgcredential

import (
	"context"
	"errors"
	"time"

	domainmodel "tokevo/core/internal/domain/catalog/model"
)

const (
	KindAnthropic = "anthropic"
	KindOpenAI    = "openai"
	KindGoogle    = "google"
)

const (
	StatusActive   = "active"
	StatusDisabled = "disabled"
	StatusInvalid  = "invalid"
)

const (
	AccessVerified = "verified"
	AccessDenied   = "denied"
	AccessUnlisted = "unlisted"
	AccessUnknown  = "unknown"
)

const (
	PrecedenceOrgFirst      = "org_first"
	PrecedenceOrgOnly       = "org_only"
	PrecedencePlatformFirst = "platform_first"
)

const (
	EventCreated       = "created"
	EventTested        = "tested"
	EventRotated       = "rotated"
	EventEnabled       = "enabled"
	EventDisabled      = "disabled"
	EventAutoDisabled  = "auto_disabled"
	EventModelsUpdated = "models_updated"
	EventModelDenied   = "model_denied"
	EventUpdated       = "updated"
	EventDeleted       = "deleted"
)

type Dialect string

const (
	DialectMessages    Dialect = "messages"
	DialectCountTokens Dialect = "count_tokens"
	DialectChat        Dialect = "chat"
	DialectResponses   Dialect = "responses"
)

var (
	ErrFeatureDisabled        = errors.New("orgcredential: bring your own key is not enabled for this organization")
	ErrNotFound               = errors.New("orgcredential: credential not found")
	ErrEncryptionUnconfigured = errors.New("orgcredential: no encryption key is configured for provider credentials")
	ErrKindNotAllowed         = errors.New("orgcredential: this provider kind is not enabled for the organization")
	ErrInvalidInput           = errors.New("orgcredential: invalid input")
	ErrKeyRejected            = errors.New("orgcredential: the provider rejected the key")
	ErrNoServableKey          = errors.New("orgcredential: no organization key can serve this model and fallback is not allowed")
)

type InputError struct{ Message string }

func (e *InputError) Error() string { return e.Message }
func (e *InputError) Unwrap() error { return ErrInvalidInput }

func invalid(msg string) error { return &InputError{Message: msg} }

type Credential struct {
	ID                 int64
	PublicID           string
	OrganizationID     uint
	Kind               string
	Alias              string
	Ciphertext         string
	KeyID              string
	SecretHint         string
	AccountFingerprint string
	AccountLabel       *string
	Status             string
	InvalidReason      *string
	LastErrorCode      *string
	LastErrorAt        *time.Time
	LastUsedAt         *time.Time
	Pinned             bool
	SortOrder          int
	TemplateVersion    *string
	UpstreamHeaders    map[string]string
	CreatedBy          *uint
	UpdatedBy          *uint
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

type Model struct {
	ID              int64
	CredentialID    int64
	OrganizationID  uint
	ModelPublicID   string
	UpstreamModelID string
	Enabled         bool
	Access          string
	AccessDetail    *string
	VerifiedAt      *time.Time
}

type Event struct {
	CredentialID   int64
	OrganizationID uint
	Kind           string
	Detail         string
	ActorUserID    *uint
	CreatedAt      time.Time
}

type Settings struct {
	OrganizationID uint
	Precedence     string
	FeeBPS         int
	AllowFallback  bool
	AllowedKinds   []string
	UpdatedBy      *uint
	UpdatedAt      time.Time
}

func DefaultSettings(orgID uint) Settings {
	return Settings{
		OrganizationID: orgID,
		Precedence:     PrecedenceOrgFirst,
		AllowFallback:  true,
		AllowedKinds:   []string{KindAnthropic, KindOpenAI},
	}
}

func (s Settings) KindAllowed(kind string) bool {
	for _, k := range s.AllowedKinds {
		if k == kind {
			return true
		}
	}
	return false
}

func (s Settings) ForbidsFallback() bool {
	return !s.AllowFallback || s.Precedence == PrecedenceOrgOnly
}

type BudgetSplitLine struct {
	PolicyID      int64
	WindowStart   time.Time
	WindowEnd     time.Time
	UsedCostUSD   string
	OrgKeyCostUSD string
	TokevoCostUSD string
}

type PriceOverride struct {
	OrganizationID uint
	ModelPublicID  string
	Source         string
	DiscountBPS    *int
	Lines          domainmodel.Pricing
	Version        string
	EffectiveFrom  time.Time
	CreatedBy      *uint
}

const (
	PriceSourceList     = "list"
	PriceSourceDiscount = "discount"
	PriceSourceCustom   = "custom"
)

type ListPrice struct {
	ModelPublicID string
	Pricing       domainmodel.Pricing
	TokenLimits   *domainmodel.TokenLimits
}

type RouteCandidate struct {
	Credential Credential
	Model      Model
}

type MemberUsageRow struct {
	UserID         string
	Requests       int64
	ViaKeyRequests int64
	UsageCostUSD   string
	Agent          bool
	AgentName      string
}

type UsageRow struct {
	Source       string
	CredentialID *int64
	Model        string
	Day          time.Time
	Requests     int64
	UsageCostUSD string
	ListCostUSD  string
	ChargedUSD   string
}

type OrgSummary struct {
	OrganizationID   uint
	Name             string
	BYOKEnabled      bool
	Keys             int
	InvalidKeys      int
	Requests7d       int64
	InternalValueUSD string
	FeeBPS           int
	FallbackUSD      string
}

type Repository interface {
	ListCredentials(ctx context.Context, orgID uint) ([]Credential, error)
	GetCredential(ctx context.Context, orgID uint, publicID string) (*Credential, error)
	CreateCredential(ctx context.Context, c *Credential, models []Model) error
	UpdateSettings(ctx context.Context, id int64, in UpdateInput, actor *uint) error
	RotateSecret(ctx context.Context, c *Credential) error
	SoftDeleteCredential(ctx context.Context, orgID uint, id int64) error
	ListForRekey(ctx context.Context, current string, decryptable []string, limit int) ([]Credential, error)
	UpdateCiphertext(ctx context.Context, previous Credential, ciphertext, keyID string) (bool, error)
	ActiveCredentialsAfter(ctx context.Context, afterID int64, limit int) ([]Credential, error)
	PlatformRoutable(ctx context.Context, ids []string) (map[string]bool, error)
	StrictOrganizations(ctx context.Context) ([]uint, error)
	BudgetSplit(ctx context.Context, orgID uint) ([]BudgetSplitLine, error)
	CountCredentials(ctx context.Context, orgID uint) (int64, error)

	ListModels(ctx context.Context, credentialIDs []int64) ([]Model, error)
	ReplaceModels(ctx context.Context, credentialID int64, orgID uint, models []Model) error
	SetModelAccess(ctx context.Context, credentialID int64, modelPublicID, access, detail string) error
	RouteCandidates(ctx context.Context, orgID uint, modelPublicID string) ([]RouteCandidate, error)
	OrgModels(ctx context.Context, orgID uint) ([]RouteCandidate, error)

	MarkInvalid(ctx context.Context, credentialID int64, ciphertext, code, reason string) (bool, error)
	RecordError(ctx context.Context, credentialID int64, code string) error
	TouchUsed(ctx context.Context, credentialID int64, at time.Time) error

	AppendEvent(ctx context.Context, e Event) error
	ListEvents(ctx context.Context, credentialID int64, limit int) ([]Event, error)

	GetSettings(ctx context.Context, orgID uint) (Settings, error)
	UpsertSettings(ctx context.Context, s Settings) error

	CurrentPrices(ctx context.Context, orgID uint) ([]PriceOverride, error)
	CurrentPrice(ctx context.Context, orgID uint, modelPublicID string) (*PriceOverride, error)
	SetPrice(ctx context.Context, p PriceOverride) error
	ClearPrice(ctx context.Context, orgID uint, modelPublicID string) error

	ListPrices(ctx context.Context, modelPublicIDs []string) (map[string]ListPrice, error)
	CatalogIDs(ctx context.Context, ids []string) (map[string]bool, error)

	CredentialRequests(ctx context.Context, orgID uint, since time.Time) (map[int64]int64, error)
	ModelRequests(ctx context.Context, orgID uint, credentialID int64, since time.Time) (map[string]int64, error)
	UsageRows(ctx context.Context, orgID uint, since, until time.Time) ([]UsageRow, error)
	MemberUsage(ctx context.Context, orgID uint, since, until time.Time, limit int) ([]MemberUsageRow, error)
	ModelCost(ctx context.Context, orgID uint, modelPublicID string, since time.Time) (requests int64, listUSD, internalUSD string, err error)

	UserEmails(ctx context.Context, ids []uint) (map[uint]string, error)
	OrgSummaries(ctx context.Context, since time.Time) ([]OrgSummary, error)
}

type Cipher interface {
	Encrypt(plaintext, aad string) (ciphertext, keyID string, err error)
	Decrypt(keyID, ciphertext, aad string) (string, error)
}

type FeatureChecker interface {
	FeatureEnabled(ctx context.Context, orgID uint, key string) (bool, error)
}
