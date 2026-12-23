package application

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/rs/zerolog/log"

	"tokevo/auth/internal/domain/idpsync"
)

type IdPDirectory interface {
	AccountState(ctx context.Context, subject string) (idpsync.AccountState, error)
}

type IdPSyncStore interface {
	AcquireIdPSyncLock(ctx context.Context) (release func(), acquired bool, err error)
	StartIdPSyncRun(ctx context.Context, trigger string, startedAt time.Time) (int64, error)
	FinishIdPSyncRun(ctx context.Context, report idpsync.Report) error
	ListIdPSyncCandidates(ctx context.Context, issuer string, afterUserID int64, limit int) ([]idpsync.Candidate, error)
	ApplyIdPSyncChange(ctx context.Context, issuer string, runID int64, change idpsync.Change) (applied bool, err error)
}

type IdPSyncConfig struct {
	Issuer               string
	BatchSize            int
	RequestsPerSecond    int
	MaxSuspensionsPerRun int
	MaxSuspensionPercent int
}

const defaultIdPSyncBatchSize = 100

type IdPSyncService struct {
	store    IdPSyncStore
	dir      IdPDirectory
	cfg      IdPSyncConfig
	now      func() time.Time
	pace     func(ctx context.Context) error
	observer func(idpsync.Report)
}

func NewIdPSyncService(store IdPSyncStore, dir IdPDirectory, cfg IdPSyncConfig) (*IdPSyncService, error) {
	if store == nil || dir == nil {
		return nil, errors.New("idp sync: store and directory are required")
	}
	cfg.Issuer = strings.TrimSpace(cfg.Issuer)
	if cfg.Issuer == "" {
		return nil, errors.New("idp sync: the directory issuer (KEYCLOAK_ISSUER) is required")
	}
	if cfg.BatchSize <= 0 {
		cfg.BatchSize = defaultIdPSyncBatchSize
	}
	if cfg.RequestsPerSecond < 0 || cfg.MaxSuspensionsPerRun < 0 || cfg.MaxSuspensionPercent < 0 || cfg.MaxSuspensionPercent > 100 {
		return nil, errors.New("idp sync: rate and guard settings must be non-negative and the percentage at most 100")
	}
	s := &IdPSyncService{store: store, dir: dir, cfg: cfg, now: time.Now}
	s.pace = pacer(cfg.RequestsPerSecond)
	return s, nil
}

func (s *IdPSyncService) Config() IdPSyncConfig { return s.cfg }

func (s *IdPSyncService) SetObserver(fn func(idpsync.Report)) { s.observer = fn }

func pacer(rps int) func(ctx context.Context) error {
	if rps <= 0 {
		return func(ctx context.Context) error { return ctx.Err() }
	}
	gap := time.Second / time.Duration(rps)
	return func(ctx context.Context) error {
		t := time.NewTimer(gap)
		defer t.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
			return nil
		}
	}
}

func (s *IdPSyncService) Run(ctx context.Context, trigger string, allowMassSuspension bool) (idpsync.Report, error) {
	report := idpsync.Report{Trigger: trigger, StartedAt: s.now().UTC(), Outcome: idpsync.OutcomeSkipped}
	release, acquired, err := s.store.AcquireIdPSyncLock(ctx)
	if err != nil {
		return report, fmt.Errorf("idp sync lock: %w", err)
	}
	if !acquired {
		return report, nil
	}
	defer release()

	runID, err := s.store.StartIdPSyncRun(ctx, trigger, report.StartedAt)
	if err != nil {
		return report, fmt.Errorf("idp sync start: %w", err)
	}
	report.RunID = runID
	report.Outcome = idpsync.OutcomeRunning

	changes, outcome, detail := s.plan(ctx, &report)
	if outcome == "" {
		outcome, detail = s.apply(ctx, &report, changes, allowMassSuspension)
	}
	report.Outcome = outcome
	report.Detail = detail
	report.FinishedAt = s.now().UTC()

	recordCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if err := s.store.FinishIdPSyncRun(recordCtx, report); err != nil {
		log.Error().Err(err).Int64("run_id", runID).Msg("idp sync: could not record the run")
	}
	s.logReport(report)
	if s.observer != nil {
		s.observer(report)
	}
	return report, nil
}

func (s *IdPSyncService) plan(ctx context.Context, report *idpsync.Report) ([]idpsync.Change, idpsync.Outcome, string) {
	var changes []idpsync.Change
	var after int64
	for {
		page, err := s.store.ListIdPSyncCandidates(ctx, s.cfg.Issuer, after, s.cfg.BatchSize)
		if err != nil {
			return nil, idpsync.OutcomeFailed, "listing candidates failed: " + err.Error()
		}
		for _, c := range page {
			after = c.UserID
			if err := s.pace(ctx); err != nil {
				return nil, idpsync.OutcomeFailed, "run cancelled before every account was read; nothing was changed (raise IDP_SYNC_RUN_TIMEOUT or IDP_SYNC_REQUESTS_PER_SECOND if this repeats)"
			}
			state, err := s.dir.AccountState(ctx, c.Subject)
			switch {
			case errors.Is(err, idpsync.ErrDirectoryUnavailable):
				return nil, idpsync.OutcomeDirectoryUnavailable, err.Error()
			case ctx.Err() != nil:
				return nil, idpsync.OutcomeFailed, "run cancelled before every account was read; nothing was changed (raise IDP_SYNC_RUN_TIMEOUT or IDP_SYNC_REQUESTS_PER_SECOND if this repeats)"
			case err != nil || state == idpsync.AccountUnknown:
				report.Errors++
				log.Warn().Err(err).Int64("user_id", c.UserID).Msg("idp sync: unexpected directory answer for one account; skipped")
				continue
			}
			report.Checked++
			if change, ok := decide(c, state); ok {
				changes = append(changes, change)
				if change.Action == idpsync.ActionSuspend {
					report.PlannedSuspensions++
				}
			}
		}
		if len(page) < s.cfg.BatchSize {
			return changes, "", ""
		}
	}
}

func decide(c idpsync.Candidate, state idpsync.AccountState) (idpsync.Change, bool) {
	switch {
	case !c.IdPSuspended && (state == idpsync.AccountDisabled || state == idpsync.AccountMissing):
		return idpsync.Change{Candidate: c, Action: idpsync.ActionSuspend, State: state}, true
	case c.IdPSuspended && state == idpsync.AccountEnabled:
		return idpsync.Change{Candidate: c, Action: idpsync.ActionRestore, State: state}, true
	}
	return idpsync.Change{}, false
}

func (s *IdPSyncService) guardTripped(planned, checked int) (bool, string) {
	if limit := s.cfg.MaxSuspensionsPerRun; limit > 0 && planned > limit {
		return true, fmt.Sprintf("%d suspensions planned, more than the per-run limit of %d", planned, limit)
	}
	if pct := s.cfg.MaxSuspensionPercent; pct > 0 && planned > 1 && checked > 0 && planned*100 > pct*checked {
		return true, fmt.Sprintf("%d of %d checked users would be suspended, more than %d%%", planned, checked, pct)
	}
	return false, ""
}

func (s *IdPSyncService) apply(ctx context.Context, report *idpsync.Report, changes []idpsync.Change, allowMassSuspension bool) (idpsync.Outcome, string) {
	outcome, detail := idpsync.OutcomeCompleted, ""
	suspendAllowed := true
	if tripped, why := s.guardTripped(report.PlannedSuspensions, report.Checked); tripped {
		if allowMassSuspension {
			detail = "guard overridden: " + why
			log.Warn().Int64("run_id", report.RunID).Str("guard", why).Msg("idp sync: mass-suspension guard OVERRIDDEN by operator")
		} else {
			suspendAllowed = false
			outcome, detail = idpsync.OutcomeGuardTripped, why
		}
	}
	for _, change := range changes {
		if change.Action == idpsync.ActionSuspend && !suspendAllowed {
			continue
		}
		if ctx.Err() != nil {
			return idpsync.OutcomeFailed, "run cancelled while applying changes"
		}
		applied, err := s.store.ApplyIdPSyncChange(ctx, s.cfg.Issuer, report.RunID, change)
		if err != nil {
			report.Errors++
			log.Error().Err(err).Int64("user_id", change.Candidate.UserID).Str("action", string(change.Action)).Msg("idp sync: applying a change failed")
			continue
		}
		if !applied {
			continue
		}
		if change.Action == idpsync.ActionSuspend {
			report.Suspended++
		} else {
			report.Restored++
		}
	}
	return outcome, detail
}

func (s *IdPSyncService) logReport(r idpsync.Report) {
	ev := log.Info()
	switch r.Outcome {
	case idpsync.OutcomeGuardTripped:
		ev = log.Error()
	case idpsync.OutcomeDirectoryUnavailable, idpsync.OutcomeFailed:
		ev = log.Warn()
	default:
		if r.Errors > 0 {
			ev = log.Warn()
		}
	}
	ev.Int64("run_id", r.RunID).Str("trigger", r.Trigger).Str("outcome", string(r.Outcome)).
		Int("checked", r.Checked).Int("planned_suspensions", r.PlannedSuspensions).
		Int("suspended", r.Suspended).Int("restored", r.Restored).Int("errors", r.Errors).
		Str("detail", r.Detail).Dur("duration", r.FinishedAt.Sub(r.StartedAt)).
		Msg("idp lifecycle sync run")
}
