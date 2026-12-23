package clienttelemetry

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"
)

const MaxRecords = 2000

type Scope struct {
	UserID                 uint
	OrganizationID, TeamID *uint
	APIKeyID               *string
}

type Event struct {
	ID         string
	Scope      Scope
	Signal     string
	Client     string
	Name       string
	Kind       Kind
	Operation  string
	Model      string
	OccurredAt time.Time
	DurationMS *float64
	Failed     bool
	Data       json.RawMessage
	SessionID  string
	LaunchID   string
	PromptID   string
	RequestRef string
	Attrs      map[string]string
	Numeric    *float64
	Delta      bool
	PromptText string           `json:"-"`
	Tokens     map[string]int64 `json:"-"`
}

const MaxPromptLength = 16384

type Repository interface {
	Store(context.Context, []Event) error
}

type Sample struct {
	Client, Signal, Name string
	Kind                 Kind
	Count                int64
}

type SampleRecorder interface {
	RecordSamples(context.Context, []Sample) error
}

type ExportContext struct {
	Client   string
	LaunchID string
}

type ParseResult struct {
	Events   []Event
	Rejected int64
	Samples  []Sample
}

type CapturePolicy interface {
	PromptCaptureEnabled(ctx context.Context, organizationID uint) bool
}

type Service struct {
	repo    Repository
	capture CapturePolicy
}

func NewService(repo Repository) *Service { return &Service{repo: repo} }

func NewServiceWithCapture(repo Repository, capture CapturePolicy) *Service {
	return &Service{repo: repo, capture: capture}
}

func (s *Service) Ingest(ctx context.Context, scope Scope, events []Event) error {
	return s.IngestExport(ctx, scope, &ParseResult{Events: events})
}

func (s *Service) IngestExport(ctx context.Context, scope Scope, result *ParseResult) error {
	if scope.UserID == 0 || scope.OrganizationID == nil || *scope.OrganizationID == 0 {
		return errors.New("authenticated telemetry organization and principal required")
	}
	if result == nil {
		return nil
	}
	events := result.Events
	if len(events) > MaxRecords {
		return errors.New("telemetry batch exceeds record limit")
	}
	if s == nil || s.repo == nil {
		if len(events) == 0 {
			return nil
		}
		return errors.New("client telemetry persistence unavailable")
	}
	if len(events) == 0 {
		s.recordSamples(ctx, result.Samples)
		return nil
	}
	keepPrompts := s.capture != nil && s.capture.PromptCaptureEnabled(ctx, *scope.OrganizationID)
	owned := make([]Event, len(events))
	for i, event := range events {
		event.Scope = scope
		if !keepPrompts {
			event.PromptText = ""
		}
		identity, _ := json.Marshal(struct {
			Scope      Scope
			Signal, ID string
		}{scope, event.Signal, event.ID})
		hash := sha256.Sum256(identity)
		event.ID = hex.EncodeToString(hash[:])
		owned[i] = event
	}
	if err := s.repo.Store(ctx, owned); err != nil {
		return err
	}
	s.recordSamples(ctx, result.Samples)
	return nil
}

func (s *Service) recordSamples(ctx context.Context, samples []Sample) {
	if len(samples) == 0 {
		return
	}
	if rec, ok := s.repo.(SampleRecorder); ok {
		_ = rec.RecordSamples(ctx, samples)
	}
}
