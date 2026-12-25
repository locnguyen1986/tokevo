package projectcost

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

const (
	MaxProjects = 200
	MaxSources  = 50
	MaxWindow   = 92 * 24 * time.Hour
	maxName     = 80
	maxLabel    = 128
)

type SourceKind string

const (
	SourceTag    SourceKind = "tag"
	SourceAPIKey SourceKind = "api_key"
)

var (
	ErrInvalid   = errors.New("invalid project")
	ErrNotFound  = errors.New("project not found")
	ErrNameTaken = errors.New("another project has this name")
	ErrSourceIn  = errors.New("a source belongs to one project")
)

var tagShape = regexp.MustCompile(`^[a-z0-9][a-z0-9._:/@-]{0,63}$`)

var maxBudget = decimal.New(1, 9)

type Source struct {
	// Kind is `tag` or `api_key`.
	Kind SourceKind `json:"kind" example:"tag"`
	// Value is the request tag, or the id of the API key.
	Value string `json:"value" example:"repo:acme/web"`
	// Label is the name shown for an API key.
	Label string `json:"label,omitempty"`
}

type Project struct {
	ID   string `json:"id" example:"prj_3f0c8f0e5f6b4b0f"`
	Name string `json:"name" example:"Web shop"`
	// MonthlyBudgetUSD is only compared with the cost. It never stops a request.
	MonthlyBudgetUSD *decimal.Decimal `json:"monthly_budget_usd" swaggertype:"string" example:"500"`
	Sources          []Source         `json:"sources"`
	ArchivedAt       *time.Time       `json:"archived_at,omitempty"`
	CreatedAt        time.Time        `json:"created_at"`
	UpdatedAt        time.Time        `json:"updated_at"`
}

type Draft struct {
	Name             string
	MonthlyBudgetUSD *decimal.Decimal
	Sources          []Source
}

type Repository interface {
	List(ctx context.Context, orgID uint) ([]Project, error)
	Create(ctx context.Context, orgID uint, id string, draft Draft) (*Project, error)
	Update(ctx context.Context, orgID uint, id string, draft Draft) (*Project, error)
	SetArchived(ctx context.Context, orgID uint, id string, archived bool) (*Project, error)
	Cells(ctx context.Context, orgID uint, from, middle, to time.Time, userID string) ([]Cell, error)
	Teams(ctx context.Context, orgID uint, id string, from, middle, to time.Time) ([]TeamCell, error)
	Outcomes(ctx context.Context, orgID uint, from, to time.Time) (map[string]Outcomes, error)
	UnassignedRepositories(ctx context.Context, orgID uint, from, to time.Time, limit int) ([]Suggestion, error)
}

type Service struct {
	repo Repository
	now  func() time.Time
}

func NewService(repo Repository) *Service {
	return &Service{repo: repo, now: time.Now}
}

func (s *Service) WithClock(now func() time.Time) *Service {
	s.now = now
	return s
}

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, args...))
}

func (s Source) checked() (Source, error) {
	s.Value, s.Label = strings.ToLower(strings.TrimSpace(s.Value)), strings.TrimSpace(s.Label)
	switch s.Kind {
	case SourceTag:
		if !tagShape.MatchString(s.Value) {
			return s, invalid("%q is not a request tag", s.Value)
		}
		s.Label = ""
	case SourceAPIKey:
		id, err := uuid.Parse(s.Value)
		if err != nil {
			return s, invalid("%q is not the id of an API key", s.Value)
		}
		s.Value = id.String()
		if utf8.RuneCountInString(s.Label) > maxLabel {
			return s, invalid("a key's label has at most %d characters", maxLabel)
		}
	default:
		return s, invalid("a source is a tag or an api_key")
	}
	return s, nil
}

func (d Draft) checked() (Draft, error) {
	d.Name = strings.TrimSpace(d.Name)
	if n := utf8.RuneCountInString(d.Name); n < 1 || n > maxName {
		return d, invalid("a name has 1 to %d characters", maxName)
	}
	if strings.ContainsFunc(d.Name, func(r rune) bool { return r < ' ' || r == utf8.RuneError }) {
		return d, invalid("a name is one line of text")
	}
	if b := d.MonthlyBudgetUSD; b != nil {
		if !b.IsPositive() || b.GreaterThan(maxBudget) || !b.Equal(b.Round(2)) {
			return d, invalid("a monthly budget is an amount above 0 with at most two decimals")
		}
	}
	if len(d.Sources) > MaxSources {
		return d, invalid("a project has at most %d sources", MaxSources)
	}
	sources, seen := make([]Source, 0, len(d.Sources)), map[Source]bool{}
	for _, raw := range d.Sources {
		source, err := raw.checked()
		if err != nil {
			return d, err
		}
		identity := Source{Kind: source.Kind, Value: source.Value}
		if !seen[identity] {
			seen[identity] = true
			sources = append(sources, source)
		}
	}
	d.Sources = sources
	return d, nil
}

func (s *Service) List(ctx context.Context, orgID uint) ([]Project, error) {
	return s.repo.List(ctx, orgID)
}

func (s *Service) Create(ctx context.Context, orgID uint, draft Draft) (*Project, error) {
	draft, err := draft.checked()
	if err != nil {
		return nil, err
	}
	return s.repo.Create(ctx, orgID, "prj_"+strings.ReplaceAll(uuid.NewString(), "-", ""), draft)
}

func (s *Service) Update(ctx context.Context, orgID uint, id string, draft Draft) (*Project, error) {
	draft, err := draft.checked()
	if err != nil {
		return nil, err
	}
	return s.repo.Update(ctx, orgID, id, draft)
}

func (s *Service) SetArchived(ctx context.Context, orgID uint, id string, archived bool) (*Project, error) {
	return s.repo.SetArchived(ctx, orgID, id, archived)
}

type Suggestion struct {
	Tag      string          `json:"tag" example:"repo:acme/web"`
	Requests int64           `json:"requests"`
	CostUSD  decimal.Decimal `json:"cost_usd" swaggertype:"string" example:"12.5"`
}

func (s *Service) Suggestions(ctx context.Context, orgID uint) ([]Suggestion, error) {
	now := s.now().UTC()
	return s.repo.UnassignedRepositories(ctx, orgID, now.AddDate(0, 0, -30), now, 10)
}
