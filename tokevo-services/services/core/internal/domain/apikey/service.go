package apikey

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"tokevo/core/internal/domain/user"
)

// APIKeyUserInfo contains user information returned after API key validation.
type APIKeyUserInfo struct {
	OrganizationID int64
	TeamID         int64
	UserID         string
	Subject        string
	Username       string
	Email          string
	Roles          []string
	KeyID          string
	KeyName        string
	KeySource      string
	KeyIsSystem    bool
	APIKeyID       string `json:"api_key_id,omitempty"`
	APIKeySource   string `json:"api_key_source,omitempty"`
	IsSystem       bool   `json:"is_system"`
	AuthMethod     string `json:"auth_method,omitempty"`
}

// RemoteValidation is the identity the auth service vouches for a valid
// API key.
type RemoteValidation struct {
	OrganizationID int64
	TeamID         int64
	UserID         string
	Subject        string
	Username       string
	Email          string
	KeyID          string
	KeySource      string
	IsSystem       bool
}

// RemoteKeyValidator consults the auth service — the owner of
// tokevo_auth.api_keys since the identity split — for keys core's local
// table doesn't hold. Implemented by infra/auth; nil keeps the legacy
// local-only behavior (non-split/local runs).
type RemoteKeyValidator interface {
	// ValidateAPIKey returns (identity, true, nil) for a valid key,
	// (nil, false, nil) when auth rejects it, and a non-nil error only
	// for transport/availability failures.
	ValidateAPIKey(ctx context.Context, rawKey string) (*RemoteValidation, bool, error)
}

// Service orchestrates API key lifecycle operations.
type Service struct {
	repo       Repository
	userRepo   user.Repository
	logger     zerolog.Logger
	defaultTTL time.Duration
	maxTTL     time.Duration
	keyPrefix  string
	remote     RemoteKeyValidator
}

// SetRemoteValidator wires the auth-backed key validator (setter to keep
// the Wire DI graph stable; bound in NewHttpServer alongside the invite
// checker when AUTH_SERVICE_URL is configured).
func (s *Service) SetRemoteValidator(v RemoteKeyValidator) {
	if s != nil {
		s.remote = v
	}
}

// Config configures the Service.
type Config struct {
	DefaultTTL time.Duration
	MaxTTL     time.Duration
	KeyPrefix  string
}

// NewService constructs an API key service.
func NewService(repo Repository, userRepo user.Repository, cfg Config, logger zerolog.Logger) *Service {
	return &Service{
		repo:       repo,
		userRepo:   userRepo,
		logger:     logger.With().Str("component", "api-key-service").Logger(),
		defaultTTL: cfg.DefaultTTL,
		maxTTL:     cfg.MaxTTL,
		keyPrefix:  cfg.KeyPrefix,
	}
}

// PurgeExpiredSystemKeys hard-deletes system keys whose expires_at is older
// than (now - grace). The grace window keeps recently-expired keys around
// briefly so audit lookups for completed runs still resolve. Returns the
// number of rows removed.
func (s *Service) PurgeExpiredSystemKeys(ctx context.Context, grace time.Duration) (int64, error) {
	if grace < 0 {
		grace = 0
	}
	cutoff := time.Now().Add(-grace)
	removed, err := s.repo.PurgeExpiredSystemKeys(ctx, cutoff)
	if err != nil {
		return 0, err
	}
	if removed > 0 {
		s.logger.Info().
			Int64("rows", removed).
			Time("cutoff", cutoff).
			Msg("purged expired system api keys")
	}
	return removed, nil
}

// CreateKey generates a new API key for the given user and persists metadata.
// source indicates the creation origin: "cli", "manual", or "keycloak".
func (s *Service) CreateKey(ctx context.Context, usr *user.User, name string, requestedTTL time.Duration, source string) (*APIKey, string, error) {
	if source == "" {
		source = SourceManual
	}
	if usr == nil || usr.ID == 0 {
		return nil, "", fmt.Errorf("user is required")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, "", fmt.Errorf("name is required")
	}

	ttl := s.defaultTTL
	if requestedTTL > 0 && requestedTTL <= s.maxTTL {
		ttl = requestedTTL
	} else if requestedTTL > s.maxTTL {
		ttl = s.maxTTL
	}
	expiresAt := time.Now().Add(ttl)

	rawKey, err := s.generateKeySecret()
	if err != nil {
		return nil, "", err
	}
	displaySuffix := ""
	if len(rawKey) >= 4 {
		displaySuffix = rawKey[len(rawKey)-4:]
	}

	// Hash the API key for storage
	keyHash := hashKey(rawKey)

	record := &APIKey{
		ID:        uuid.NewString(),
		UserID:    usr.ID,
		Name:      name,
		Prefix:    s.keyPrefix,
		Suffix:    displaySuffix,
		Hash:      keyHash,
		Source:    source,
		ExpiresAt: expiresAt,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}

	persisted, err := s.repo.Create(ctx, record)
	if err != nil {
		return nil, "", err
	}
	return persisted, rawKey, nil
}

// ValidateAPIKey validates an API key:
// 1. Fast database lookup to find the API key and user
// 2. Verify key hasn't expired or been revoked
// 3. Return user info if all checks pass
func (s *Service) ValidateAPIKey(ctx context.Context, apiKey string) (*APIKeyUserInfo, error) {
	// Auth owns api_keys since the identity split — keys minted
	// there never land in core's table, so consult auth first. The local
	// lookup below remains as the fallback for pre-split keys that exist
	// only in core, and for auth outages.
	if s.remote != nil {
		info, ok, err := s.remote.ValidateAPIKey(ctx, apiKey)
		switch {
		case err != nil:
			s.logger.Warn().Err(err).
				Msg("[apikey] auth validation unavailable; falling back to local table")
		case ok && info != nil:
			return &APIKeyUserInfo{
				UserID:         info.UserID,
				OrganizationID: info.OrganizationID,
				TeamID:         info.TeamID,
				Subject:        info.Subject,
				Username:       info.Username,
				Email:          info.Email,
				Roles:          []string{},
				KeyID:          info.KeyID,
				KeySource:      info.KeySource,
				KeyIsSystem:    info.IsSystem,
				APIKeyID:       info.KeyID,
				APIKeySource:   info.KeySource,
				IsSystem:       info.IsSystem,
				AuthMethod:     "api_key",
			}, nil
		}
		// Rejected by auth: fall through — pre-split keys exist only in
		// core's table.
	}

	keyHash := hashKey(apiKey)

	// Log key diagnostics at Warn level so they appear in production logs
	keyPrefix := apiKey
	if len(keyPrefix) > 12 {
		keyPrefix = keyPrefix[:12]
	}
	keySuffix := ""
	if len(apiKey) >= 4 {
		keySuffix = apiKey[len(apiKey)-4:]
	}

	key, err := s.repo.FindByHash(ctx, keyHash)
	if err != nil {
		s.logger.Warn().
			Err(err).
			Str("key_prefix", keyPrefix+"...").
			Str("key_suffix", "..."+keySuffix).
			Int("key_len", len(apiKey)).
			Str("hash_prefix", keyHash[:12]+"...").
			Msg("[apikey] ValidateAPIKey — DB lookup failed")
		return nil, fmt.Errorf("find api key: %w", err)
	}
	if key == nil {
		s.logger.Warn().
			Str("key_prefix", keyPrefix+"...").
			Str("key_suffix", "..."+keySuffix).
			Int("key_len", len(apiKey)).
			Str("hash_prefix", keyHash[:12]+"...").
			Msg("[apikey] ValidateAPIKey — key NOT FOUND in database (hash mismatch?)")
		return nil, errors.New("invalid api key")
	}

	if key.RevokedAt != nil {
		s.logger.Warn().
			Str("key_id", key.ID).
			Str("key_name", key.Name).
			Time("revoked_at", *key.RevokedAt).
			Msg("[apikey] ValidateAPIKey — key REVOKED")
		return nil, errors.New("api key revoked")
	}

	if time.Now().After(key.ExpiresAt) {
		s.logger.Warn().
			Str("key_id", key.ID).
			Str("key_name", key.Name).
			Time("expired_at", key.ExpiresAt).
			Str("time_since_expiry", time.Since(key.ExpiresAt).String()).
			Msg("[apikey] ValidateAPIKey — key EXPIRED")
		return nil, errors.New("api key expired")
	}

	usr, err := s.userRepo.FindByID(ctx, key.UserID)
	if err != nil {
		return nil, fmt.Errorf("find user: %w", err)
	}
	if usr == nil {
		s.logger.Warn().
			Uint("user_id", key.UserID).
			Str("key_id", key.ID).
			Msg("api key references non-existent user")
		return nil, errors.New("user not found")
	}

	s.logger.Debug().
		Str("key_id", key.ID).
		Str("user_id", fmt.Sprintf("%d", usr.ID)).
		Msg("api key validated successfully")

	return &APIKeyUserInfo{
		UserID:       fmt.Sprintf("%d", usr.ID),
		Subject:      usr.Subject,
		Username:     ptrToString(usr.Username),
		Email:        ptrToString(usr.Email),
		Roles:        []string{},
		KeyID:        key.ID,
		KeyName:      key.Name,
		KeySource:    key.Source,
		KeyIsSystem:  key.IsSystem,
		APIKeyID:     key.ID,
		APIKeySource: key.Source,
		IsSystem:     key.IsSystem,
		AuthMethod:   "api_key",
	}, nil
}

func (s *Service) generateKeySecret() (string, error) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate key: %w", err)
	}
	randomPart := hex.EncodeToString(buf)
	prefix := strings.TrimSpace(s.keyPrefix)
	if prefix == "" {
		prefix = "sk"
	}
	return fmt.Sprintf("%s_%s", prefix, randomPart), nil
}

func hashKey(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

func ptrToString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
