package application

import (
	"context"
	"errors"
	"fmt"

	"tokevo/auth/internal/domain/apikey"
	"tokevo/auth/internal/domain/identity"
	"tokevo/contract/agentattr"
)

var ErrAgentUnsupported = errors.New("agent classification is unavailable on this deployment")

type AgentRepository interface {
	SetAPIKeyAgent(ctx context.Context, keyID string, expectedRevision int64, agentType, agentLabel, agentKey string, actorUserID int64) (apikey.Key, bool, error)
}

type SetAgentInput struct {
	AgentType        string
	AgentLabel       string
	ExpectedRevision int64
}

func normalizeAgent(rawType, rawLabel string) (agentType, agentLabel, agentKey string, err error) {
	typ, label, key, nerr := agentattr.Normalize(rawType, rawLabel)
	if nerr != nil {
		return "", "", "", fmt.Errorf("%w: %w", apikey.ErrInvalidRequest, nerr)
	}
	return string(typ), label, key, nil
}

func (s *APIKeyService) SetAgent(ctx context.Context, user identity.User, keyID string, in SetAgentInput) (apikey.Key, error) {
	if s == nil || s.repo == nil {
		return apikey.Key{}, ErrAuthDisabled
	}
	agentRepo, ok := s.repo.(AgentRepository)
	if !ok {
		return apikey.Key{}, ErrAgentUnsupported
	}
	key, err := s.findOwnedKey(ctx, user, keyID)
	if err != nil {
		return apikey.Key{}, err
	}
	if key.RevokedAt != nil {
		return apikey.Key{}, apikey.ErrRevoked
	}
	if err := apikey.RequireBoundForMutation(key); err != nil {
		return apikey.Key{}, err
	}
	if key.Kind == apikey.KindManagement {
		return apikey.Key{}, apikey.ErrAgentNotApplicable
	}
	agentType, agentLabel, agentKey, err := normalizeAgent(in.AgentType, in.AgentLabel)
	if err != nil {
		return apikey.Key{}, err
	}
	if in.ExpectedRevision < 0 {
		return apikey.Key{}, fmt.Errorf("%w: expected_revision must be zero or positive", apikey.ErrInvalidRequest)
	}
	if in.ExpectedRevision != key.AgentRevision {
		return apikey.Key{}, apikey.ErrAgentRevisionStale
	}
	updated, ok, err := agentRepo.SetAPIKeyAgent(ctx, key.ID, in.ExpectedRevision, agentType, agentLabel, agentKey, user.ID)
	if err != nil {
		return apikey.Key{}, err
	}
	if !ok {
		current, err := s.findOwnedKey(ctx, user, key.ID)
		if err != nil {
			return apikey.Key{}, err
		}
		if current.RevokedAt != nil {
			return apikey.Key{}, apikey.ErrRevoked
		}
		if current.AgentRevision != in.ExpectedRevision {
			return apikey.Key{}, apikey.ErrAgentRevisionStale
		}
		return apikey.Key{}, apikey.ErrConflict
	}
	return updated, nil
}
