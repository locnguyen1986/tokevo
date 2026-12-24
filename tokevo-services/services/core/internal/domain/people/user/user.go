package user

import (
	"context"
	"errors"
	"time"

	"github.com/rs/zerolog/log"
)

type User struct {
	ID           uint
	AuthProvider string
	Issuer       string
	Subject      string
	Username     *string
	Email        *string
	Name         *string
	Picture      *string
	LastLoginAt  *time.Time
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

type Identity struct {
	Provider string
	Issuer   string
	Subject  string
	Username *string
	Email    *string
	Name     *string
	Picture  *string
}

type ListParams struct {
	Limit  int
	Offset int
	Search string
	IDs    []uint
}

type ListResult struct {
	Users []*User
	Total int64
}

type Repository interface {
	FindByIssuerAndSubject(ctx context.Context, issuer, subject string) (*User, error)
	FindByID(ctx context.Context, id uint) (*User, error)
	FindByEmail(ctx context.Context, email string) (*User, error)
	List(ctx context.Context, params ListParams) (*ListResult, error)
	Upsert(ctx context.Context, user *User) (*User, error)
	ProvisionByID(ctx context.Context, user *User) (*User, error)
	UpdateLastLogin(ctx context.Context, id uint) error
	RenameServicePrincipal(ctx context.Context, id uint, name string) error
}

var ErrInvalidIdentity = errors.New("invalid identity: issuer and subject are required")

type PostUpsertHook func(ctx context.Context, u *User) error

type Service struct {
	repo               Repository
	postUpsertHooks    []PostUpsertHook
	principalRegistrar PrincipalRegistrar
}

func NewService(repo Repository) *Service {
	return &Service{repo: repo}
}

func (s *Service) AddPostUpsertHook(hook PostUpsertHook) {
	if hook == nil {
		return
	}
	s.postUpsertHooks = append(s.postUpsertHooks, hook)
}

func (s *Service) EnsureUser(ctx context.Context, identity Identity) (*User, error) {
	if identity.Issuer == "" || identity.Subject == "" {
		return nil, ErrInvalidIdentity
	}

	authProvider := identity.Provider
	if authProvider == "" {
		authProvider = "github"
	}

	user := &User{
		AuthProvider: authProvider,
		Issuer:       identity.Issuer,
		Subject:      identity.Subject,
		Username:     identity.Username,
		Email:        identity.Email,
		Name:         identity.Name,
		Picture:      identity.Picture,
	}

	persisted, err := s.repo.Upsert(ctx, user)
	if err != nil || persisted == nil {
		return persisted, err
	}

	s.firePostUpsertHooks(ctx, persisted)
	return persisted, nil
}

func (s *Service) firePostUpsertHooks(ctx context.Context, u *User) {
	for _, hook := range s.postUpsertHooks {
		if hookErr := hook(ctx, u); hookErr != nil {
			log.Warn().Err(hookErr).Uint("user_id", u.ID).Msg("[user-service] post-upsert hook failed")
		}
	}
}

func (s *Service) ProvisionByID(ctx context.Context, u *User) (*User, error) {
	if u == nil || u.ID == 0 || u.Issuer == "" || u.Subject == "" {
		return nil, ErrInvalidIdentity
	}
	if u.AuthProvider == "" {
		u.AuthProvider = "keycloak"
	}
	persisted, err := s.repo.ProvisionByID(ctx, u)
	if err != nil || persisted == nil {
		return persisted, err
	}
	s.firePostUpsertHooks(ctx, persisted)
	return persisted, nil
}

func (s *Service) ProvisionServicePrincipalByID(ctx context.Context, u *User) (*User, error) {
	if u == nil || u.ID == 0 || u.Issuer == "" || u.Subject == "" {
		return nil, ErrInvalidIdentity
	}
	u.AuthProvider = "service_account"
	return s.repo.ProvisionByID(ctx, u)
}

func (s *Service) SyncServicePrincipalName(ctx context.Context, u *User, name string) error {
	if u == nil || u.AuthProvider != "service_account" || name == "" {
		return nil
	}
	if u.Name != nil && *u.Name == name {
		return nil
	}
	if err := s.repo.RenameServicePrincipal(ctx, u.ID, name); err != nil {
		return err
	}
	u.Name = &name
	return nil
}

func (s *Service) GetByID(ctx context.Context, id uint) (*User, error) {
	return s.repo.FindByID(ctx, id)
}

func (s *Service) GetByIssuerAndSubject(ctx context.Context, issuer, subject string) (*User, error) {
	return s.repo.FindByIssuerAndSubject(ctx, issuer, subject)
}

func (s *Service) List(ctx context.Context, params ListParams) (*ListResult, error) {
	return s.repo.List(ctx, params)
}

func (s *Service) FindByEmail(ctx context.Context, email string) (*User, error) {
	return s.repo.FindByEmail(ctx, email)
}

func (s *Service) UpdateLastLogin(ctx context.Context, id uint) error {
	return s.repo.UpdateLastLogin(ctx, id)
}

type PrincipalRegistrar interface {
	RegisterPrincipal(ctx context.Context, identity Identity) (uint, error)
}

func (s *Service) SetPrincipalRegistrar(r PrincipalRegistrar) {
	if s != nil {
		s.principalRegistrar = r
	}
}
