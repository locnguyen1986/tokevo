package application

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"tokevo/auth/internal/domain/apikey"
	"tokevo/auth/internal/domain/identity"
	"tokevo/auth/internal/domain/orgprovisioning"
	"tokevo/contract/billingcontract"
)

type APIKeyRepository interface {
	CreateAPIKey(ctx context.Context, key apikey.Key) (apikey.Key, error)
	ListAPIKeys(ctx context.Context, userID int64, includeSystem bool) ([]apikey.Key, error)
	ListAPIKeysByIDs(ctx context.Context, userID int64, ids []string) ([]apikey.Key, error)
	FindAPIKeyByID(ctx context.Context, id string) (apikey.Key, bool, error)
	FindActiveSystemAPIKey(ctx context.Context, userID int64) (apikey.Key, bool, error)
	RevokeAPIKey(ctx context.Context, id string, revokedAt time.Time) error
	SetAPIKeyDisabled(ctx context.Context, id string, disabled bool) (apikey.Key, bool, error)
	HardDeleteAPIKey(ctx context.Context, id string) error
}

type APIKeyService struct {
	issuanceLimits       apikey.IssuanceLimits
	repo                 APIKeyRepository
	defaultTTL           time.Duration
	maxTTL               time.Duration
	keyPrefix            string
	provisioningDeadline time.Duration
	provisioningEnabled  bool
	bindingDeadline      *time.Time
}

type APIKeyConfig struct {
	IssuanceLimits apikey.IssuanceLimits
	DefaultTTL     time.Duration
	MaxTTL         time.Duration
	KeyPrefix      string

	ProvisioningDeadline time.Duration

	ProvisioningEnabled bool

	BindingDeadline *time.Time
}

type CreatedAPIKey struct {
	Key    apikey.Key
	Secret string

	Intent *orgprovisioning.Intent
}

func NewAPIKeyService(repo APIKeyRepository, cfg APIKeyConfig) *APIKeyService {
	defaultTTL := cfg.DefaultTTL
	if defaultTTL <= 0 {
		defaultTTL = 90 * 24 * time.Hour
	}
	maxTTL := cfg.MaxTTL
	if maxTTL <= 0 {
		maxTTL = defaultTTL
	}
	prefix := strings.TrimSpace(cfg.KeyPrefix)
	if prefix == "" {
		prefix = "sk_live"
	}
	provisioningDeadline := cfg.ProvisioningDeadline
	if provisioningDeadline <= 0 {
		provisioningDeadline = billingcontract.DefaultProvisioningDeadlineSeconds * time.Second
	}
	return &APIKeyService{
		repo:                 repo,
		issuanceLimits:       cfg.IssuanceLimits.Defaults(),
		defaultTTL:           defaultTTL,
		maxTTL:               maxTTL,
		keyPrefix:            prefix,
		provisioningDeadline: provisioningDeadline,
		provisioningEnabled:  cfg.ProvisioningEnabled,
		bindingDeadline:      cfg.BindingDeadline,
	}
}

type CreateAPIKeyInput struct {
	InstallationID string
	ClientName     string
	ReplaceKeyID   string
	DefaultTeamID  int64
	User           identity.User
	Name           string
	TTL            time.Duration
	Source         string
	IsSystem       bool
	Kind           apikey.Kind

	OrganizationID int64

	AgentType  string
	AgentLabel string

	AllowedIPs []string
}

func (s *APIKeyService) IsDefaultTeamMember(ctx context.Context, userID, orgID, teamID int64) (bool, error) {
	if s == nil || teamID <= 0 || orgID <= 0 {
		return false, nil
	}
	membership, ok := s.repo.(interface {
		IsDefaultTeamMember(context.Context, int64, int64, int64) (bool, error)
	})
	if !ok {
		return false, nil
	}
	return membership.IsDefaultTeamMember(ctx, userID, orgID, teamID)
}

func (s *APIKeyService) Create(ctx context.Context, in CreateAPIKeyInput) (CreatedAPIKey, error) {
	if s == nil || s.repo == nil {
		return CreatedAPIKey{}, ErrAuthDisabled
	}
	if in.User.ID == 0 {
		return CreatedAPIKey{}, fmt.Errorf("%w: user is required", apikey.ErrInvalidRequest)
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return CreatedAPIKey{}, fmt.Errorf("%w: name is required", apikey.ErrInvalidRequest)
	}
	source := in.Source
	if source == "" {
		source = apikey.SourceManual
	}
	if in.IsSystem {
		source = apikey.SourceSystem
	}
	if source != apikey.SourceCLI && source != apikey.SourceManual && source != apikey.SourceSystem && source != apikey.SourceKeycloak {
		return CreatedAPIKey{}, apikey.ErrInvalidRequest
	}
	if err := apikey.ValidateInstallation(source, in.InstallationID, in.ClientName, in.ReplaceKeyID); err != nil {
		return CreatedAPIKey{}, err
	}
	kind, err := apikey.NormalizeKind(string(in.Kind))
	if err != nil {
		return CreatedAPIKey{}, err
	}
	agentType, agentLabel, agentKey, err := normalizeAgent(in.AgentType, in.AgentLabel)
	if err != nil {
		return CreatedAPIKey{}, err
	}
	if agentType != "" && kind == apikey.KindManagement {
		return CreatedAPIKey{}, apikey.ErrAgentNotApplicable
	}
	allowedIPs, err := apikey.NormalizeAllowedIPs(in.AllowedIPs)
	if err != nil {
		return CreatedAPIKey{}, err
	}
	if in.DefaultTeamID < 0 || (in.DefaultTeamID > 0 && (in.OrganizationID <= 0 || kind != apikey.KindInference)) {
		return CreatedAPIKey{}, fmt.Errorf("%w: default_team_id requires an explicit organization and an inference key", apikey.ErrInvalidRequest)
	}
	if in.DefaultTeamID > 0 {
		allowed, err := s.IsDefaultTeamMember(ctx, in.User.ID, in.OrganizationID, in.DefaultTeamID)
		if err != nil {
			return CreatedAPIKey{}, err
		}
		if !allowed {
			return CreatedAPIKey{}, apikey.ErrDefaultTeamUnavailable
		}
	}
	bound, err := s.resolveBinding(ctx, in)
	if err != nil {
		return CreatedAPIKey{}, err
	}
	ttl := s.defaultTTL
	if in.TTL > 0 && in.TTL <= s.maxTTL {
		ttl = in.TTL
	} else if in.TTL > s.maxTTL {
		ttl = s.maxTTL
	}
	secret, err := s.generateSecret()
	if err != nil {
		return CreatedAPIKey{}, err
	}
	suffix := ""
	if len(secret) >= 4 {
		suffix = secret[len(secret)-4:]
	}
	now := time.Now().UTC()
	key, err := s.insertKey(ctx, bound, apikey.Key{
		InstallationID:       strings.ToLower(in.InstallationID),
		ClientName:           in.ClientName,
		ReplaceKeyID:         in.ReplaceKeyID,
		IssuanceLimits:       s.issuanceLimits,
		UserID:               in.User.ID,
		OrganizationID:       bound.OrganizationID,
		DefaultTeamID:        in.DefaultTeamID,
		Name:                 name,
		Prefix:               s.keyPrefix,
		Suffix:               suffix,
		Hash:                 apikey.Hash(secret),
		Source:               source,
		Kind:                 kind,
		IsSystem:             in.IsSystem,
		ExpiresAt:            now.Add(ttl),
		CreatedAt:            now,
		UpdatedAt:            now,
		BillingSubjectID:     bound.Subject,
		ProvisioningIntentID: bound.IntentID,
		AgentType:            agentType,
		AgentLabel:           agentLabel,
		AgentID:              agentKey,
		AllowedIPs:           allowedIPs,
	})
	if err != nil {
		return CreatedAPIKey{}, err
	}
	return CreatedAPIKey{Key: key, Secret: secret, Intent: bound.Intent}, nil
}

func (s *APIKeyService) insertKey(ctx context.Context, bound binding, key apikey.Key) (apikey.Key, error) {
	if !bound.VerifyOwnerView {
		return s.repo.CreateAPIKey(ctx, key)
	}
	repo, ok := s.repo.(OrgBindingRepository)
	if !ok {
		return apikey.Key{}, ErrOrgBindingUnsupported
	}
	return repo.CreateAPIKeyVerifyingOwnerView(ctx, key)
}

func (s *APIKeyService) GetOrCreateSystem(ctx context.Context, user identity.User, ttl time.Duration) (CreatedAPIKey, error) {
	if s == nil || s.repo == nil {
		return CreatedAPIKey{}, ErrAuthDisabled
	}
	if existing, ok, err := s.repo.FindActiveSystemAPIKey(ctx, user.ID); err != nil {
		return CreatedAPIKey{}, err
	} else if ok {
		return CreatedAPIKey{Key: existing}, nil
	}
	name := fmt.Sprintf("system-key-%d", time.Now().UnixNano())
	return s.Create(ctx, CreateAPIKeyInput{
		User:     user,
		Name:     name,
		TTL:      ttl,
		Source:   apikey.SourceSystem,
		IsSystem: true,
		Kind:     apikey.KindInference,
	})
}

func (s *APIKeyService) List(ctx context.Context, userID int64, includeSystem bool) ([]apikey.Key, error) {
	if s == nil || s.repo == nil {
		return nil, ErrAuthDisabled
	}
	return s.repo.ListAPIKeys(ctx, userID, includeSystem)
}

func (s *APIKeyService) ListByIDs(ctx context.Context, userID int64, ids []string) ([]apikey.Key, error) {
	if s == nil || s.repo == nil {
		return nil, ErrAuthDisabled
	}
	if len(ids) == 0 {
		return []apikey.Key{}, nil
	}
	return s.repo.ListAPIKeysByIDs(ctx, userID, ids)
}

func (s *APIKeyService) Revoke(ctx context.Context, user identity.User, keyID string) error {
	key, err := s.findOwnedKey(ctx, user, keyID)
	if err != nil {
		return err
	}
	return s.repo.RevokeAPIKey(ctx, key.ID, time.Now().UTC())
}

func (s *APIKeyService) Get(ctx context.Context, user identity.User, keyID string) (apikey.Key, error) {
	if s == nil || s.repo == nil {
		return apikey.Key{}, ErrAuthDisabled
	}
	return s.findOwnedKey(ctx, user, keyID)
}

func (s *APIKeyService) SetDisabled(ctx context.Context, user identity.User, keyID string, disabled bool) (apikey.Key, error) {
	if s == nil || s.repo == nil {
		return apikey.Key{}, ErrAuthDisabled
	}
	key, err := s.findOwnedKey(ctx, user, keyID)
	if err != nil {
		return apikey.Key{}, err
	}
	if key.RevokedAt != nil {
		return apikey.Key{}, apikey.ErrRevoked
	}
	if !disabled {
		if key.DisabledByOrganization() {
			return apikey.Key{}, apikey.ErrDisabledByOrganization
		}
		if err := apikey.RequireBoundForEnable(key); err != nil {
			return apikey.Key{}, err
		}
	}
	updated, ok, err := s.repo.SetAPIKeyDisabled(ctx, key.ID, disabled)
	if err != nil {
		return apikey.Key{}, err
	}
	if !ok {
		return apikey.Key{}, s.classifyLostKey(ctx, user, key.ID)
	}
	return updated, nil
}

func (s *APIKeyService) classifyLostKey(ctx context.Context, user identity.User, keyID string) error {
	current, err := s.findOwnedKey(ctx, user, keyID)
	if err != nil {
		return err
	}
	if current.RevokedAt != nil {
		return apikey.ErrRevoked
	}
	return apikey.ErrConflict
}

func (s *APIKeyService) findOwnedKey(ctx context.Context, user identity.User, keyID string) (apikey.Key, error) {
	keyID = strings.TrimSpace(keyID)
	if keyID == "" {
		return apikey.Key{}, apikey.ErrNotFound
	}
	key, ok, err := s.repo.FindAPIKeyByID(ctx, keyID)
	if err != nil {
		return apikey.Key{}, err
	}
	if !ok || key.UserID != user.ID {
		return apikey.Key{}, apikey.ErrNotFound
	}
	return key, nil
}

func (s *APIKeyService) Delete(ctx context.Context, user identity.User, keyID string) error {
	key, err := s.findOwnedKey(ctx, user, keyID)
	if err != nil {
		return err
	}
	if key.RevokedAt == nil {
		return apikey.ErrNotRevoked
	}
	return s.repo.HardDeleteAPIKey(ctx, key.ID)
}

func (s *APIKeyService) generateSecret() (string, error) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate api key: %w", err)
	}
	return s.keyPrefix + "_" + hex.EncodeToString(buf), nil
}
