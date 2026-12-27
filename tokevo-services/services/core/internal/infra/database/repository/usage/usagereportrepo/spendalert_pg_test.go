package usagereportrepo

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"tokevo/core/internal/domain/usage/usagereport"
)

type unusualDays map[uint][]time.Time

func (u unusualDays) UnusualDays(_ context.Context, orgID uint, _ time.Time) ([]time.Time, error) {
	if days, ok := u[orgID]; ok {
		return days, nil
	}
	return nil, errors.New("synthetic read failure")
}

func TestSpendAlertIsOffUntilAskedForAndSentOncePerDay(t *testing.T) {
	f := p5ReportTestDB(t)
	ctx := context.Background()
	today := time.Date(2026, 10, 7, 0, 0, 0, 0, time.UTC)
	at := today.Add(9 * time.Hour)
	mail := &weeklyMail{sent: map[string]int{}}
	spend := unusualDays{p5ReportOrgTwo: {today, today.AddDate(0, 0, -2)}, p5ReportOrgArchived: {today}}
	service := usagereport.NewSpendAlertService(f.repo, spend, f.repo, mail, "https://app.example.invalid/", zerolog.Nop()).WithClock(func() time.Time { return at })

	n, err := service.NotifyOnce(ctx)
	require.NoError(t, err)
	require.Zero(t, n, "nobody asked for it")

	for _, org := range []uint{p5ReportOrgOne, p5ReportOrgTwo, p5ReportOrgArchived} {
		require.NoError(t, service.SetEmail(ctx, org, true, nil))
	}
	weekly, err := f.repo.MailSetting(ctx, usagereport.WeeklyMail, p5ReportOrgTwo)
	require.NoError(t, err)
	require.False(t, weekly, "the weekly email is another setting")

	var wait sync.WaitGroup
	for range 4 {
		wait.Go(func() { _, _ = service.NotifyOnce(ctx) })
	}
	wait.Wait()
	_, err = service.NotifyOnce(ctx)
	require.ErrorContains(t, err, "synthetic read failure", "one organization that cannot be read does not stop the others")
	require.Equal(t, map[string]int{"p5-report-owner-two@example.invalid": 1}, mail.sent)
	require.Contains(t, mail.body, "7 October 2026")
	require.NotContains(t, mail.body, "$")

	at = at.Add(24 * time.Hour)
	spend[p5ReportOrgOne] = nil
	spend[p5ReportOrgTwo] = []time.Time{today}
	n, err = service.NotifyOnce(ctx)
	require.NoError(t, err)
	require.Zero(t, n, "yesterday was announced already")
	spend[p5ReportOrgTwo] = []time.Time{today.AddDate(0, 0, 1), today}
	n, err = service.NotifyOnce(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, n)
}
