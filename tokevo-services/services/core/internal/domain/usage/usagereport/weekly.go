package usagereport

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/rs/zerolog"
)

const (
	week         = 7 * 24 * time.Hour
	weeklyWindow = 3 * 24 * time.Hour
)

func LastWeek(now time.Time) time.Time {
	now = now.UTC()
	monday := time.Date(now.Year(), now.Month(), now.Day()-(int(now.Weekday())+6)%7, 0, 0, 0, 0, time.UTC)
	return monday.Add(-week)
}

type WeeklyStore interface {
	MailStore
	QueueWeekly(ctx context.Context, start, end time.Time) (int, error)
}

type WeeklyService struct {
	orgMail
	store WeeklyStore
}

func NewWeeklyService(store WeeklyStore, data DataReader, notifier Notifier, appURL string, log zerolog.Logger) *WeeklyService {
	return &WeeklyService{store: store, orgMail: newOrgMail(WeeklyMail, store, data, notifier, appURL, log)}
}

func (s *WeeklyService) WithClock(now func() time.Time) *WeeklyService {
	s.now = now
	return s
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
	return s.sendAll(ctx, start, WeeklyText)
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
