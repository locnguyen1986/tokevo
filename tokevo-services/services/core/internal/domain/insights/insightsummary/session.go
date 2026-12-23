package insightsummary

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
)

func (s *Service) SummarizePending(ctx context.Context) (int, error) {
	if !s.Enabled() {
		return 0, nil
	}
	if _, err := s.store.AdoptRequestPrompts(ctx); err != nil {
		s.log.Warn().Err(err).Msg("request prompt adoption failed; staged prompts kept for the next sweep")
	}
	var mu sync.Mutex
	attempts, done := 0, 0
	var sweepErr error
	workCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	var wg sync.WaitGroup
	for i := 0; i < SessionGenerationConcurrency; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				mu.Lock()
				if attempts >= min(s.pendingBatch, MaxPendingBatch) || sweepErr != nil {
					mu.Unlock()
					return
				}
				attempts++
				mu.Unlock()
				if err := s.takeSessionSlot(workCtx); err != nil {
					return
				}
				claim, err := s.store.ClaimSession(workCtx, ClaimRequest{QuietBefore: s.now().Add(-QuietBefore),
					Filter: PendingFilter{RequireOrganizationModel: s.generator.RequiresOrganizationModel()}, Token: uuid.NewString(), Lease: s.claimLease})
				if err != nil || claim == nil {
					<-s.sessionSlots
					if err != nil {
						mu.Lock()
						if sweepErr == nil {
							sweepErr = err
						}
						mu.Unlock()
						cancel()
					}
					return
				}
				completed, err := s.summarizeClaim(workCtx, *claim)
				<-s.sessionSlots
				if err != nil {
					s.logSessionFailure(*claim, err)
					continue
				}
				if !completed {
					continue
				}
				mu.Lock()
				done++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if sweepErr != nil {
		return done, sweepErr
	}
	return done, ctx.Err()
}

func (s *Service) SummarizeSession(ctx context.Context, sessionID string) error {
	if !s.Enabled() {
		return ErrUnavailable
	}
	if err := s.takeSessionSlot(ctx); err != nil {
		return err
	}
	defer func() { <-s.sessionSlots }()
	claim, err := s.store.ClaimSession(ctx, ClaimRequest{SessionID: sessionID, Token: uuid.NewString(), Lease: s.claimLease})
	if err != nil {
		return err
	}
	if claim == nil {
		facts, err := s.store.SessionFacts(ctx, sessionID)
		if err != nil {
			return err
		}
		if facts == nil {
			return ErrNotFound
		}
		return nil
	}
	_, err = s.summarizeClaim(ctx, *claim)
	return err
}

func (s *Service) takeSessionSlot(ctx context.Context) error {
	select {
	case s.sessionSlots <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Service) summarizeClaim(ctx context.Context, claim SessionClaim) (completed bool, err error) {
	workCtx, cancel := context.WithTimeout(ctx, MaxSessionClaimLifetime)
	defer cancel()
	stopRenewal := s.renewClaim(workCtx, cancel, claim)
	defer func() {
		if renewalErr := stopRenewal(); renewalErr != nil {
			err = renewalErr
		}
		if completed {
			return
		}
		releaseCtx, releaseCancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer releaseCancel()
		delay := time.Duration(0)
		if err != nil {
			delay = summaryRetry(claim.Attempt, err)
		}
		if _, releaseErr := s.store.ReleaseSessionClaim(releaseCtx, claim, delay); releaseErr != nil {
			s.log.Warn().Err(releaseErr).Str("session", claim.SessionID).Msg("session summary claim release failed; lease will expire")
		}
	}()
	facts, err := s.store.SessionFacts(workCtx, claim.SessionID)
	if err != nil {
		return false, err
	}
	if facts == nil {
		return false, ErrNotFound
	}
	if facts.OrganizationID != claim.OrganizationID || facts.UserID != claim.UserID {
		return false, ErrInvalidClaim
	}
	captures, err := s.store.Captures(workCtx, claim.SessionID)
	if err != nil || len(captures) == 0 {
		return false, err
	}
	tools, err := s.store.ToolEvents(workCtx, facts)
	if err != nil {
		return false, err
	}
	previous, err := s.store.GetSessionSummary(workCtx, facts.OrganizationID, claim.SessionID)
	if err != nil {
		return false, err
	}
	prompt := buildSessionPrompt(facts, captures, tools, previous)
	raw, model, err := s.generator.Complete(workCtx, facts.OrganizationID, sessionSystemPrompt, prompt)
	if err != nil {
		return false, fmt.Errorf("session summary generation: %w", err)
	}
	parsed, err := parseSessionOutput(raw)
	if err != nil {
		return false, fmt.Errorf("session summary parse: %w", err)
	}
	if err := stopRenewal(); err != nil {
		return false, err
	}
	if err := workCtx.Err(); err != nil {
		return false, err
	}
	out := &SessionSummary{SessionID: claim.SessionID, OrganizationID: facts.OrganizationID, UserID: facts.UserID,
		Summary: clip(parsed.Summary, 4000), Themes: normaliseThemes(parsed.Themes, 8),
		Requests: mergeRequests(previous, captures, tools, parsed.Requests), Model: model, GeneratedAt: s.now()}
	out.PromptsCovered = int64(len(out.Requests))
	ids := make([]int64, 0, len(captures))
	for _, c := range captures {
		ids = append(ids, c.ID)
	}
	if err := s.store.PutSessionSummary(workCtx, claim, out, ids); err != nil {
		return false, err
	}
	completed = true
	return true, nil
}

func (s *Service) renewClaim(ctx context.Context, cancelWork context.CancelFunc, claim SessionClaim) func() error {
	renewCtx, cancel := context.WithCancel(ctx)
	ticks, stopTicker := s.renewTicks(s.claimLease / 3)
	done := make(chan error, 1)
	go func() {
		defer stopTicker()
		for {
			select {
			case <-renewCtx.Done():
				done <- nil
				return
			case <-ticks:
				ok, err := s.store.RenewSessionClaim(renewCtx, claim, s.claimLease)
				if renewCtx.Err() != nil {
					done <- nil
					return
				}
				if err == nil && !ok {
					err = ErrClaimLost
				}
				if err != nil {
					cancelWork()
					done <- err
					return
				}
			}
		}
	}()
	var once sync.Once
	var renewalErr error
	return func() error {
		once.Do(func() { cancel(); renewalErr = <-done })
		return renewalErr
	}
}

func summaryRetry(attempt int, err error) time.Duration {
	if errors.Is(err, ErrNoModel) {
		return NoModelRetry
	}
	delay := SummaryRetryMin
	for i := 1; i < attempt && delay < SummaryRetryMax; i++ {
		delay = min(delay*2, SummaryRetryMax)
	}
	return delay
}

func (s *Service) logSessionFailure(claim SessionClaim, err error) {
	switch {
	case errors.Is(err, ErrClaimLost):
		s.log.Info().Str("session", claim.SessionID).Msg("session summary claim lost; stale result discarded")
	case errors.Is(err, ErrNoModel):
		s.log.Debug().Str("session", claim.SessionID).Uint("organization", claim.OrganizationID).Msg("no summary model for this organization; captures kept")
	default:
		s.log.Warn().Err(err).Str("session", claim.SessionID).Msg("session summary failed; captures kept for a later attempt")
	}
}
