package postgres

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5/pgconn"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/rs/zerolog/log"

	"tokevo/auth/internal/domain/apikey"
	"tokevo/auth/internal/domain/identity"
	"tokevo/auth/internal/domain/rbac"
	"tokevo/auth/internal/infrastructure/oidc"
	"tokevo/contract/dbutil"
	"tokevo/contract/utils/crypto"
)

var (
	ErrNoCredential            = errors.New("no supported credential")
	ErrUnsupportedCredential   = errors.New("unsupported credential")
	ErrInvalidCredential       = errors.New("invalid credential")
	ErrIdentityNotFound        = errors.New("identity not found")
	ErrPermissionSnapshotEmpty = errors.New("permission snapshot empty")
	ErrNotOrgMember            = errors.New("not a member of organization")
	ErrAccountSuspended        = fmt.Errorf("%w: account suspended", ErrInvalidCredential)
)

const DefaultRebindIssuers = "https://github.com,pending://*"

type StoreConfig struct {
	WorkspaceOrganization  string
	DSN                    string
	Schema                 string
	JWTSecret              string
	JWTIssuer              string
	JWTAudience            string
	RequireIssuer          bool
	EncryptionSecret       string
	APIKeyLastUsedInterval time.Duration
}

type Store struct {
	workspaceOrgID   int64
	db               *sql.DB
	jwtSecret        string
	jwtIssuer        string
	jwtAudience      string
	requireIssuer    bool
	encryptionSecret string

	oidc              *oidc.Validator
	selfSignupEnabled func(context.Context) bool
	loginCheck        func(ctx context.Context, email, identityProvider string) error
	brokerCheck       func(ctx context.Context, subject, email string) error

	lastUsedInterval time.Duration
	lastUsed         *lastUsedDebouncer

	rebindExact    []string
	rebindPrefixes []string
}

func (s *Store) SetRebindIssuers(entries []string) {
	if s == nil {
		return
	}
	s.rebindExact, s.rebindPrefixes = nil, nil
	for _, e := range entries {
		e = strings.TrimSpace(e)
		switch {
		case e == "" || e == "*":
			continue
		case strings.HasSuffix(e, "*"):
			s.rebindPrefixes = append(s.rebindPrefixes, strings.TrimSuffix(e, "*"))
		default:
			s.rebindExact = append(s.rebindExact, e)
		}
	}
}

func (s *Store) AttachOIDCValidator(v *oidc.Validator) {
	if s == nil {
		return
	}
	s.oidc = v
}

func (s *Store) SetBrokerCheck(check func(ctx context.Context, subject, email string) error) {
	if s != nil {
		s.brokerCheck = check
	}
}

func (s *Store) SetLoginCheck(check func(ctx context.Context, email, identityProvider string) error) {
	if s != nil {
		s.loginCheck = check
	}
}

func (s *Store) checkLogin(ctx context.Context, email, identityProvider string) error {
	if s.loginCheck == nil {
		return nil
	}
	return s.loginCheck(ctx, email, identityProvider)
}

func (s *Store) OIDCReady() bool {
	if s == nil || s.oidc == nil {
		return false
	}
	return s.oidc.Ready()
}

func (s *Store) SetSelfSignupEligibility(lookup func(context.Context) bool) {
	if s != nil {
		s.selfSignupEnabled = lookup
	}
}

type Identity struct {
	PublicID       string `json:"-"`
	TeamID         int64  `json:"team_id,omitempty"`
	ID             string `json:"id"`
	Subject        string `json:"subject"`
	Username       string `json:"username,omitempty"`
	Email          string `json:"email,omitempty"`
	EmailVerified  bool   `json:"email_verified"`
	Name           string `json:"name,omitempty"`
	Picture        string `json:"picture,omitempty"`
	AuthMethod     string `json:"auth_method,omitempty"`
	APIKeyID       string `json:"api_key_id,omitempty"`
	APIKeySource   string `json:"api_key_source,omitempty"`
	KeyClass       string `json:"key_class,omitempty"`
	IsSystem       bool   `json:"is_system,omitempty"`
	OrganizationID int64  `json:"organization_id"`
	RBACVersion    int64  `json:"rbac_version"`

	BillingSubjectID string `json:"billing_subject_id,omitempty"`

	AgentType     string `json:"agent_type,omitempty"`
	AgentID       string `json:"agent_id,omitempty"`
	AgentRevision int64  `json:"agent_revision,omitempty"`

	ServiceAccountID string `json:"service_account_id,omitempty"`
	CaptureCap       string `json:"capture_cap,omitempty"`
	PrincipalKind    string `json:"principal_kind,omitempty"`
}

func (i Identity) IsServicePrincipal() bool {
	return i.ServiceAccountID != "" || i.PrincipalKind == "service"
}

type PermissionSnapshot = rbac.Snapshot

func OpenStore(ctx context.Context, cfg StoreConfig) (*Store, error) {
	if cfg.EncryptionSecret == "" {
		return nil, errors.New("EncryptionSecret is required")
	}
	if strings.TrimSpace(cfg.DSN) == "" {
		return nil, ErrNoCredential
	}
	schema, err := normalizeIdentifier(cfg.Schema, "tokevo_auth")
	if err != nil {
		return nil, err
	}
	bound, berr := dbutil.WithSearchPath(cfg.DSN, schema)
	if berr != nil {
		return nil, berr
	}
	db, err := sql.Open("pgx", bound)
	if err != nil {
		return nil, fmt.Errorf("open auth store: %w", err)
	}
	db.SetMaxOpenConns(10)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(30 * time.Minute)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping auth store: %w", err)
	}
	var workspaceOrgID int64
	if cfg.WorkspaceOrganization != "" {
		err := db.QueryRowContext(ctx, `
SELECT id FROM organizations
WHERE public_id = $1 AND deleted_at IS NULL AND archived_at IS NULL AND NOT is_personal`,
			cfg.WorkspaceOrganization).Scan(&workspaceOrgID)
		if err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("resolve configured workspace organization: %w", err)
		}
	}
	return &Store{
		workspaceOrgID:   workspaceOrgID,
		db:               db,
		jwtSecret:        strings.TrimSpace(cfg.JWTSecret),
		jwtIssuer:        strings.TrimSpace(cfg.JWTIssuer),
		jwtAudience:      strings.TrimSpace(cfg.JWTAudience),
		requireIssuer:    cfg.RequireIssuer,
		encryptionSecret: strings.TrimSpace(cfg.EncryptionSecret),
		lastUsedInterval: cfg.APIKeyLastUsedInterval,
		lastUsed:         newLastUsedDebouncer(lastUsedMaxKeys),
	}, nil
}

func (s *Store) WorkspaceOrganizationID() int64 {
	if s == nil {
		return 0
	}
	return s.workspaceOrgID
}

func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

func (s *Store) ListUserOrganizations(ctx context.Context, userID int64) ([]identity.OrganizationMembership, error) {
	if s == nil {
		return nil, ErrNoCredential
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT o.id, o.public_id, COALESCE(o.slug, ''), o.name, m.role_name,
       (o.id = COALESCE(NULLIF($2::bigint, 0), u.active_organization_id, 0)) AS active,
       o.is_personal
FROM memberships m
JOIN organizations o ON o.id = m.organization_id
JOIN users u ON u.id = m.user_id
WHERE m.user_id = $1
  AND ($2::bigint = 0 OR o.id = $2)
  AND m.status = 'active'
  AND m.deleted_at IS NULL
  AND o.deleted_at IS NULL
  AND o.archived_at IS NULL
  AND u.deleted_at IS NULL
ORDER BY o.name, o.id`, userID, s.workspaceOrgID)
	if err != nil {
		return nil, fmt.Errorf("list user organizations: %w", err)
	}
	defer rows.Close()

	var out []identity.OrganizationMembership
	for rows.Next() {
		var m identity.OrganizationMembership
		if err := rows.Scan(&m.ID, &m.PublicID, &m.Slug, &m.Name, &m.Role, &m.Active, &m.IsPersonal); err != nil {
			return nil, fmt.Errorf("scan user organization: %w", err)
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate user organizations: %w", err)
	}
	return out, nil
}

func (s *Store) SetActiveOrganization(ctx context.Context, userID, orgID int64) error {
	if s == nil {
		return ErrNoCredential
	}
	if s.workspaceOrgID != 0 && orgID != s.workspaceOrgID {
		return ErrNotOrgMember
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return fmt.Errorf("begin organization switch: %w", err)
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
	}()
	if err := setMemberSyncLockTimeout(ctx, tx); err != nil {
		return err
	}
	var one int
	err = tx.QueryRowContext(ctx, `
SELECT 1 FROM memberships m
JOIN organizations o ON o.id = m.organization_id
WHERE m.user_id = $1 AND m.organization_id = $2
  AND m.status = 'active' AND m.deleted_at IS NULL
  AND o.archived_at IS NULL AND o.deleted_at IS NULL
FOR SHARE OF m`, userID, orgID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotOrgMember
	}
	if err != nil {
		return fmt.Errorf("check organization membership: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE users SET active_organization_id = $2, updated_at = now()
WHERE id = $1 AND deleted_at IS NULL`, userID, orgID); err != nil {
		return fmt.Errorf("set active organization: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit organization switch: %w", err)
	}
	tx = nil
	return nil
}

func (s *Store) IsOrgMember(ctx context.Context, userID, orgID int64) (bool, error) {
	if s == nil {
		return false, ErrNoCredential
	}
	if userID <= 0 || orgID <= 0 || (s.workspaceOrgID != 0 && orgID != s.workspaceOrgID) {
		return false, nil
	}
	var exists bool
	err := s.db.QueryRowContext(ctx, `
SELECT EXISTS (
  SELECT 1 FROM memberships m
  JOIN organizations o ON o.id = m.organization_id
  WHERE m.user_id = $1 AND m.organization_id = $2
    AND m.status = 'active' AND m.deleted_at IS NULL
    AND o.archived_at IS NULL AND o.deleted_at IS NULL
)`, userID, orgID).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("check organization membership: %w", err)
	}
	return exists, nil
}

func (s *Store) FindUserByID(ctx context.Context, id int64) (identity.User, bool, error) {
	if s == nil {
		return identity.User{}, false, ErrNoCredential
	}
	var out identity.User
	err := s.db.QueryRowContext(ctx, `
SELECT id, public_id, auth_provider, issuer, subject,
       COALESCE(username, ''), COALESCE(email, ''), COALESCE(name, ''), COALESCE(picture, ''),
       COALESCE(active_organization_id, 0), created_at, updated_at, email_verified
FROM users
WHERE id = $1 AND deleted_at IS NULL`, id).Scan(
		&out.ID,
		&out.PublicID,
		&out.AuthProvider,
		&out.Issuer,
		&out.Subject,
		&out.Username,
		&out.Email,
		&out.Name,
		&out.Picture,
		&out.ActiveOrganizationID,
		&out.CreatedAt,
		&out.UpdatedAt,
		&out.EmailVerified,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return identity.User{}, false, nil
		}
		return identity.User{}, false, fmt.Errorf("find auth user by id: %w", err)
	}
	return out, true, nil
}

const upsertUserReturning = `
RETURNING id, public_id, auth_provider, issuer, subject,
       COALESCE(username, ''), COALESCE(email, ''), COALESCE(name, ''), COALESCE(picture, ''),
       COALESCE(active_organization_id, 0), created_at, updated_at, email_verified`

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func (s *Store) UpsertUser(ctx context.Context, in identity.ExternalIdentity) (identity.User, error) {
	if s == nil {
		return identity.User{}, ErrNoCredential
	}
	issuer := strings.TrimSpace(in.Issuer)
	subject := strings.TrimSpace(in.Subject)
	if issuer == "" || subject == "" {
		return identity.User{}, ErrInvalidCredential
	}
	provider := strings.TrimSpace(in.Provider)
	if provider == "" {
		provider = "keycloak"
	}

	scanUser := func(row *sql.Row) (identity.User, bool, error) {
		var u identity.User
		var inserted bool
		err := row.Scan(
			&u.ID,
			&u.PublicID,
			&u.AuthProvider,
			&u.Issuer,
			&u.Subject,
			&u.Username,
			&u.Email,
			&u.Name,
			&u.Picture,
			&u.ActiveOrganizationID,
			&u.CreatedAt,
			&u.UpdatedAt,
			&u.EmailVerified,
			&inserted,
		)
		return u, inserted, err
	}

	out, _, err := scanUser(s.db.QueryRowContext(ctx, `
UPDATE users SET
  auth_provider = $1,
  username = COALESCE(NULLIF($4, ''), users.username),
  email = COALESCE(NULLIF($5, ''), users.email),
  email_verified = ($8 AND NULLIF($5, '') IS NOT NULL),
  name = COALESCE(NULLIF($6, ''), users.name),
  picture = COALESCE(NULLIF($7, ''), users.picture),
  updated_at = now()
WHERE issuer = $2 AND subject = $3
`+upsertUserReturning+`, false`,
		provider, issuer, subject, in.Username, in.Email, in.Name, in.Picture, in.EmailVerified))
	if err == nil {
		return out, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return identity.User{}, fmt.Errorf("refresh auth user: %w", err)
	}

	exact, _ := json.Marshal(nonNilStrings(s.rebindExact))
	prefixes, _ := json.Marshal(nonNilStrings(s.rebindPrefixes))
	if email := strings.TrimSpace(in.Email); email != "" && in.EmailVerified && (len(s.rebindExact) > 0 || len(s.rebindPrefixes) > 0) {
		out, _, err = scanUser(s.db.QueryRowContext(ctx, `
UPDATE users u SET
  auth_provider = $1,
  issuer = $2,
  subject = $3,
  username = COALESCE(NULLIF($4, ''), u.username),
  email = COALESCE(NULLIF($5, ''), u.email),
  email_verified = true,
  name = COALESCE(NULLIF($6, ''), u.name),
  picture = COALESCE(NULLIF($7, ''), u.picture),
  updated_at = now()
WHERE u.id = (
  SELECT m.id FROM (
    SELECT id, issuer, count(*) OVER () AS matches
    FROM users
    WHERE lower(email) = lower($5) AND deleted_at IS NULL AND issuer <> $2
  ) m
  WHERE m.matches = 1
    AND (m.issuer IN (SELECT jsonb_array_elements_text($8::jsonb))
         OR EXISTS (SELECT 1 FROM jsonb_array_elements_text($9::jsonb) p(prefix) WHERE starts_with(m.issuer, p.prefix)))
)
  -- Recheck the locked target, not only the statement-snapshot candidate.
  -- Another claimer may have rebound it while this UPDATE waited.
  AND lower(u.email) = lower($5) AND u.deleted_at IS NULL AND u.issuer <> $2
  AND (u.issuer IN (SELECT jsonb_array_elements_text($8::jsonb))
       OR EXISTS (SELECT 1 FROM jsonb_array_elements_text($9::jsonb) p(prefix) WHERE starts_with(u.issuer, p.prefix)))
`+upsertUserReturning+`, false`,
			provider, issuer, subject, in.Username, email, in.Name, in.Picture, string(exact), string(prefixes)))
		if err == nil {
			log.Info().Int64("user_id", out.ID).Str("issuer", issuer).Str("email", out.Email).
				Msg("rebound existing user to new (issuer, subject) via verified email")
			return out, nil
		}
		if !errors.Is(err, sql.ErrNoRows) && !isUniqueViolation(err) {
			return identity.User{}, fmt.Errorf("rebind auth user by email: %w", err)
		}
	}

	var inserted bool
	out, inserted, err = scanUser(s.db.QueryRowContext(ctx, `
INSERT INTO users (auth_provider, issuer, subject, username, email, name, picture, updated_at, email_verified)
VALUES ($1, $2, $3, NULLIF($4, ''), NULLIF($5, ''), NULLIF($6, ''), NULLIF($7, ''), now(), $8 AND NULLIF($5, '') IS NOT NULL)
ON CONFLICT (issuer, subject) DO UPDATE SET
  auth_provider = EXCLUDED.auth_provider,
  username = COALESCE(EXCLUDED.username, users.username),
  email = COALESCE(EXCLUDED.email, users.email),
  email_verified = EXCLUDED.email_verified,
  name = COALESCE(EXCLUDED.name, users.name),
  picture = COALESCE(EXCLUDED.picture, users.picture),
  updated_at = now()
`+upsertUserReturning+`, (xmax = 0)`,
		provider, issuer, subject, in.Username, in.Email, in.Name, in.Picture, in.EmailVerified))
	if err != nil {
		return identity.User{}, fmt.Errorf("upsert auth user: %w", err)
	}
	if inserted {
		if err := s.ensurePlatformMember(ctx, out.ID); err != nil {
			log.Warn().Err(err).Int64("user_id", out.ID).
				Msg("platform member baseline grant failed — login proceeds, next seed/sweep repairs it")
			return out, nil //nolint:nilerr // login succeeds; grant is self-healing
		}
	}
	return out, nil
}

func (s *Store) ensurePlatformMember(ctx context.Context, userID int64) error {
	principalID := strconv.FormatInt(userID, 10)
	var hasPlatform bool
	if err := s.db.QueryRowContext(ctx, `
SELECT EXISTS (
  SELECT 1 FROM rbac_assignments
  WHERE principal_kind = 'user' AND principal_id = $1 AND scope_kind = 'platform'
    AND (expires_at IS NULL OR expires_at > now())
)`, principalID).Scan(&hasPlatform); err != nil {
		return fmt.Errorf("check platform baseline: %w", err)
	}
	if hasPlatform {
		return nil
	}
	roleID, err := s.systemRoleID(ctx, "platform", "member")
	if err != nil {
		return err
	}
	_, err = s.Assign(ctx, rbac.AssignInput{
		PrincipalKind: rbac.PrincipalKindUser,
		PrincipalID:   principalID,
		RoleID:        roleID,
		ScopeKind:     "platform",
	})
	return err
}

func (s *Store) ensurePlatformMemberTx(ctx context.Context, tx *sql.Tx, userID int64) error {
	principalID := strconv.FormatInt(userID, 10)
	var hasPlatform bool
	if err := tx.QueryRowContext(ctx, `
SELECT EXISTS (
  SELECT 1 FROM rbac_assignments
  WHERE principal_kind = 'user' AND principal_id = $1 AND scope_kind = 'platform'
    AND (expires_at IS NULL OR expires_at > now())
)`, principalID).Scan(&hasPlatform); err != nil {
		return fmt.Errorf("check platform baseline: %w", err)
	}
	if hasPlatform {
		return nil
	}
	roleID, err := systemRoleIDOn(ctx, tx, "platform", "member")
	if err != nil {
		return err
	}
	_, err = s.AssignTx(ctx, tx, rbac.AssignInput{
		PrincipalKind: rbac.PrincipalKindUser,
		PrincipalID:   principalID,
		RoleID:        roleID,
		ScopeKind:     "platform",
	})
	return err
}

func (s *Store) StoreRefreshToken(ctx context.Context, userID int64, tokenHash string, expiresAt time.Time) error {
	if s == nil {
		return ErrNoCredential
	}
	_, err := s.db.ExecContext(ctx, `
INSERT INTO refresh_tokens (user_id, token_hash, expires_at)
VALUES ($1, $2, $3)`, userID, tokenHash, expiresAt.UTC())
	if err != nil {
		return fmt.Errorf("store auth refresh token: %w", err)
	}
	return nil
}

func (s *Store) ValidateRefreshToken(ctx context.Context, tokenHash string) (int64, error) {
	if s == nil {
		return 0, ErrNoCredential
	}
	var userID int64
	err := s.db.QueryRowContext(ctx, `
SELECT user_id
FROM refresh_tokens
WHERE token_hash = $1
  AND revoked_at IS NULL
  AND expires_at > now()
LIMIT 1`, tokenHash).Scan(&userID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, ErrInvalidCredential
		}
		return 0, fmt.Errorf("validate auth refresh token: %w", err)
	}
	return userID, nil
}

func (s *Store) RevokeRefreshToken(ctx context.Context, tokenHash string) error {
	if s == nil {
		return ErrNoCredential
	}
	_, err := s.db.ExecContext(ctx, `
UPDATE refresh_tokens
SET revoked_at = now()
WHERE token_hash = $1 AND revoked_at IS NULL`, tokenHash)
	if err != nil {
		return fmt.Errorf("revoke auth refresh token: %w", err)
	}
	return nil
}

func (s *Store) RevokeUserSessions(ctx context.Context, issuer, subject string) error {
	if s == nil {
		return ErrNoCredential
	}
	_, err := s.db.ExecContext(ctx, `
UPDATE refresh_tokens SET revoked_at = now()
WHERE revoked_at IS NULL
  AND user_id IN (SELECT id FROM users WHERE issuer = $1 AND subject = $2)`, issuer, subject)
	if err != nil {
		return fmt.Errorf("revoke user sessions: %w", err)
	}
	return nil
}

func (s *Store) CreateAPIKey(ctx context.Context, key apikey.Key) (apikey.Key, error) {
	if s == nil {
		return apikey.Key{}, ErrNoCredential
	}
	if key.DefaultTeamID > 0 {
		return s.createDefaultTeamKey(ctx, key)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return apikey.Key{}, err
	}
	defer func() { _ = tx.Rollback() }()
	created, err := insertAPIKey(ctx, tx, key)
	if err != nil {
		return apikey.Key{}, err
	}
	if err := tx.Commit(); err != nil {
		return apikey.Key{}, err
	}
	return created, nil
}

func insertAPIKey(ctx context.Context, q rowQuerier, key apikey.Key) (apikey.Key, error) {
	tx, ok := q.(*sql.Tx)
	if !ok {
		return apikey.Key{}, fmt.Errorf("API key issuance requires a transaction")
	}
	if err := prepareKeyIssuance(ctx, tx, key); err != nil {
		return apikey.Key{}, err
	}
	kind := key.Kind
	if kind == "" {
		kind = apikey.KindInference
	}
	row := q.QueryRowContext(ctx, `
INSERT INTO api_keys (user_id, organization_id, name, prefix, suffix, hash, source, kind, is_system, expires_at,
                      billing_subject_id, provisioning_intent_id, default_team_id, installation_id, client_name,
                      agent_type, agent_label, agent_key, agent_revision, agent_assigned_at, agent_assigned_by,
                      service_account_id, team_id, allowed_ips)
VALUES (NULLIF($1::bigint, 0), NULLIF($2, 0), $3, $4, $5, $6, $7, $8, $9, $10, NULLIF($11, ''), NULLIF($12, '')::uuid, NULLIF($13,0),NULLIF($14,'')::uuid,NULLIF($15,''),
        NULLIF($16::text, ''), NULLIF($17::text, ''), NULLIF($18::text, ''),
        CASE WHEN $16::text <> '' THEN 1 ELSE 0 END,
        CASE WHEN $16::text <> '' THEN now() END,
        CASE WHEN $16::text <> '' THEN NULLIF($1::bigint, 0) END,
        NULLIF($19::bigint, 0), NULLIF($20::bigint, 0), $21)
RETURNING `+apiKeyColumns,
		key.UserID, key.OrganizationID, key.Name, key.Prefix, key.Suffix, key.Hash, key.Source,
		string(kind), key.IsSystem, key.ExpiresAt.UTC(),
		strings.TrimSpace(key.BillingSubjectID), strings.TrimSpace(key.ProvisioningIntentID), key.DefaultTeamID, key.InstallationID, key.ClientName,
		key.AgentType, key.AgentLabel, key.AgentID, key.ServiceAccountID, key.TeamID, allowedIPsValue(key.AllowedIPs))
	created, err := scanAPIKey(row)
	if err != nil {
		return apikey.Key{}, fmt.Errorf("create auth api key: %w", err)
	}
	return created, nil
}

func (s *Store) ListAPIKeys(ctx context.Context, userID int64, includeSystem bool) ([]apikey.Key, error) {
	if s == nil {
		return nil, ErrNoCredential
	}
	//nolint:gosec // G202: only package-level column lists and fixed placeholders are concatenated; values are bound parameters
	query := `
SELECT ` + apiKeyColumns + `
FROM api_keys
WHERE user_id = $1`
	args := []any{userID}
	if !includeSystem {
		query += " AND is_system = false"
	}
	query += " ORDER BY created_at DESC"
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list auth api keys: %w", err)
	}
	defer rows.Close()
	var out []apikey.Key
	for rows.Next() {
		key, err := scanAPIKey(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, key)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate auth api keys: %w", err)
	}
	return out, nil
}

func (s *Store) ListAPIKeysByIDs(ctx context.Context, userID int64, ids []string) ([]apikey.Key, error) {
	if s == nil {
		return nil, ErrNoCredential
	}
	if len(ids) == 0 {
		return []apikey.Key{}, nil
	}
	//nolint:gosec // G202: only package-level column lists and fixed placeholders are concatenated; values are bound parameters
	rows, err := s.db.QueryContext(ctx, `
SELECT `+apiKeyColumns+`
FROM api_keys
WHERE user_id = $1 AND id::text = ANY($2)
ORDER BY created_at DESC`, userID, ids)
	if err != nil {
		return nil, fmt.Errorf("list auth api keys by id: %w", err)
	}
	defer rows.Close()
	out := make([]apikey.Key, 0, len(ids))
	for rows.Next() {
		key, err := scanAPIKey(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, key)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate auth api keys by id: %w", err)
	}
	return out, nil
}

func (s *Store) FindAPIKeyByID(ctx context.Context, id string) (apikey.Key, bool, error) {
	if s == nil {
		return apikey.Key{}, false, ErrNoCredential
	}
	//nolint:gosec // G202: only package-level column lists and fixed placeholders are concatenated; values are bound parameters
	row := s.db.QueryRowContext(ctx, `
SELECT `+apiKeyColumns+`
FROM api_keys
WHERE id::text = $1`, id)
	key, err := scanAPIKey(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return apikey.Key{}, false, nil
		}
		return apikey.Key{}, false, err
	}
	return key, true, nil
}

func (s *Store) FindActiveSystemAPIKey(ctx context.Context, userID int64) (apikey.Key, bool, error) {
	if s == nil {
		return apikey.Key{}, false, ErrNoCredential
	}
	//nolint:gosec // G202: only package-level column lists and fixed placeholders are concatenated; values are bound parameters
	row := s.db.QueryRowContext(ctx, `
SELECT `+apiKeyColumns+`
FROM api_keys
WHERE user_id = $1
  AND is_system = true
  AND revoked_at IS NULL
  AND disabled_at IS NULL
  AND expires_at > now()
ORDER BY expires_at DESC
LIMIT 1`, userID)
	key, err := scanAPIKey(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return apikey.Key{}, false, nil
		}
		return apikey.Key{}, false, err
	}
	return key, true, nil
}

func (s *Store) RevokeAPIKey(ctx context.Context, id string, revokedAt time.Time) error {
	if s == nil {
		return ErrNoCredential
	}
	_, err := s.db.ExecContext(ctx, `
UPDATE api_keys
SET revoked_at = $2, updated_at = now()
WHERE id::text = $1 AND revoked_at IS NULL`, id, revokedAt.UTC())
	if err != nil {
		return fmt.Errorf("revoke auth api key: %w", err)
	}
	return nil
}

func (s *Store) SetAPIKeyDisabled(ctx context.Context, id string, disabled bool) (apikey.Key, bool, error) {
	if s == nil {
		return apikey.Key{}, false, ErrNoCredential
	}
	if disabled {
		return s.setAPIKeyDisabledRow(ctx, s.db.QueryRowContext(ctx, `
UPDATE api_keys
SET disabled_at = COALESCE(disabled_at, now()), updated_at = now()
WHERE id::text = $1 AND revoked_at IS NULL
RETURNING `+apiKeyColumns, id))
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return apikey.Key{}, false, fmt.Errorf("begin api key enable: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := setMemberSyncLockTimeout(ctx, tx); err != nil {
		return apikey.Key{}, false, err
	}
	var userID, orgID sql.NullInt64
	if err := tx.QueryRowContext(ctx, `
SELECT user_id, organization_id FROM api_keys WHERE id::text = $1`, id).Scan(&userID, &orgID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return apikey.Key{}, false, nil
		}
		return apikey.Key{}, false, fmt.Errorf("read api key owner: %w", err)
	}
	if userID.Valid && orgID.Valid {
		locked, err := lockMembershipsTx(ctx, tx, orgID.Int64, userID.Int64)
		if err != nil {
			return apikey.Key{}, false, err
		}
		if locked[userID.Int64] {
			return apikey.Key{}, false, apikey.ErrDisabledByOrganization
		}
	}
	key, ok, err := s.setAPIKeyDisabledRow(ctx, tx.QueryRowContext(ctx, `
UPDATE api_keys
SET disabled_at = NULL, disabled_reason = NULL, updated_at = now()
WHERE id::text = $1 AND revoked_at IS NULL
  AND (disabled_reason IS NULL OR disabled_reason NOT IN ('`+apikey.DisabledReasonOrgMembershipDisabled+`', '`+apikey.DisabledReasonOrgMembershipRemoved+`'))
  AND organization_id IS NOT DISTINCT FROM $2
RETURNING `+apiKeyColumns, id, orgID))
	if err != nil || !ok {
		return key, ok, err
	}
	if err := tx.Commit(); err != nil {
		return apikey.Key{}, false, fmt.Errorf("commit api key enable: %w", err)
	}
	return key, true, nil
}

func (s *Store) setAPIKeyDisabledRow(ctx context.Context, row *sql.Row) (apikey.Key, bool, error) {
	key, err := scanAPIKey(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return apikey.Key{}, false, nil
		}
		return apikey.Key{}, false, fmt.Errorf("set auth api key disabled: %w", err)
	}
	return key, true, nil
}

func (s *Store) HardDeleteAPIKey(ctx context.Context, id string) error {
	if s == nil {
		return ErrNoCredential
	}
	_, err := s.db.ExecContext(ctx, "DELETE FROM api_keys WHERE id::text = $1", id)
	if err != nil {
		return fmt.Errorf("delete auth api key: %w", err)
	}
	return nil
}

func (s *Store) RBACVersion(ctx context.Context) (int64, error) {
	version, err := s.rbacVersion(ctx)
	return int64(version), err
}

func (s *Store) IsPlatformAdmin(ctx context.Context, userID int64) (bool, error) {
	if s == nil {
		return false, ErrNoCredential
	}
	rows, err := s.db.QueryContext(ctx, `
WITH RECURSIVE`+roleClosureCTE+`
SELECT p.name
FROM rbac_assignments a
JOIN role_closure c ON c.root_id = a.role_id
JOIN rbac_role_grants g ON g.role_id = c.role_id
JOIN rbac_permission_catalog p ON p.id = g.permission_id
WHERE a.principal_kind = 'user'
  AND a.principal_id = $1
  AND a.scope_kind = 'platform'
  AND (a.expires_at IS NULL OR a.expires_at > now())`, strconv.FormatInt(userID, 10))
	if err != nil {
		return false, fmt.Errorf("load auth platform permissions: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var permission string
		if err := rows.Scan(&permission); err != nil {
			return false, fmt.Errorf("scan auth platform permission: %w", err)
		}
		if permission == "admin.users.manage" || permission == "admin.workspace.manage" || permission == "org.admin" {
			return true, nil
		}
	}
	if err := rows.Err(); err != nil {
		return false, fmt.Errorf("iterate auth platform permissions: %w", err)
	}
	return false, nil
}

func (s *Store) ListRBACPermissions(ctx context.Context) ([]rbac.Permission, error) {
	if s == nil {
		return nil, ErrNoCredential
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT id, public_id, name, COALESCE(description, ''), scope_kind, resource, action
FROM rbac_permission_catalog
ORDER BY scope_kind, resource, action, name`)
	if err != nil {
		return nil, fmt.Errorf("list auth rbac permissions: %w", err)
	}
	defer rows.Close()
	var out []rbac.Permission
	for rows.Next() {
		var permission rbac.Permission
		if err := rows.Scan(
			&permission.ID,
			&permission.PublicID,
			&permission.Name,
			&permission.Description,
			&permission.ScopeKind,
			&permission.Resource,
			&permission.Action,
		); err != nil {
			return nil, fmt.Errorf("scan auth rbac permission: %w", err)
		}
		out = append(out, permission)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate auth rbac permissions: %w", err)
	}
	return out, nil
}

type apiKeyScanner interface {
	Scan(dest ...any) error
}

var apiKeyColumns = `id::text, COALESCE(user_id, 0), COALESCE(organization_id, 0), name, prefix, suffix, hash, source,
       kind, is_system, expires_at, revoked_at, disabled_at, last_used_at, created_at, updated_at,
       COALESCE(billing_subject_id, ''), COALESCE(provisioning_intent_id::text, ''),
       COALESCE((SELECT i.state FROM org_provisioning_intents i WHERE i.id = api_keys.provisioning_intent_id), ''), COALESCE(default_team_id,0),
       ` + attributedTeamSQL("api_keys") + `, COALESCE(installation_id::text,''), COALESCE(client_name,''),
       COALESCE(agent_type, ''), COALESCE(agent_label, ''), COALESCE(agent_key, ''), COALESCE(agent_revision, 0), agent_assigned_at,
       COALESCE(service_account_id, 0), COALESCE(team_id, 0), COALESCE(disabled_reason, ''), array_to_string(allowed_ips, ',')`

func scanAPIKey(scanner apiKeyScanner) (apikey.Key, error) {
	var key apikey.Key
	var kind, allowedIPs string
	err := scanner.Scan(
		&key.ID,
		&key.UserID,
		&key.OrganizationID,
		&key.Name,
		&key.Prefix,
		&key.Suffix,
		&key.Hash,
		&key.Source,
		&kind,
		&key.IsSystem,
		&key.ExpiresAt,
		&key.RevokedAt,
		&key.DisabledAt,
		&key.LastUsedAt,
		&key.CreatedAt,
		&key.UpdatedAt,
		&key.BillingSubjectID,
		&key.ProvisioningIntentID,
		&key.ProvisioningState,
		&key.DefaultTeamID,
		&key.AttributedTeamID,
		&key.InstallationID,
		&key.ClientName,
		&key.AgentType,
		&key.AgentLabel,
		&key.AgentID,
		&key.AgentRevision,
		&key.AgentAssignedAt,
		&key.ServiceAccountID,
		&key.TeamID,
		&key.DisabledReason,
		&allowedIPs,
	)
	if err != nil {
		return apikey.Key{}, err
	}
	key.Kind = apikey.Kind(kind)
	key.AllowedIPs = splitAllowedIPs(allowedIPs)
	return key, nil
}

func (s *Store) IdentityFromBearer(ctx context.Context, rawToken string) (Identity, bool, error) {
	if s == nil {
		return Identity{}, false, ErrNoCredential
	}
	rawToken = strings.TrimSpace(rawToken)
	if rawToken == "" {
		return Identity{}, false, ErrNoCredential
	}
	if looksLikeAPIKey(rawToken) {
		return s.ValidateAPIKey(ctx, rawToken)
	}
	if alg, headerErr := oidc.PeekAlgorithm(rawToken); headerErr == nil && alg == "RS256" {
		return s.identityFromOIDCBearer(ctx, rawToken)
	}
	if s.jwtSecret == "" {
		return Identity{}, false, ErrUnsupportedCredential
	}
	claims := jwt.MapClaims{}
	opts := []jwt.ParserOption{jwt.WithValidMethods([]string{"HS256"}), jwt.WithExpirationRequired()}
	if s.jwtAudience != "" {
		opts = append(opts, jwt.WithAudience(s.jwtAudience))
	}
	token, err := jwt.ParseWithClaims(rawToken, claims, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method %s", t.Method.Alg())
		}
		return []byte(s.jwtSecret), nil
	}, opts...)
	if err != nil || token == nil || !token.Valid {
		return Identity{}, false, ErrInvalidCredential
	}
	issuer := claimString(claims, "iss")
	purpose, present := claims["type"]
	if (present && purpose != "access") || (!present && claims["tokevo.token.lightweight"] != true) {
		return Identity{}, false, ErrInvalidCredential
	}
	if s.requireIssuer && s.jwtIssuer != "" && issuer != s.jwtIssuer {
		return Identity{}, false, ErrInvalidCredential
	}
	subject := claimString(claims, "sub")
	if subject == "" {
		return Identity{}, false, ErrInvalidCredential
	}

	identity, err := s.findUserForToken(ctx, issuer, subject)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Identity{}, false, ErrInvalidCredential
		}
		return Identity{}, false, err
	}
	if err := s.checkLogin(ctx, identity.Email, ""); err != nil {
		return Identity{}, false, err
	}
	identity.AuthMethod = "jwt"
	identity.RBACVersion = maxInt64(identity.RBACVersion, claimInt64(claims, "tokevo.rbac_version"))
	return s.restrictSessionWorkspace(ctx, identity)
}

func (s *Store) restrictSessionWorkspace(ctx context.Context, out Identity) (Identity, bool, error) {
	if s.workspaceOrgID == 0 {
		return out, true, nil
	}
	userID, err := strconv.ParseInt(out.ID, 10, 64)
	if err != nil {
		return Identity{}, false, fmt.Errorf("resolve workspace session user: %w", err)
	}
	subject, err := s.sessionBillingSubject(ctx, userID, s.workspaceOrgID)
	if err != nil {
		return Identity{}, false, err
	}
	out.OrganizationID = 0
	out.BillingSubjectID = subject
	if subject != "" {
		out.OrganizationID = s.workspaceOrgID
	}
	return out, true, nil
}

func (s *Store) identityFromOIDCBearer(ctx context.Context, rawToken string) (Identity, bool, error) {
	if s == nil || s.oidc == nil {
		return Identity{}, false, ErrUnsupportedCredential
	}
	claims, err := s.oidc.Validate(ctx, rawToken)
	if errors.Is(err, oidc.ErrKeysUnavailable) {
		return Identity{}, false, err
	}
	if err != nil {
		return Identity{}, false, fmt.Errorf("%w: %w", ErrInvalidCredential, err)
	}
	out, err := s.IdentityFromOIDCClaims(ctx, claims)
	if err != nil {
		return Identity{}, false, err
	}
	return s.restrictSessionWorkspace(ctx, out)
}

func (s *Store) IdentityFromOIDCClaims(ctx context.Context, claims oidc.Claims) (Identity, error) {
	if err := s.checkLogin(ctx, claims.Email, claims.IdentityProvider); err != nil {
		return Identity{}, err
	}
	if s.brokerCheck != nil {
		stored, found, err := s.storedEmail(ctx, claims.Issuer, claims.Subject)
		if err != nil {
			return Identity{}, err
		}
		if !found || !strings.EqualFold(strings.TrimSpace(stored), strings.TrimSpace(claims.Email)) {
			if err := s.brokerCheck(ctx, claims.Subject, claims.Email); err != nil {
				return Identity{}, err
			}
		}
	}
	external := identity.ExternalIdentity{
		Provider:      "keycloak",
		Issuer:        claims.Issuer,
		Subject:       claims.Subject,
		Username:      claims.PreferredUsername,
		Email:         claims.Email,
		EmailVerified: claims.EmailVerified,
		Name:          claims.Name,
		Picture:       claims.Picture,
	}
	user, err := s.UpsertUser(ctx, external)
	if err != nil {
		return Identity{}, fmt.Errorf("upsert oidc identity: %w", err)
	}
	if disabled, derr := s.userDisabledByID(ctx, user.ID); derr != nil {
		return Identity{}, fmt.Errorf("check disabled: %w", derr)
	} else if disabled {
		return Identity{}, ErrAccountSuspended
	}
	version, _ := s.rbacVersion(ctx)
	subject, err := s.sessionBillingSubject(ctx, user.ID, user.ActiveOrganizationID)
	if err != nil {
		return Identity{}, fmt.Errorf("resolve oidc session payer: %w", err)
	}
	out := Identity{
		ID:               strconv.FormatInt(user.ID, 10),
		Subject:          user.Subject,
		Username:         user.Username,
		Email:            user.Email,
		EmailVerified:    user.EmailVerified,
		Name:             user.Name,
		Picture:          user.Picture,
		AuthMethod:       "oidc",
		OrganizationID:   user.ActiveOrganizationID,
		RBACVersion:      int64(version),
		BillingSubjectID: subject,
		PublicID:         user.PublicID,
	}
	return out, nil
}

func (s *Store) ValidateAPIKey(ctx context.Context, apiKey string) (Identity, bool, error) {
	if s == nil {
		return Identity{}, false, ErrNoCredential
	}
	apiKey = strings.TrimSpace(apiKey)
	if apiKey == "" {
		return Identity{}, false, ErrNoCredential
	}
	hash := hashAPIKey(apiKey)
	//nolint:gosec // G202: only package-level column lists and fixed placeholders are concatenated; values are bound parameters
	row := s.db.QueryRowContext(ctx, `
SELECT
  u.id::text,
  u.subject,
  COALESCE(u.username, ''),
  COALESCE(u.email, ''),
  u.email_verified,
  COALESCE(u.name, ''),
  COALESCE(u.picture, ''),
  -- Org resolution: when the key was minted with an explicit organization_id
  -- (snapshotted from the owner's active org at creation), that org is
  -- authoritative and the key stays PINNED to it — switching the owner's
  -- active org no longer moves the key. Only keys with a NULL/0 org (created
  -- before the column, or while the owner had no active org) fall back to the
  -- owner's live active_organization_id.
  --
  -- This is the RBAC/analytics scope and it stays exactly as it was. It is
  -- NOT the payer: contract PB-8 keeps the two independent, and PB-2 requires
  -- the payer to be immutable, which a fallback to a live active org is not.
  -- The payer is billing_subject_id below.
  COALESCE(NULLIF(k.organization_id, 0), u.active_organization_id, 0),
  k.id::text,
  k.source,
  k.kind,
  k.is_system,
  COALESCE((SELECT schema_version FROM rbac_meta WHERE id = 1), 1),
  -- The payer. Snapshotted at mint (immutable, PB-2) and falling back to the
  -- bound org's mirrored public_id only for a key bound before the snapshot
  -- column existed. Crucially the join is on k.organization_id ALONE — never
  -- on the COALESCE above — so a floating key resolves NO subject and is
  -- correctly reported as unbound (PB-3, free-models-only) rather than
  -- silently spending whichever org its owner last switched to.
  COALESCE(NULLIF(k.billing_subject_id, ''), bo.public_id, ''),
  COALESCE(k.provisioning_intent_id::text, ''),
  COALESCE(pi.state, ''),
  -- The team this credential attributes to: attributedTeamSQL, shared with
  -- the owner-facing projection so a key listing reports exactly the team the
  -- next request will carry. See that function for the derivation contract.
  `+attributedTeamSQL("k")+`,
  -- The manual agent classification as it stands for THIS request (000028).
  -- Read live with the credential, never cached: an owner's reassignment
  -- applies to the next admitted request and the revision says which one.
  COALESCE(k.agent_type, ''),
  COALESCE(k.agent_key, ''),
  COALESCE(k.agent_revision, 0),
  -- Resolve live team authority in this same credential snapshot. No cache or
  -- extra round-trip: removal must refuse the key, never drop its attribution.
  -- Keep the membership predicates aligned with defaultTeamMembershipQuery.
  CASE WHEN k.default_team_id IS NULL THEN true ELSE EXISTS (
    SELECT 1 FROM rbac_assignments a
    JOIN memberships m ON m.user_id = k.user_id AND m.organization_id = k.organization_id
    JOIN organizations o ON o.id = m.organization_id
    WHERE a.principal_kind = 'user' AND a.principal_id = k.user_id::text
      AND a.scope_kind = 'team' AND a.scope_id = k.default_team_id AND a.organization_id = k.organization_id
      AND (a.expires_at IS NULL OR a.expires_at > now())
      AND m.status = 'active' AND m.deleted_at IS NULL
      AND o.archived_at IS NULL AND o.deleted_at IS NULL
      AND EXISTS (SELECT 1 FROM rbac_role_grants g JOIN rbac_permission_catalog p ON p.id = g.permission_id
                  WHERE g.role_id = a.role_id AND p.name = 'team.view')
  ) END,
  -- An agent key (000032) resolves through its service account's backing
  -- principal; a personal key through its owner. The account must be live.
  COALESCE(sa.public_id, ''),
  -- The agent's capture ceiling, live: a change applies to the next request.
  COALESCE(sa.capture_mode, ''),
  u.principal_kind,
  array_to_string(k.allowed_ips, ',')
FROM api_keys k
LEFT JOIN service_accounts sa ON sa.id = k.service_account_id
JOIN users u ON u.id = COALESCE(k.user_id, sa.principal_user_id)
LEFT JOIN organizations bo ON bo.id = k.organization_id
LEFT JOIN org_provisioning_intents pi ON pi.id = k.provisioning_intent_id
WHERE k.hash = $1
  AND ($2::bigint = 0 OR (bo.id = $2 AND bo.archived_at IS NULL AND bo.deleted_at IS NULL))
  AND k.revoked_at IS NULL
  -- Reversible disable (migration 000014) is refused with exactly the same
  -- shape as revoked/expired: no row -> ErrIdentityNotFound. Because the
  -- last_used_at write below only runs after a row is scanned, a refused
  -- attempt against a disabled key leaves last_used_at untouched.
  AND k.disabled_at IS NULL
  AND k.expires_at > now()
  AND u.deleted_at IS NULL
  AND u.disabled_at IS NULL
  AND (k.service_account_id IS NULL OR (sa.disabled_at IS NULL AND sa.deleted_at IS NULL))
  -- A disabled membership is no membership: a user-owned key bound to
  -- an org where its owner's membership is disabled never validates,
  -- whatever its own disabled_at says (an owner-switched-off key re-enabled
  -- while the membership was disabled, or a race with the disable). Same
  -- refusal shape as a disabled key.
  AND NOT EXISTS (SELECT 1 FROM memberships dm
    WHERE dm.organization_id = k.organization_id AND dm.user_id = k.user_id
      AND dm.disabled_at IS NOT NULL)
LIMIT 1`, hash, s.workspaceOrgID)
	var out Identity
	var intentID, intentState, allowedIPs string
	var defaultTeamAllowed bool
	if err := row.Scan(
		&out.ID,
		&out.Subject,
		&out.Username,
		&out.Email,
		&out.EmailVerified,
		&out.Name,
		&out.Picture,
		&out.OrganizationID,
		&out.APIKeyID,
		&out.APIKeySource,
		&out.KeyClass,
		&out.IsSystem,
		&out.RBACVersion,
		&out.BillingSubjectID,
		&intentID,
		&intentState,
		&out.TeamID,
		&out.AgentType,
		&out.AgentID,
		&out.AgentRevision,
		&defaultTeamAllowed,
		&out.ServiceAccountID,
		&out.CaptureCap,
		&out.PrincipalKind,
		&allowedIPs,
	); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Identity{}, false, ErrIdentityNotFound
		}
		return Identity{}, false, fmt.Errorf("validate auth api key: %w", err)
	}
	if err := apikey.CheckAllowedIP(splitAllowedIPs(allowedIPs), apikey.CallerIP(ctx)); err != nil {
		return Identity{}, false, err
	}
	probe := apikey.Key{
		BillingSubjectID:     out.BillingSubjectID,
		ProvisioningIntentID: intentID,
		ProvisioningState:    intentState,
	}
	if refusal := probe.ProvisioningRefusal(); refusal.Status != 0 {
		if refusal.Retryable {
			return Identity{}, false, apikey.ErrOrgProvisioningPending
		}
		return Identity{}, false, apikey.ErrOrgProvisioningFailed
	}
	if !defaultTeamAllowed {
		return Identity{}, false, apikey.ErrDefaultTeamUnavailable
	}
	out.AuthMethod = "api_key"
	s.touchAPIKeyLastUsed(ctx, out.APIKeyID)
	return out, true, nil
}

func (s *Store) PermissionSnapshot(ctx context.Context, userID string) (PermissionSnapshot, bool, error) {
	if s == nil {
		return PermissionSnapshot{}, false, ErrNoCredential
	}
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return PermissionSnapshot{}, false, ErrIdentityNotFound
	}
	userIDInt, err := strconv.ParseInt(userID, 10, 64)
	if err != nil || userIDInt <= 0 {
		return PermissionSnapshot{}, false, ErrIdentityNotFound
	}
	version, err := s.rbacVersion(ctx)
	if err != nil {
		return PermissionSnapshot{}, false, err
	}
	rows, err := s.db.QueryContext(ctx, `
WITH RECURSIVE`+roleClosureCTE+`
SELECT
  a.scope_kind,
  COALESCE(a.scope_id, 0),
  p.name
FROM rbac_assignments a
JOIN role_closure c ON c.root_id = a.role_id
JOIN rbac_role_grants g ON g.role_id = c.role_id
JOIN rbac_permission_catalog p ON p.id = g.permission_id
WHERE a.principal_kind = 'user'
  AND a.principal_id = $1
  AND ($2::bigint = 0 OR a.scope_kind NOT IN ('org', 'team')
       OR CASE WHEN a.scope_kind = 'org' THEN a.scope_id ELSE a.organization_id END = $2)
  AND (a.expires_at IS NULL OR a.expires_at > now())
  -- A membership disabled in an org is no membership there: its
  -- org-scope grants and the team-scope grants under it resolve nothing,
  -- while the rows stay for re-enable.
  AND `+notUnderDisabledMembership("a")+`
UNION
SELECT
  srg.scope_kind,
  COALESCE(srg.scope_id, 0),
  p.name
FROM rbac_scope_role_grants srg
JOIN role_closure c ON c.root_id = srg.role_id
JOIN rbac_role_grants g ON g.role_id = c.role_id
JOIN rbac_permission_catalog p ON p.id = g.permission_id
WHERE (srg.expires_at IS NULL OR srg.expires_at > now())
  AND (
    srg.scope_kind = 'platform'
    OR EXISTS (
      SELECT 1 FROM rbac_assignments a2
      WHERE a2.principal_kind = 'user'
        AND a2.principal_id = $1
        AND ($2::bigint = 0 OR a2.scope_kind NOT IN ('org', 'team')
             OR CASE WHEN a2.scope_kind = 'org' THEN a2.scope_id ELSE a2.organization_id END = $2)
        AND a2.scope_kind = srg.scope_kind
        AND a2.scope_id = srg.scope_id
        AND (a2.expires_at IS NULL OR a2.expires_at > now())
        AND `+notUnderDisabledMembership("a2")+`
    )
  )`, strconv.FormatInt(userIDInt, 10), s.workspaceOrgID)
	if err != nil {
		return PermissionSnapshot{}, false, fmt.Errorf("load auth permissions: %w", err)
	}
	defer rows.Close()

	out := PermissionSnapshot{
		UserID:      uint(userIDInt),
		Permissions: map[string]map[string]bool{},
		Version:     version,
	}
	for rows.Next() {
		var kind string
		var scopeID int64
		var permission string
		if err := rows.Scan(&kind, &scopeID, &permission); err != nil {
			return PermissionSnapshot{}, false, fmt.Errorf("scan auth permission: %w", err)
		}
		key := scopeKey(kind, scopeID)
		if out.Permissions[key] == nil {
			out.Permissions[key] = map[string]bool{}
		}
		out.Permissions[key][permission] = true
	}
	if err := rows.Err(); err != nil {
		return PermissionSnapshot{}, false, fmt.Errorf("iterate auth permissions: %w", err)
	}
	if len(out.Permissions) == 0 {
		return out, false, ErrPermissionSnapshotEmpty
	}
	return out, true, nil
}

func (s *Store) rbacVersion(ctx context.Context) (int, error) {
	var version int
	err := s.db.QueryRowContext(ctx, "SELECT COALESCE(schema_version, 1) FROM rbac_meta WHERE id = 1").Scan(&version)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 1, nil
		}
		return 0, fmt.Errorf("load auth rbac version: %w", err)
	}
	return version, nil
}

const sessionIdentityColumns = `u.id::text, u.subject, COALESCE(u.username, ''), COALESCE(u.email, ''), u.email_verified,
       COALESCE(u.name, ''), COALESCE(u.picture, ''), COALESCE(u.active_organization_id, 0),
       COALESCE((SELECT schema_version FROM rbac_meta WHERE id = 1), 1),
       COALESCE((
         SELECT ao.public_id
         FROM organizations ao
         JOIN memberships m ON m.organization_id = ao.id AND m.user_id = u.id
         WHERE ao.id = u.active_organization_id
           AND ao.deleted_at IS NULL
           AND ao.archived_at IS NULL
           AND m.status = 'active'
           AND m.deleted_at IS NULL
       ), '')`

func (s *Store) findUserForToken(ctx context.Context, issuer, subject string) (Identity, error) {
	var out Identity
	scan := func(row *sql.Row) error {
		return row.Scan(
			&out.ID, &out.Subject, &out.Username, &out.Email, &out.EmailVerified, &out.Name, &out.Picture,
			&out.OrganizationID, &out.RBACVersion, &out.BillingSubjectID,
		)
	}
	if id, err := strconv.ParseInt(subject, 10, 64); err == nil && id > 0 {
		err := scan(s.db.QueryRowContext(ctx, `
SELECT `+sessionIdentityColumns+`
FROM users u
WHERE u.id = $1 AND u.deleted_at IS NULL AND u.disabled_at IS NULL`, id))
		if err == nil {
			return out, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return Identity{}, fmt.Errorf("load auth user by id: %w", err)
		}
	}
	err := scan(s.db.QueryRowContext(ctx, `
SELECT `+sessionIdentityColumns+`
FROM users u
WHERE u.issuer = $1 AND u.subject = $2 AND u.deleted_at IS NULL AND u.disabled_at IS NULL`, issuer, subject))
	if err != nil {
		return Identity{}, err
	}
	return out, nil
}

func (s *Store) sessionBillingSubject(ctx context.Context, userID, activeOrgID int64) (string, error) {
	if s == nil || userID <= 0 || activeOrgID <= 0 {
		return "", nil
	}
	var publicID string
	err := s.db.QueryRowContext(ctx, `
SELECT COALESCE(ao.public_id, '')
FROM organizations ao
JOIN memberships m ON m.organization_id = ao.id AND m.user_id = $1
WHERE ao.id = $2
  AND ao.deleted_at IS NULL
  AND ao.archived_at IS NULL
  AND m.status = 'active'
  AND m.deleted_at IS NULL`, userID, activeOrgID).Scan(&publicID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", nil
		}
		return "", fmt.Errorf("resolve session billing subject: %w", err)
	}
	return publicID, nil
}

func (s *Store) userDisabledByID(ctx context.Context, userID int64) (bool, error) {
	if s == nil || userID <= 0 {
		return true, nil
	}
	var disabled bool
	err := s.db.QueryRowContext(ctx,
		`SELECT disabled_at IS NOT NULL OR deleted_at IS NOT NULL FROM users WHERE id = $1`, userID).Scan(&disabled)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return true, nil
		}
		return false, fmt.Errorf("check user disabled: %w", err)
	}
	return disabled, nil
}

func (s *Store) SetUserDisabled(ctx context.Context, userID int64, disabled bool) (bool, error) {
	if s == nil {
		return false, ErrNoCredential
	}
	if userID <= 0 {
		return false, ErrIdentityNotFound
	}
	var (
		res sql.Result
		err error
	)
	if disabled {
		res, err = s.db.ExecContext(ctx,
			`UPDATE users SET disabled_at = COALESCE(disabled_at, now()), disabled_source = 'admin', updated_at = now() WHERE id = $1 AND deleted_at IS NULL`, userID)
	} else {
		res, err = s.db.ExecContext(ctx,
			`UPDATE users SET disabled_at = NULL, disabled_source = NULL, updated_at = now() WHERE id = $1 AND deleted_at IS NULL`, userID)
	}
	if err != nil {
		return false, fmt.Errorf("set user disabled: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("set user disabled rows affected: %w", err)
	}
	return n > 0, nil
}

func (s *Store) DisabledUserIDs(ctx context.Context, ids []int64) (map[int64]bool, error) {
	out := make(map[int64]bool)
	if s == nil || len(ids) == 0 {
		return out, nil
	}
	parts := make([]string, 0, len(ids))
	for _, id := range ids {
		if id > 0 {
			parts = append(parts, strconv.FormatInt(id, 10))
		}
	}
	if len(parts) == 0 {
		return out, nil
	}
	rows, err := s.db.QueryContext(ctx,
		//nolint:gosec // G202: only package-level column lists and fixed placeholders are concatenated; values are bound parameters
		`SELECT id FROM users WHERE disabled_at IS NOT NULL AND deleted_at IS NULL AND id IN (`+strings.Join(parts, ",")+`)`)
	if err != nil {
		return nil, fmt.Errorf("list disabled users: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan disabled user id: %w", err)
		}
		out[id] = true
	}
	return out, rows.Err()
}

func (s *Store) CreateProviderAPIKey(ctx context.Context, orgID int64, providerID, plaintextKey string) error {
	encryptedKey, err := crypto.EncryptString(s.encryptionSecret, plaintextKey)
	if err != nil {
		return fmt.Errorf("encrypt provider API key: %w", err)
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO provider_api_keys (organization_id, provider_id, encrypted_key)
		VALUES ($1, $2, $3)
		ON CONFLICT (organization_id, provider_id) DO UPDATE SET
			encrypted_key = EXCLUDED.encrypted_key,
			updated_at = now(),
			deleted_at = NULL
	`, orgID, providerID, encryptedKey)
	return err
}

func (s *Store) GetProviderAPIKey(ctx context.Context, orgID int64, providerID string) (string, error) {
	var encryptedKey string
	err := s.db.QueryRowContext(ctx, `
		SELECT encrypted_key FROM provider_api_keys
		WHERE organization_id = $1 AND provider_id = $2 AND deleted_at IS NULL
	`, orgID, providerID).Scan(&encryptedKey)
	if errors.Is(err, sql.ErrNoRows) {
		return "", apikey.ErrNotFound
	}
	if err != nil {
		return "", err
	}
	plaintextKey, err := crypto.DecryptString(s.encryptionSecret, encryptedKey)
	if err != nil {
		return "", fmt.Errorf("decrypt provider API key: %w", err)
	}
	return plaintextKey, nil
}

func (s *Store) DeleteProviderAPIKey(ctx context.Context, orgID int64, providerID string) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE provider_api_keys SET deleted_at = now()
		WHERE organization_id = $1 AND provider_id = $2 AND deleted_at IS NULL
	`, orgID, providerID)
	return err
}

func hashAPIKey(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

func looksLikeAPIKey(token string) bool {
	trimmed := strings.TrimSpace(strings.ToLower(token))
	if trimmed == "" {
		return false
	}
	return strings.HasPrefix(trimmed, "sk_") || strings.HasPrefix(trimmed, "sk-")
}

func claimString(claims jwt.MapClaims, key string) string {
	if value, ok := claims[key].(string); ok {
		return value
	}
	return ""
}

func claimInt64(claims jwt.MapClaims, key string) int64 {
	switch value := claims[key].(type) {
	case float64:
		return int64(value)
	case int64:
		return value
	case jsonNumber:
		i, _ := strconv.ParseInt(string(value), 10, 64)
		return i
	case string:
		i, _ := strconv.ParseInt(value, 10, 64)
		return i
	default:
		return 0
	}
}

type jsonNumber string

func scopeKey(kind string, id int64) string {
	if kind == "platform" {
		return "platform:"
	}
	return kind + ":" + strconv.FormatInt(id, 10)
}

func maxInt64(a, b int64) int64 {
	if b > a {
		return b
	}
	return a
}

func normalizeIdentifier(value, fallback string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		value = fallback
	}
	if !dbutil.PgIdentRE.MatchString(value) {
		return "", fmt.Errorf("invalid postgres identifier %q", value)
	}
	return value, nil
}

func nonNilStrings(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}
