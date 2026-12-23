package usagetracking

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"github.com/lib/pq"
	"github.com/rs/zerolog"

	"tokevo/core/internal/domain/limits/usagelimits"
	"tokevo/core/internal/domain/usage/tokenusage"
)

var recordRetryBackoff = []time.Duration{200 * time.Millisecond, time.Second}

type UsageLimitFinalizer interface {
	FinalizeReservationGroup(ctx context.Context, groupID string, actual usagelimits.Amount) error
}

type SubjectResolver interface {
	ResolveSubject(ctx context.Context, userID uint, explicitOrgID, explicitTeamID *uint) usagelimits.Subject
}

type Service struct {
	tokenUsageSvc       *tokenusage.Service
	usageLimitFinalizer UsageLimitFinalizer
	subjectResolver     SubjectResolver
	logger              zerolog.Logger

	journal   JournalIntake
	writerCfg WriterConfig
	writer    atomic.Pointer[batchWriter]
}

func NewService(
	tokenUsageSvc *tokenusage.Service,
	usageLimitFinalizer UsageLimitFinalizer,
	subjectResolver SubjectResolver,
	logger zerolog.Logger,
) *Service {
	return &Service{
		tokenUsageSvc:       tokenUsageSvc,
		usageLimitFinalizer: usageLimitFinalizer,
		subjectResolver:     subjectResolver,
		logger:              logger.With().Str("component", "usage-tracking").Logger(),
	}
}

func (s *Service) ConfigureWriter(cfg WriterConfig) {
	if s == nil {
		return
	}
	s.writerCfg = cfg
}

func (s *Service) Start() {
	if s == nil || s.writer.Load() != nil {
		return
	}
	w := newBatchWriter(s, s.writerCfg)
	w.start()
	s.writer.Store(w)
	s.logger.Info().
		Int("buffer", w.cfg.BufferSize).
		Int("batch", w.cfg.BatchSize).
		Dur("flush_interval", w.cfg.FlushInterval).
		Msg("usage batch writer started")
}

func (s *Service) Stop() {
	if s == nil {
		return
	}
	if w := s.writer.Load(); w != nil {
		w.stop()
	}
}

func (s *Service) Submit(event UsageEvent) bool {
	if isClientTelemetry(event) {
		return false
	}
	if s == nil {
		return false
	}
	if s.journal != nil {
		if w := s.writer.Load(); w != nil {
			w.mu.Lock()
			if w.closed {
				w.mu.Unlock()
				return false
			}
			w.intake.Add(1)
			w.mu.Unlock()
			defer w.intake.Done()
		}
		event = event.normalize()
		if event.RecordTokenUsage {
			event = s.ensureExecutionID(event)
			ctx, cancel := context.WithTimeout(context.Background(), flushTimeout)
			event = s.withOrganization(ctx, event)
			cancel()
		}
		event.OrganizationResolved = true
		event.HasExplicitCost = true
		if err := s.journal.Put(event); err != nil {
			s.logger.Error().Err(err).Msg("usage_journal_intake_failed")
			return false
		}
		return true
	}
	if w := s.writer.Load(); w != nil {
		return w.submit(event)
	}
	ctx, cancel := context.WithTimeout(context.Background(), flushTimeout)
	defer cancel()
	err := s.Record(ctx, event)
	if err == nil {
		_ = s.settleSkipped(ctx, event)
	}
	return err == nil
}

func (s *Service) settleSkipped(ctx context.Context, event UsageEvent) error {
	if isClientTelemetry(event) {
		return ErrClientTelemetryNotUsage
	}
	if event.UsageLimitReservationGroupID == nil || s.usageLimitFinalizer == nil {
		return nil
	}
	normalized := event.normalize()
	if normalized.RecordTokenUsage && s.tokenUsageSvc == nil {
		return fmt.Errorf("usage persistence service unavailable")
	}
	if normalized.RecordTokenUsage {
		return nil
	}
	actual := usagelimits.Amount{
		Requests:    1,
		TotalTokens: int64(normalized.TotalTokens),
		CostUSD:     normalized.CostUSD,
	}
	if err := s.usageLimitFinalizer.FinalizeReservationGroup(ctx, *event.UsageLimitReservationGroupID, actual); err != nil {
		s.logDropped(err, "usage_limit_finalize", normalized)
		return err
	}
	return nil
}

func (s *Service) Record(ctx context.Context, event UsageEvent) error {
	if isClientTelemetry(event) {
		return ErrClientTelemetryNotUsage
	}
	if s != nil && s.journal != nil {
		if !s.Submit(event) {
			return fmt.Errorf("durable usage intake unavailable")
		}
		return nil
	}
	return s.record(ctx, event)
}

func (s *Service) record(ctx context.Context, event UsageEvent) error {
	if isClientTelemetry(event) {
		return ErrClientTelemetryNotUsage
	}
	if s == nil {
		return nil
	}

	normalized := event.normalize()
	if normalized.RecordTokenUsage && s.tokenUsageSvc == nil {
		return fmt.Errorf("usage persistence service unavailable")
	}
	if normalized.RecordTokenUsage {
		normalized = s.withOrganization(ctx, normalized)
	}
	var errs []error

	if normalized.RecordTokenUsage && s.tokenUsageSvc != nil {
		normalized = s.ensureExecutionID(normalized)
		if err := s.withRetry(ctx, "token_usage", s.writeTokenUsage(ctx, normalized)); err != nil {
			if errors.Is(err, errKeyConflict) {
				s.logKeyConflict(err, normalized)
			} else {
				s.logDropped(err, "token_usage", normalized)
			}
			errs = append(errs, fmt.Errorf("record token usage: %w", err))
		} else if normalized.UsageLimitReservationGroupID != nil && s.usageLimitFinalizer != nil {
			actual := usagelimits.Amount{
				Requests:    1,
				TotalTokens: int64(normalized.TotalTokens),
				CostUSD:     normalized.CostUSD,
			}
			if err := s.withRetry(ctx, "usage_limit_finalize", func() error {
				return s.usageLimitFinalizer.FinalizeReservationGroup(ctx, *normalized.UsageLimitReservationGroupID, actual)
			}); err != nil {
				s.logDropped(err, "usage_limit_finalize", normalized)
				errs = append(errs, fmt.Errorf("finalize usage limit reservation: %w", err))
			}
		}
	}

	return errors.Join(errs...)
}

func (s *Service) writeTokenUsage(ctx context.Context, event UsageEvent) func() error {
	return func() error {
		inserted, err := s.tokenUsageSvc.RecordUsageBatch(ctx, []*tokenusage.TokenUsage{buildTokenUsage(event)})
		if err == nil {
			if inserted > 0 {
				observeEvent(event)
				usageWriteResults.WithLabelValues("inserted").Inc()
			} else {
				usageWriteResults.WithLabelValues("replay").Inc()
			}
		} else if strings.Contains(err.Error(), "usage_identity_conflict") {
			usageWriteResults.WithLabelValues("conflict").Inc()
			return fmt.Errorf("%w: %w", errNoRetry, err)
		} else {
			usageWriteResults.WithLabelValues("failed").Inc()
		}
		if err == nil || !isDuplicateTokenUsageKey(err) {
			return err
		}
		return fmt.Errorf("%w: %w: execution_id=%s request_id=%s: %w",
			errNoRetry, errKeyConflict,
			executionIDForLog(event), requestIDForLog(event), err)
	}
}

func executionIDForLog(event UsageEvent) string {
	if !hasExecutionID(event) {
		return "(none)"
	}
	return event.ExecutionID.String()
}

func requestIDForLog(event UsageEvent) string {
	if event.RequestID == nil {
		return "(none)"
	}
	return *event.RequestID
}

func (s *Service) ensureExecutionID(event UsageEvent) UsageEvent {
	if hasExecutionID(event) {
		return event
	}

	synthetic := NewExecutionID()
	event.ExecutionID = synthetic
	s.logger.Error().
		Str("model", event.Model).
		Str("provider", event.Provider).
		Str("source", event.Source).
		Uint("user_id", event.UserID).
		Str("synthetic_execution_id", synthetic.String()).
		Msg("usage_execution_id_synthesized: a billable usage row arrived with no execution_id " +
			"(A0 EX-1), so one was minted to keep the row deduplicated; it corresponds to NO " +
			"billing attempt and the funnel site that built this event is not minting one")
	return event
}

func (s *Service) withOrganization(ctx context.Context, event UsageEvent) UsageEvent {
	if event.OrganizationID != nil || event.OrganizationResolved {
		return event
	}
	event.OrganizationID = s.ResolveOrganization(ctx, event.UserID)
	return event
}

func (s *Service) ResolveOrganization(ctx context.Context, userID uint) *uint {
	if s == nil || s.subjectResolver == nil || userID == 0 {
		return nil
	}
	subject := s.subjectResolver.ResolveSubject(ctx, userID, nil, nil)
	return subject.OrganizationID
}

func (s *Service) withRetry(ctx context.Context, op string, fn func() error) error {
	var err error
	for attempt := 0; ; attempt++ {
		if err = fn(); err == nil {
			return nil
		}
		if errors.Is(err, errNoRetry) {
			return err
		}
		if attempt >= len(recordRetryBackoff) || ctx.Err() != nil {
			return err
		}
		s.logger.Warn().Err(err).
			Str("op", op).
			Int("attempt", attempt+1).
			Msg("usage record attempt failed; retrying")
		select {
		case <-ctx.Done():
			return err
		case <-time.After(recordRetryBackoff[attempt]):
		}
	}
}

func (s *Service) logDropped(err error, op string, event UsageEvent) {
	if s.journal != nil {
		s.logger.Error().Err(err).Str("op", op).Msg("usage_record_pending: durable evidence retained for replay")
		return
	}
	s.logger.Error().Err(err).
		Str("op", op).
		Str("model", event.Model).
		Str("provider", event.Provider).
		Str("source", event.Source).
		Uint("user_id", event.UserID).
		Int("total_tokens", event.TotalTokens).
		Msg("usage_record_dropped: analytics write lost after retries")
}

func (s *Service) logKeyConflict(err error, event UsageEvent) {
	s.logger.Error().Err(err).
		Str("model", event.Model).
		Str("provider", event.Provider).
		Str("source", event.Source).
		Str("execution_id", executionIDForLog(event)).
		Str("request_id", requestIDForLog(event)).
		Msg("usage_record_key_conflict: token_usage already holds a row for this key, so the " +
			"insert was refused; whether that row is this request's own retry or a different " +
			"request's is NOT established here — inspect the conflicting row")
}

func buildTokenUsage(event UsageEvent) *tokenusage.TokenUsage {
	var orgID *int64
	if event.OrganizationID != nil {
		v := int64(*event.OrganizationID) //nolint:gosec // G115: database-issued id; the conversion cannot overflow
		orgID = &v
	}

	var teamID *int64
	if event.TeamID != nil {
		v := int64(*event.TeamID) //nolint:gosec // G115: database-issued id; the conversion cannot overflow
		teamID = &v
	}

	var status, upstreamStatus *int16
	if event.Status != nil {
		v := int16(*event.Status) //nolint:gosec // G115: HTTP status codes fit in int16
		status = &v
	}
	if event.UpstreamStatus != nil {
		v := int16(*event.UpstreamStatus) //nolint:gosec // G115: HTTP status codes fit in int16
		upstreamStatus = &v
	}
	var errorClass, finishReason *string
	if event.ErrorClass != "" {
		v := event.ErrorClass
		errorClass = &v
	}
	if event.FinishReason != "" {
		v := event.FinishReason
		finishReason = &v
	}

	return &tokenusage.TokenUsage{
		RunID:     event.RunID,
		CostBasis: event.CostBasis, PricingVersion: event.PricingVersion, RoutingDecision: event.RoutingDecision,
		UserID:                       fmt.Sprintf("%d", event.UserID),
		ProjectID:                    event.ProjectID,
		OrganizationID:               orgID,
		TeamID:                       teamID,
		Model:                        event.Model,
		Provider:                     event.Provider,
		ExecutionID:                  executionIDColumn(event.ExecutionID),
		PromptTokens:                 event.InputTokens,
		CompletionTokens:             event.OutputTokens,
		TotalTokens:                  event.TotalTokens,
		EstimatedCostUSD:             event.CostUSD,
		CostIsExplicit:               event.HasExplicitCost,
		ProviderCostUSD:              event.ProviderCostUSD,
		RequestID:                    event.RequestID,
		Stream:                       event.Stream,
		UserAgent:                    event.UserAgent,
		ClientName:                   event.ClientName,
		WorkloadClass:                event.WorkloadClass,
		LaunchID:                     event.LaunchID,
		ClientSessionID:              event.ClientSessionID,
		UpstreamRequestID:            event.UpstreamRequestID,
		Source:                       event.Source,
		CacheReadTokens:              event.CacheReadTokens,
		CacheCreationTokens:          event.CacheCreationTokens,
		CacheCreation1hTokens:        event.CacheCreation1hTokens,
		Tags:                         tagsColumn(event.Tags),
		UsageLimitReservationGroupID: event.UsageLimitReservationGroupID,
		RoutingTarget:                event.RoutingTarget,
		APIKeyID:                     event.APIKeyID,
		AgentType:                    event.AgentType,
		AgentID:                      event.AgentID,
		AgentRevision:                event.AgentRevision,
		DurationMS:                   event.DurationMS,
		TimeToFirstTokenMS:           event.TimeToFirstTokenMS,
		CredentialSource:             credentialSourceColumn(event.CredentialSource),
		PoolCredentialID:             event.PoolCredentialID,
		OrgCredentialID:              event.OrgCredentialID,
		ListCostUSD:                  event.ListCostUSD,
		Status:                       status,
		UpstreamStatus:               upstreamStatus,
		ErrorClass:                   errorClass,
		FinishReason:                 finishReason,
		UsageReported:                event.UsageReported,
		CreatedAt:                    event.CreatedAt,
	}
}

func credentialSourceColumn(src string) *string {
	if src == "" {
		return nil
	}
	v := src
	return &v
}

func tagsColumn(tags []string) pq.StringArray {
	if len(tags) == 0 {
		return nil
	}
	return pq.StringArray(tags)
}
