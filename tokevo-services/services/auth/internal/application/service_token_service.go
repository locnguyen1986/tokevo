package application

import (
	"context"
	"errors"
	"fmt"
	"time"

	"tokevo/auth/internal/domain/servicetoken"
)

type ServiceTokenRepository interface {
	CreateServiceToken(ctx context.Context, token servicetoken.Token, hash string) (servicetoken.Token, error)
	ListServiceTokens(ctx context.Context, serviceName, audience string) ([]servicetoken.Token, error)
	RevokeServiceToken(ctx context.Context, tokenID string, revokedAt time.Time) error
	ValidateServiceToken(ctx context.Context, rawToken string) (servicetoken.Token, error)
}

type ServiceTokenService struct {
	repo ServiceTokenRepository
	now  func() time.Time
}

func NewServiceTokenService(repo ServiceTokenRepository) *ServiceTokenService {
	return &ServiceTokenService{repo: repo, now: time.Now}
}

type IssuedToken struct {
	Token  servicetoken.Token `json:"token"`
	Secret string             `json:"secret"`
}

func (s *ServiceTokenService) Issue(ctx context.Context, in servicetoken.IssueInput) (IssuedToken, error) {
	if s == nil || s.repo == nil {
		return IssuedToken{}, errors.New("service token service is not initialized")
	}
	if err := in.Validate(); err != nil {
		return IssuedToken{}, err
	}
	secret, hash, err := servicetoken.GenerateSecret()
	if err != nil {
		return IssuedToken{}, fmt.Errorf("generate service token secret: %w", err)
	}
	created := servicetoken.Token{
		ServiceName: in.ServiceName,
		Audience:    in.Audience,
		Scopes:      in.Scopes,
		Prefix:      servicetoken.Prefix,
		Suffix:      servicetoken.SuffixOf(secret),
		ExpiresAt:   s.now().Add(in.TTL).UTC(),
	}
	stored, err := s.repo.CreateServiceToken(ctx, created, hash)
	if err != nil {
		return IssuedToken{}, err
	}
	stored.Prefix = servicetoken.Prefix
	stored.Suffix = created.Suffix
	return IssuedToken{Token: stored, Secret: secret}, nil
}

func (s *ServiceTokenService) List(ctx context.Context, serviceName, audience string) ([]servicetoken.Token, error) {
	if s == nil || s.repo == nil {
		return nil, errors.New("service token service is not initialized")
	}
	return s.repo.ListServiceTokens(ctx, serviceName, audience)
}

func (s *ServiceTokenService) Revoke(ctx context.Context, tokenID string) error {
	if s == nil || s.repo == nil {
		return errors.New("service token service is not initialized")
	}
	return s.repo.RevokeServiceToken(ctx, tokenID, s.now())
}

func (s *ServiceTokenService) Validate(ctx context.Context, rawToken string) (servicetoken.Token, error) {
	if s == nil || s.repo == nil {
		return servicetoken.Token{}, errors.New("service token service is not initialized")
	}
	return s.repo.ValidateServiceToken(ctx, rawToken)
}
