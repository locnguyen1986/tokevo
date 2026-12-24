package computer

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	hostSuffix = ".connect.tokevo.internal"
	maxName    = 80
	maxModels  = 200
	maxModel   = 200
	maxPerUser = 20
	seenEvery  = time.Minute
)

var (
	ErrInvalid   = errors.New("invalid computer")
	ErrNameTaken = errors.New("a computer with this name is registered already, and this is not it: choose another name, or have an administrator remove it")
	ErrTooMany   = fmt.Errorf("one person can connect at most %d computers", maxPerUser)
	ErrUnknown   = errors.New("this computer is not registered")
)

// Computer is a machine that serves its local models through an outgoing connection.
type Computer struct {
	ID             string   `json:"id" example:"cmp-4f1c09ab72de"`
	Name           string   `json:"name" example:"studio-mac"`
	OrganizationID uint     `json:"organization_id"`
	UserID         uint     `json:"user_id"`
	Models         []string `json:"models"`
	// BaseURL is the provider address that reaches the computer.
	BaseURL    string    `json:"base_url" example:"http://cmp-4f1c09ab72de.connect.tokevo.internal/v1"`
	Online     bool      `json:"online"`
	CreatedAt  time.Time `json:"created_at"`
	LastSeenAt time.Time `json:"last_seen_at"`
	SecretHash string    `json:"-"`
}

type Owner struct {
	OrganizationID uint
	UserID         uint
}

type Repository interface {
	List(ctx context.Context) ([]Computer, error)
	Get(ctx context.Context, id string) (*Computer, error)
	GetByName(ctx context.Context, owner Owner, name string) (*Computer, error)
	Count(ctx context.Context, owner Owner) (int, error)
	Create(ctx context.Context, c Computer) error
	Update(ctx context.Context, id string, models []string, seen time.Time) error
	Seen(ctx context.Context, id string, at time.Time) error
	Delete(ctx context.Context, id string) (bool, error)
}

type Service struct {
	repo  Repository
	relay *Relay
}

func NewService(repo Repository, relay *Relay) *Service {
	return &Service{repo: repo, relay: relay}
}

func (s *Service) Register(ctx context.Context, owner Owner, name, secret string, models []string) (Computer, string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > maxName {
		return Computer{}, "", fmt.Errorf("%w: name must be 1 to %d characters", ErrInvalid, maxName)
	}
	if len(models) == 0 || len(models) > maxModels {
		return Computer{}, "", fmt.Errorf("%w: name 1 to %d models", ErrInvalid, maxModels)
	}
	for _, model := range models {
		if strings.TrimSpace(model) == "" || len(model) > maxModel {
			return Computer{}, "", fmt.Errorf("%w: a model id must be 1 to %d characters", ErrInvalid, maxModel)
		}
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	known, err := s.repo.GetByName(ctx, owner, name)
	if err != nil {
		return Computer{}, "", err
	}
	if known != nil {
		if !known.is(secret) {
			return Computer{}, "", ErrNameTaken
		}
		if err := s.repo.Update(ctx, known.ID, models, now); err != nil {
			return Computer{}, "", err
		}
		known.Models, known.LastSeenAt = models, now
		return s.shown(*known), "", nil
	}
	count, err := s.repo.Count(ctx, owner)
	if err != nil {
		return Computer{}, "", err
	}
	if count >= maxPerUser {
		return Computer{}, "", ErrTooMany
	}
	fresh := "tkc_" + random(24)
	c := Computer{ID: "cmp-" + random(8), Name: name, OrganizationID: owner.OrganizationID, UserID: owner.UserID,
		Models: models, CreatedAt: now, LastSeenAt: now, SecretHash: hash(fresh)}
	if err := s.repo.Create(ctx, c); err != nil {
		return Computer{}, "", err
	}
	return s.shown(c), fresh, nil
}

func (s *Service) Next(ctx context.Context, owner Owner, id, secret string, wait time.Duration) (*Job, error) {
	c, err := s.authenticate(ctx, owner, id, secret)
	if err != nil {
		return nil, err
	}
	if now := time.Now().UTC(); now.Sub(c.LastSeenAt) > seenEvery {
		if err := s.repo.Seen(ctx, id, now); err != nil {
			return nil, err
		}
	}
	return s.relay.next(ctx, id, wait), nil
}

func (s *Service) Answer(ctx context.Context, owner Owner, id, secret, jobID string, body Stream) error {
	if _, err := s.authenticate(ctx, owner, id, secret); err != nil {
		return err
	}
	return s.relay.answer(ctx, id, jobID, body)
}

func (s *Service) List(ctx context.Context) ([]Computer, error) {
	all, err := s.repo.List(ctx)
	if err != nil {
		return nil, err
	}
	for i := range all {
		all[i] = s.shown(all[i])
	}
	return all, nil
}

func (s *Service) Delete(ctx context.Context, id string) (bool, error) {
	found, err := s.repo.Delete(ctx, id)
	if err == nil {
		s.relay.drop(id)
	}
	return found, err
}

func (s *Service) authenticate(ctx context.Context, owner Owner, id, secret string) (*Computer, error) {
	c, err := s.repo.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if c == nil || c.OrganizationID != owner.OrganizationID || c.UserID != owner.UserID || !c.is(secret) {
		return nil, ErrUnknown
	}
	return c, nil
}

func (s *Service) shown(c Computer) Computer {
	c.BaseURL = "http://" + c.ID + hostSuffix + "/v1"
	c.Online = s.relay.online(c.ID)
	return c
}

func (c Computer) is(secret string) bool {
	return secret != "" && subtle.ConstantTimeCompare([]byte(hash(secret)), []byte(c.SecretHash)) == 1
}

func hash(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

func random(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
