package usagereport

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"
)

const defaultLease = 10 * time.Minute

const maxGenerateAttempts = 5

const (
	notifyWindow      = 7 * 24 * time.Hour
	maxNotifyAttempts = 5
)

type Service struct {
	store    Store
	builder  *Builder
	data     DataReader
	notifier Notifier
	appURL   string
	log      zerolog.Logger
	now      func() time.Time
	lease    time.Duration
}

func NewService(store Store, builder *Builder, data DataReader, notifier Notifier, appURL string, log zerolog.Logger) *Service {
	return &Service{store: store, builder: builder, data: data, notifier: notifier, appURL: strings.TrimRight(appURL, "/"),
		log: log.With().Str("component", "usage-reports").Logger(), now: time.Now, lease: defaultLease}
}

func (s *Service) WithClock(now func() time.Time) *Service {
	s.now = now
	return s
}

func (s *Service) EmailConfigured() bool { return s != nil && s.notifier != nil }

func (s *Service) Request(ctx context.Context, orgID uint, m Month, regenerate bool, actor *uint, trigger Trigger) (*Report, error) {
	now := s.now().UTC()
	if m.Start().After(now) {
		return nil, fmt.Errorf("%w: %s has not started", ErrInvalid, m.Label())
	}
	org, err := s.data.Organization(ctx, orgID)
	if err != nil {
		return nil, err
	}
	if !org.CreatedAt.IsZero() && m.End().Before(MonthOf(org.CreatedAt).Start().Add(time.Second)) {
		return nil, fmt.Errorf("%w: the organization did not exist in %s", ErrInvalid, m.Label())
	}
	partial := !m.Settled(now)
	if !partial && !regenerate {
		existing, err := s.store.LatestComplete(ctx, orgID, m)
		if err != nil {
			return nil, err
		}
		if existing != nil {
			return nil, ErrExists
		}
	}
	r := Report{ID: uuid.NewString(), OrganizationID: orgID, Month: m, State: StateQueued, Partial: partial,
		Trigger: trigger, SchemaVersion: SchemaVersion, CreatedBy: actor, CreatedAt: now}
	if err := s.store.Create(ctx, r); err != nil {
		return nil, err
	}
	return &r, nil
}

func (s *Service) List(ctx context.Context, orgID uint) ([]Report, error) {
	return s.store.List(ctx, orgID, 60)
}

func (s *Service) Get(ctx context.Context, orgID uint, id string) (*Report, error) {
	if _, err := uuid.Parse(id); err != nil {
		return nil, ErrNotFound
	}
	return s.store.Get(ctx, orgID, id)
}

func (s *Service) Snapshot(ctx context.Context, orgID uint, id string) (*Report, *Snapshot, error) {
	r, err := s.Get(ctx, orgID, id)
	if err != nil {
		return nil, nil, err
	}
	if r.State != StateDone || len(r.Snapshot) == 0 {
		return r, nil, ErrNotReady
	}
	snap, err := Decode(r.Snapshot)
	if err != nil {
		return r, nil, err
	}
	return r, snap, nil
}

func Decode(raw []byte) (*Snapshot, error) {
	var snap Snapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		return nil, fmt.Errorf("decode usage report snapshot: %w", err)
	}
	if snap.SchemaVersion < 1 || snap.SchemaVersion > SchemaVersion {
		return nil, fmt.Errorf("usage report snapshot version %d is not supported", snap.SchemaVersion)
	}
	return &snap, nil
}

func (s *Service) Settings(ctx context.Context, orgID uint) (Settings, error) {
	return s.store.Settings(ctx, orgID)
}

func (s *Service) SaveSettings(ctx context.Context, st Settings) (Settings, error) {
	st.UpdatedAt = s.now().UTC()
	if err := s.store.SaveSettings(ctx, st); err != nil {
		return Settings{}, err
	}
	return s.store.Settings(ctx, st.OrganizationID)
}

func (s *Service) RunOnce(ctx context.Context) (found bool) {
	now := s.now().UTC()
	held := now.Add(s.lease).Truncate(time.Microsecond)
	r, err := s.store.Claim(ctx, now, held, maxGenerateAttempts)
	if err != nil {
		s.log.Warn().Err(err).Msg("usage report claim failed")
		return false
	}
	if r == nil {
		return false
	}
	if r.State == StateFailed {
		s.log.Error().Str("report_id", r.ID).Uint("organization_id", r.OrganizationID).Str("month", r.Month.String()).
			Int("attempts", r.GenerateAttempts).Msg("usage report abandoned: every generation attempt ended without a result")
		return true
	}
	defer func() {
		if p := recover(); p != nil {
			s.log.Error().Str("report_id", r.ID).Uint("organization_id", r.OrganizationID).Interface("panic", p).
				Msg("usage report generation panicked")
			if ferr := s.store.Fail(ctx, r.ID, held, "internal error while generating the report", s.now().UTC()); ferr != nil {
				s.log.Warn().Err(ferr).Str("report_id", r.ID).Msg("usage report failure not recorded")
			}
			found = true
		}
	}()
	generatedBy := ""
	if r.CreatedBy != nil {
		generatedBy = fmt.Sprint(*r.CreatedBy)
	}
	buildCtx, cancel := context.WithTimeout(ctx, buildTimeout(s.lease))
	snap, err := s.builder.Build(buildCtx, r.OrganizationID, r.Month, now, generatedBy)
	cancel()
	if err == nil {
		var raw []byte
		raw, err = json.Marshal(snap)
		if err == nil {
			ok, ferr := s.store.Finish(ctx, r.ID, held, raw, snap.Partial, s.now().UTC())
			switch {
			case ferr != nil:
				err = ferr
			case !ok:
				s.log.Info().Str("report_id", r.ID).Msg("usage report lease taken over by another worker; leaving it")
				return true
			default:
				s.log.Info().Str("report_id", r.ID).Uint("organization_id", r.OrganizationID).Str("month", r.Month.String()).
					Msg("usage report generated")
				return true
			}
		}
	}
	s.log.Error().Err(err).Str("report_id", r.ID).Uint("organization_id", r.OrganizationID).Msg("usage report generation failed")
	if ferr := s.store.Fail(ctx, r.ID, held, err.Error(), s.now().UTC()); ferr != nil {
		s.log.Warn().Err(ferr).Str("report_id", r.ID).Msg("usage report failure not recorded")
	}
	return true
}

func buildTimeout(lease time.Duration) time.Duration {
	margin := lease / 10
	if margin < time.Second {
		margin = time.Second
	}
	if lease <= margin {
		return lease
	}
	return lease - margin
}

func (s *Service) ScheduleOnce(ctx context.Context) (int, error) {
	now := s.now().UTC()
	last := MonthOf(now).Previous()
	if !last.Settled(now) {
		return 0, nil
	}
	ids, err := s.store.ScheduleCandidates(ctx, last, 100)
	if err != nil {
		return 0, err
	}
	queued := 0
	for _, id := range ids {
		if _, err := s.Request(ctx, id, last, true, nil, TriggerSchedule); err != nil {
			if errors.Is(err, ErrExists) || errors.Is(err, ErrInvalid) {
				continue
			}
			s.log.Warn().Err(err).Uint("organization_id", id).Msg("scheduled usage report not queued")
			continue
		}
		queued++
	}
	return queued, nil
}

func (s *Service) NotifyOnce(ctx context.Context) (int, error) {
	if s.notifier == nil {
		return 0, nil
	}
	now := s.now().UTC()
	since := now.Add(-notifyWindow)
	pending, err := s.store.PendingNotifications(ctx, since, maxNotifyAttempts, 20)
	if err != nil {
		return 0, err
	}
	handled := 0
	for _, r := range pending {
		claimedAt := s.now().UTC()
		held := claimedAt.Add(s.lease).Truncate(time.Microsecond)
		claim, err := s.store.ClaimNotification(ctx, r.ID, since, claimedAt, held, maxNotifyAttempts)
		if err != nil {
			return 0, err
		}
		if claim == nil {
			continue
		}
		handled++
		delivered, err := s.notify(ctx, r, held, claim.Delivered)
		var at *time.Time
		msg := ""
		if err != nil {
			s.log.Warn().Err(err).Str("report_id", r.ID).Int("attempt", claim.Attempt).Msg("usage report email failed")
			msg = err.Error()
		} else {
			done := s.now().UTC()
			at = &done
		}
		ok, merr := s.store.MarkNotified(ctx, r.ID, held, at, msg, delivered)
		if merr != nil {
			return 0, merr
		}
		if !ok {
			s.log.Info().Str("report_id", r.ID).Msg("usage report announcement lease taken over by another worker; leaving it")
		}
	}
	return handled, nil
}

var errNotifyLeaseExpired = errors.New("announcement lease expired before every recipient was sent")

var errNotifyPanicked = errors.New("internal error while sending the announcement")

func (s *Service) notify(ctx context.Context, r Report, held time.Time, already []string) (delivered []string, err error) {
	defer func() {
		if p := recover(); p != nil {
			s.log.Error().Str("report_id", r.ID).Uint("organization_id", r.OrganizationID).Interface("panic", p).
				Msg("usage report announcement panicked")
			err = errors.Join(err, errNotifyPanicked)
		}
	}()
	recipients, err := s.store.Recipients(ctx, r.OrganizationID)
	if err != nil {
		return nil, err
	}
	if len(recipients) == 0 {
		return nil, nil
	}
	sent := make(map[string]bool, len(already))
	for _, k := range already {
		sent[k] = true
	}
	var due []string
	for _, to := range recipients {
		if !sent[DeliveryKey(to)] {
			due = append(due, to)
		}
	}
	if len(due) == 0 {
		return nil, nil
	}
	org, err := s.data.Organization(ctx, r.OrganizationID)
	if err != nil {
		return nil, err
	}
	subject, body := NotificationText(org.Name, r.Month, s.appURL)
	var errs []error
	for _, to := range due {
		if !s.now().UTC().Before(held) {
			errs = append(errs, errNotifyLeaseExpired)
			break
		}
		if err := s.notifier.Notify(ctx, to, subject, body); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", to, err))
			continue
		}
		key := DeliveryKey(to)
		if !sent[key] {
			sent[key] = true
			delivered = append(delivered, key)
		}
	}
	return delivered, errors.Join(errs...)
}

const ReportsPath = "/admin/organization/reports"

func NotificationText(orgName string, m Month, appURL string) (string, string) {
	subject := fmt.Sprintf("%s usage report for %s is ready", m.Label(), orgName)
	var b strings.Builder
	fmt.Fprintf(&b, "The %s usage report for %s is ready.\n\n", m.Label(), orgName)
	if appURL != "" {
		fmt.Fprintf(&b, "Open it in Tokevo: %s%s\n\n", appURL, ReportsPath)
	} else {
		b.WriteString("Open it in Tokevo under Organization > Settings > Reports.\n\n")
	}
	b.WriteString("You receive this because you are an owner or admin of the organization and it emails its monthly report. ")
	b.WriteString("An organization admin can turn this off on the Reports page.\n")
	return subject, b.String()
}
