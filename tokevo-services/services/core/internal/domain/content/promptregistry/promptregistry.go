package promptregistry

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	MaxPrompts     = 500
	MaxTextBytes   = 64 << 10
	maxDescription = 300
	maxNote        = 200
)

var (
	ErrInvalid   = errors.New("invalid prompt")
	ErrNotFound  = errors.New("prompt not found")
	ErrNameTaken = errors.New("another prompt has this name")
)

var (
	nameShape     = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,47}$`)
	variableShape = regexp.MustCompile(`\{\{\s*([A-Za-z_][A-Za-z0-9_]*)\s*\}\}`)
)

type Prompt struct {
	Name          string    `json:"name" example:"support-agent"`
	Description   string    `json:"description,omitempty"`
	LiveVersion   int       `json:"live_version" example:"3"`
	LatestVersion int       `json:"latest_version" example:"4"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type Version struct {
	Name    string `json:"name" example:"support-agent"`
	Version int    `json:"version" example:"3"`
	// Live says whether this is the version that a request without a version number gets.
	Live bool   `json:"live"`
	Text string `json:"text" example:"You help the customers of {{company}}."`
	// Variables are the names in double braces, in order of appearance. The caller fills them in.
	Variables []string `json:"variables" example:"company"`
	// Tag goes in the X-Tokevo-Tag header of a model request, so that Analytics shows the cost of this version.
	Tag       string    `json:"tag" example:"prompt:support-agent@3"`
	Note      string    `json:"note,omitempty"`
	CreatedBy string    `json:"created_by,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

type Draft struct {
	Text      string
	Note      string
	CreatedBy string
}

type Repository interface {
	List(ctx context.Context, orgID uint) ([]Prompt, error)
	Get(ctx context.Context, orgID uint, name string) (*Prompt, error)
	Version(ctx context.Context, orgID uint, name string, version int) (*Version, error)
	Versions(ctx context.Context, orgID uint, name string) ([]Version, error)
	Create(ctx context.Context, orgID uint, p Prompt, first Draft) error
	AddVersion(ctx context.Context, orgID uint, name string, draft Draft, live bool) (*Prompt, error)
	SetLive(ctx context.Context, orgID uint, name string, version int) (*Prompt, error)
	Delete(ctx context.Context, orgID uint, name string) (bool, error)
}

type Service struct {
	repo Repository
	now  func() time.Time
}

func NewService(repo Repository) *Service {
	return &Service{repo: repo, now: time.Now}
}

func Tag(name string, version int) string {
	return fmt.Sprintf("prompt:%s@%d", name, version)
}

func Variables(text string) []string {
	names, seen := []string{}, map[string]bool{}
	for _, found := range variableShape.FindAllStringSubmatch(text, -1) {
		if !seen[found[1]] {
			seen[found[1]] = true
			names = append(names, found[1])
		}
	}
	return names
}

func (d Draft) checked() (Draft, error) {
	d.Note = strings.TrimSpace(d.Note)
	switch {
	case strings.TrimSpace(d.Text) == "":
		return d, fmt.Errorf("%w: text is empty", ErrInvalid)
	case len(d.Text) > MaxTextBytes:
		return d, fmt.Errorf("%w: text is longer than %d KB", ErrInvalid, MaxTextBytes>>10)
	case strings.ContainsRune(d.Text, 0) || !utf8.ValidString(d.Text):
		return d, fmt.Errorf("%w: text is not plain UTF-8", ErrInvalid)
	case utf8.RuneCountInString(d.Note) > maxNote:
		return d, fmt.Errorf("%w: note is longer than %d characters", ErrInvalid, maxNote)
	}
	return d, nil
}

func (v *Version) complete(live int) *Version {
	v.Live = v.Version == live
	v.Variables = Variables(v.Text)
	v.Tag = Tag(v.Name, v.Version)
	return v
}

func (s *Service) List(ctx context.Context, orgID uint) ([]Prompt, error) {
	return s.repo.List(ctx, orgID)
}

func (s *Service) find(ctx context.Context, orgID uint, name string) (*Prompt, error) {
	p, err := s.repo.Get(ctx, orgID, name)
	if err == nil && p == nil {
		return nil, ErrNotFound
	}
	return p, err
}

func (s *Service) Get(ctx context.Context, orgID uint, name string, version int) (*Version, error) {
	p, err := s.find(ctx, orgID, name)
	if err != nil {
		return nil, err
	}
	if version == 0 {
		version = p.LiveVersion
	}
	v, err := s.repo.Version(ctx, orgID, name, version)
	if err != nil {
		return nil, err
	}
	if v == nil {
		return nil, ErrNotFound
	}
	return v.complete(p.LiveVersion), nil
}

func (s *Service) Versions(ctx context.Context, orgID uint, name string) (*Prompt, []Version, error) {
	p, err := s.find(ctx, orgID, name)
	if err != nil {
		return nil, nil, err
	}
	versions, err := s.repo.Versions(ctx, orgID, name)
	if err != nil {
		return nil, nil, err
	}
	for i := range versions {
		versions[i].complete(p.LiveVersion)
	}
	return p, versions, nil
}

func (s *Service) Create(ctx context.Context, orgID uint, name, description string, draft Draft) (*Prompt, error) {
	name, description = strings.TrimSpace(name), strings.TrimSpace(description)
	if !nameShape.MatchString(name) {
		return nil, fmt.Errorf("%w: a name has 1 to 48 lowercase letters, digits, dots, dashes or underscores, and starts with a letter or digit", ErrInvalid)
	}
	if utf8.RuneCountInString(description) > maxDescription {
		return nil, fmt.Errorf("%w: description is longer than %d characters", ErrInvalid, maxDescription)
	}
	draft, err := draft.checked()
	if err != nil {
		return nil, err
	}
	all, err := s.repo.List(ctx, orgID)
	if err != nil {
		return nil, err
	}
	if len(all) >= MaxPrompts {
		return nil, fmt.Errorf("%w: an organization has at most %d prompts", ErrInvalid, MaxPrompts)
	}
	now := s.now().UTC()
	p := Prompt{Name: name, Description: description, LiveVersion: 1, LatestVersion: 1, CreatedAt: now, UpdatedAt: now}
	if err := s.repo.Create(ctx, orgID, p, draft); err != nil {
		return nil, err
	}
	return &p, nil
}

func (s *Service) AddVersion(ctx context.Context, orgID uint, name string, draft Draft, live bool) (*Prompt, error) {
	draft, err := draft.checked()
	if err != nil {
		return nil, err
	}
	return s.repo.AddVersion(ctx, orgID, name, draft, live)
}

func (s *Service) SetLive(ctx context.Context, orgID uint, name string, version int) (*Prompt, error) {
	if version < 1 {
		return nil, fmt.Errorf("%w: version must be 1 or more", ErrInvalid)
	}
	return s.repo.SetLive(ctx, orgID, name, version)
}

func (s *Service) Delete(ctx context.Context, orgID uint, name string) error {
	gone, err := s.repo.Delete(ctx, orgID, name)
	if err == nil && !gone {
		return ErrNotFound
	}
	return err
}
