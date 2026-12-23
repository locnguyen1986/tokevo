package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"tokevo/auth/internal/domain/apikey"
)

func (s *Store) SetAPIKeyAgent(ctx context.Context, keyID string, expectedRevision int64, agentType, agentLabel, agentKey string, actorUserID int64) (apikey.Key, bool, error) {
	if s == nil {
		return apikey.Key{}, false, ErrNoCredential
	}
	if _, err := uuid.Parse(keyID); err != nil {
		return apikey.Key{}, false, nil
	}
	key, err := scanAPIKey(s.db.QueryRowContext(ctx, `
UPDATE api_keys
SET agent_type = NULLIF($3, ''),
    agent_label = NULLIF($4, ''),
    agent_key = NULLIF($5, ''),
    agent_revision = agent_revision + 1,
    agent_assigned_at = now(),
    agent_assigned_by = NULLIF($6, 0),
    updated_at = now()
WHERE id = $1::uuid
  AND revoked_at IS NULL
  AND agent_revision = $2
RETURNING `+apiKeyColumns, keyID, expectedRevision, strings.TrimSpace(agentType), agentLabel, strings.TrimSpace(agentKey), actorUserID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return apikey.Key{}, false, nil
		}
		return apikey.Key{}, false, fmt.Errorf("set auth api key agent: %w", err)
	}
	return key, true, nil
}

type AgentKeyView struct {
	ID            string
	Name          string
	Kind          string
	IsSystem      bool
	OwnerUserID   int64
	OwnerEmail    string
	OwnerName     string
	DefaultTeamID int64
	AgentType     string
	AgentLabel    string
	AgentKey      string
	AgentRevision int64
	RevokedAt     *time.Time
	DisabledAt    *time.Time
	ExpiresAt     time.Time
	CreatedAt     time.Time
}

func (s *Store) ListOrganizationAgentKeys(ctx context.Context, orgID int64) ([]AgentKeyView, error) {
	if s == nil {
		return nil, ErrNoCredential
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT k.id::text, k.name, k.kind, k.is_system, COALESCE(k.user_id, 0),
       COALESCE(u.email, ''), COALESCE(u.name, ''), COALESCE(k.default_team_id, 0),
       COALESCE(k.agent_type, ''), COALESCE(k.agent_label, ''), COALESCE(k.agent_key, ''), COALESCE(k.agent_revision, 0),
       k.revoked_at, k.disabled_at, k.expires_at, k.created_at
FROM api_keys k
LEFT JOIN users u ON u.id = k.user_id
WHERE k.organization_id = $1
ORDER BY k.created_at ASC, k.id ASC`, orgID)
	if err != nil {
		return nil, fmt.Errorf("list organization agent keys: %w", err)
	}
	defer rows.Close()
	return scanAgentKeyViews(rows)
}

func (s *Store) ListUserAgentKeys(ctx context.Context, userID, orgID int64) ([]AgentKeyView, error) {
	if s == nil {
		return nil, ErrNoCredential
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT k.id::text, k.name, k.kind, k.is_system, COALESCE(k.user_id, 0),
       COALESCE(u.email, ''), COALESCE(u.name, ''), COALESCE(k.default_team_id, 0),
       COALESCE(k.agent_type, ''), COALESCE(k.agent_label, ''), COALESCE(k.agent_key, ''), COALESCE(k.agent_revision, 0),
       k.revoked_at, k.disabled_at, k.expires_at, k.created_at
FROM api_keys k
LEFT JOIN users u ON u.id = k.user_id
WHERE k.user_id = $1 AND k.organization_id = $2
ORDER BY k.created_at ASC, k.id ASC`, userID, orgID)
	if err != nil {
		return nil, fmt.Errorf("list user agent keys: %w", err)
	}
	defer rows.Close()
	return scanAgentKeyViews(rows)
}

func scanAgentKeyViews(rows *sql.Rows) ([]AgentKeyView, error) {
	out := []AgentKeyView{}
	for rows.Next() {
		var v AgentKeyView
		if err := rows.Scan(&v.ID, &v.Name, &v.Kind, &v.IsSystem, &v.OwnerUserID,
			&v.OwnerEmail, &v.OwnerName, &v.DefaultTeamID,
			&v.AgentType, &v.AgentLabel, &v.AgentKey, &v.AgentRevision,
			&v.RevokedAt, &v.DisabledAt, &v.ExpiresAt, &v.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan agent key view: %w", err)
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

type AgentIdentityView struct {
	AgentKey       string
	AgentType      string
	AgentLabel     string
	LastAssignedAt time.Time
}

func (s *Store) ListOrganizationAgentIdentities(ctx context.Context, orgID int64) ([]AgentIdentityView, error) {
	if s == nil {
		return nil, ErrNoCredential
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT DISTINCT ON (agent_key) agent_key, COALESCE(agent_type, ''), COALESCE(agent_label, ''), assigned_at
FROM api_key_agent_revisions
WHERE organization_id = $1 AND agent_key IS NOT NULL
ORDER BY agent_key, assigned_at DESC, revision DESC`, orgID)
	if err != nil {
		return nil, fmt.Errorf("list organization agent identities: %w", err)
	}
	defer rows.Close()
	out := []AgentIdentityView{}
	for rows.Next() {
		var v AgentIdentityView
		if err := rows.Scan(&v.AgentKey, &v.AgentType, &v.AgentLabel, &v.LastAssignedAt); err != nil {
			return nil, fmt.Errorf("scan agent identity: %w", err)
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
