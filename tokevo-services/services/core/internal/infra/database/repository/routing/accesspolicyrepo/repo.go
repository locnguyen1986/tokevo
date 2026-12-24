package accesspolicyrepo

import (
	"context"
	"encoding/json"

	"gorm.io/gorm"

	"tokevo/contract/utils/platformerrors"
	"tokevo/core/internal/domain/routing/accesspolicy"
	"tokevo/core/internal/domain/routing/modelrouter"
)

type PostgresRepository struct {
	db *gorm.DB
}

func NewPostgresRepository(db *gorm.DB) *PostgresRepository {
	return &PostgresRepository{db: db}
}

var _ modelrouter.AccessPolicies = (*PostgresRepository)(nil)

type policyRow struct {
	ScopeKind        string `gorm:"column:scope_kind"`
	AllowedModels    []byte `gorm:"column:allowed_models"`
	AllowedProviders []byte `gorm:"column:allowed_providers"`
	EnforcementMode  string `gorm:"column:enforcement_mode"`
}

const applicableSQL = `SELECT scope_kind, allowed_models, allowed_providers, enforcement_mode
FROM access_policies
WHERE enabled AND (
	scope_kind = 'platform'
	OR (scope_kind = 'org' AND target_org_id = @org)
	OR (scope_kind = 'team' AND organization_id = @org AND target_team_id = @team)
	OR (scope_kind = 'user' AND organization_id = @org AND target_user_id = @user)
	OR (scope_kind = 'api_key' AND organization_id = @org AND target_api_key_id::text = @key)
)`

func (r *PostgresRepository) Load(ctx context.Context, subject modelrouter.Subject) (accesspolicy.Set, error) {
	var team any
	if subject.TeamID != nil {
		team = *subject.TeamID
	}
	var rows []policyRow
	err := r.db.WithContext(ctx).Raw(applicableSQL, map[string]any{
		"org":  subject.OrganizationID,
		"team": team,
		"user": subject.UserID,
		"key":  subject.APIKeyID,
	}).Scan(&rows).Error
	if err != nil {
		return accesspolicy.Set{}, platformerrors.AsErrorWithUUID(ctx, platformerrors.LayerRepository, err,
			"failed to load access policies", "6d2a9f14-8c3e-4b71-a0d5-1e9f7b2c4a01")
	}
	policies := make([]accesspolicy.Policy, 0, len(rows))
	for _, row := range rows {
		p := accesspolicy.Policy{
			ScopeKind:       accesspolicy.ScopeKind(row.ScopeKind),
			EnforcementMode: accesspolicy.EnforcementMode(row.EnforcementMode),
		}
		if err := decodeList(row.AllowedModels, &p.AllowedModels); err != nil {
			return accesspolicy.Set{}, platformerrors.AsErrorWithUUID(ctx, platformerrors.LayerRepository, err,
				"access policy has an unreadable allowed_models list", "6d2a9f14-8c3e-4b71-a0d5-1e9f7b2c4a02")
		}
		if err := decodeList(row.AllowedProviders, &p.AllowedProviders); err != nil {
			return accesspolicy.Set{}, platformerrors.AsErrorWithUUID(ctx, platformerrors.LayerRepository, err,
				"access policy has an unreadable allowed_providers list", "6d2a9f14-8c3e-4b71-a0d5-1e9f7b2c4a03")
		}
		policies = append(policies, p)
	}
	return accesspolicy.NewSet(policies...), nil
}

func decodeList(raw []byte, into *[]string) error {
	if len(raw) == 0 {
		return nil
	}
	return json.Unmarshal(raw, into)
}
