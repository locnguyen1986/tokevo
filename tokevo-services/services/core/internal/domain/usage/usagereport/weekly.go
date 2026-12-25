package usagereport

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/rs/zerolog"
)

const (
	week             = 7 * 24 * time.Hour
	weeklyWindow     = 3 * 24 * time.Hour
	weeklyRetryAfter = 10 * time.Minute
)

func LastWeek(now time.Time) time.Time {
	now = now.UTC()
	monday := time.Date(now.Year(), now.Month(), now.Day()-(int(now.Weekday())+6)%7, 0, 0, 0, 0, time.UTC)
	return monday.Add(-week)
}

type WeeklyClaim struct {
	OrganizationID uint
	Attempt        int
	Delivered      []string
}

type WeeklyStore interface {
	WeeklyEmail(ctx context.Context, orgID uint) (bool, error)
	SetWeeklyEmail(ctx context.Context, orgID uint, on bool, by *uint, at time.Time) error
	QueueWeekly(ctx context.Context, start, end time.Time) (int, error)
	ClaimWeekly(ctx context.Context, start, now, leaseUntil time.Time, maxAttempts int) (*WeeklyClaim, error)
	FinishWeekly(ctx context.Context, orgID uint, start, held time.Time, sentAt, retryAt *time.Time, errMsg string, delivered []string) (bool, error)
	Recipients(ctx context.Context, orgID uint) ([]string, error)
}

type WeeklyService struct {
	store    WeeklyStore
	data     DataReader
	notifier Notifier
	appURL   string
	log      zerolog.Logger
	now      func() time.Time
	lease    time.Duration
}

func NewWeeklyService(store WeeklyStore, data DataReader, notifier Notifier, appURL string, log zerolog.Logger) *WeeklyService {
	return &WeeklyService{store: store, data: data, notifier: notifier, appURL: strings.TrimRight(appURL, "/"),
		log: log.With().Str("component", "weekly-summary").Logger(), now: time.Now, lease: defaultLease}
}

func (s *WeeklyService) WithClock(now func() time.Time) *WeeklyService {
	s.now = now
	return s
}

func (s *WeeklyService) EmailConfigured() bool { return s.notifier != nil }

func (s *WeeklyService) Email(ctx context.Context, orgID uint) (bool, error) {
	return s.store.WeeklyEmail(ctx, orgID)
}

func (s *WeeklyService) SetEmail(ctx context.Context, orgID uint, on bool, by *uint) error {
	return s.store.SetWeeklyEmail(ctx, orgID, on, by, s.now().UTC())
}

func (s *WeeklyService) NotifyOnce(ctx context.Context) (int, error) {
	if s.notifier == nil {
		return 0, nil
	}
	now := s.now().UTC()
	start := LastWeek(now)
	end := start.Add(week)
	if now.Before(end.Add(SettleLag)) || now.After(end.Add(weeklyWindow)) {
		return 0, nil
	}
	if _, err := s.store.QueueWeekly(ctx, start, end); err != nil {
		return 0, err
	}
	handled := 0
	for {
		claimedAt := s.now().UTC()
		held := claimedAt.Add(s.lease).Truncate(time.Microsecond)
		claim, err := s.store.ClaimWeekly(ctx, start, claimedAt, held, maxNotifyAttempts)
		if err != nil || claim == nil {
			return handled, err
		}
		handled++
		if err := s.send(ctx, *claim, start, held); err != nil {
			return handled, err
		}
	}
}

func (s *WeeklyService) send(ctx context.Context, claim WeeklyClaim, start, held time.Time) error {
	mail := announcement{notifier: s.notifier, now: s.now, held: held,
		recipients: func() ([]string, error) { return s.store.Recipients(ctx, claim.OrganizationID) },
		text: func() (string, string, error) {
			org, err := s.data.Organization(ctx, claim.OrganizationID)
			if err != nil {
				return "", "", err
			}
			subject, body := WeeklyText(org.Name, start, s.appURL)
			return subject, body, nil
		},
		panicked: func(value any) {
			s.log.Error().Uint("organization_id", claim.OrganizationID).Interface("panic", value).Msg("weekly summary announcement panicked")
		}}
	delivered, err := mail.send(ctx, claim.Delivered)
	at := s.now().UTC()
	sentAt, retryAt, msg := &at, (*time.Time)(nil), ""
	if err != nil {
		s.log.Warn().Err(err).Uint("organization_id", claim.OrganizationID).Int("attempt", claim.Attempt).Msg("weekly summary email failed")
		later := at.Add(weeklyRetryAfter)
		sentAt, retryAt, msg = nil, &later, err.Error()
	}
	ok, err := s.store.FinishWeekly(ctx, claim.OrganizationID, start, held, sentAt, retryAt, msg, delivered)
	if err == nil && !ok {
		s.log.Info().Uint("organization_id", claim.OrganizationID).Msg("weekly summary lease taken over by another worker; leaving it")
	}
	return err
}

const WeeklyPath = "/projects/week"

func WeeklyText(orgName string, start time.Time, appURL string) (string, string) {
	days := fmt.Sprintf("%s to %s", start.Format("2 January"), start.Add(week-time.Second).Format("2 January 2006"))
	var b strings.Builder
	fmt.Fprintf(&b, "The weekly summary for %s is ready: %s.\n\n", orgName, days)
	b.WriteString("It shows what the week cost, which projects changed most and which are near their budget.\n\n")
	if appURL != "" {
		fmt.Fprintf(&b, "Open it in Tokevo: %s%s\n\n", appURL, WeeklyPath)
	} else {
		b.WriteString("Open it in Tokevo under Projects > Weekly summary.\n\n")
	}
	b.WriteString("You receive this because you are an owner or admin of the organization and it emails its weekly summary. ")
	b.WriteString("An organization admin can turn this off on the Weekly summary page.\n")
	return fmt.Sprintf("Weekly summary for %s is ready", orgName), b.String()
}
