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

type weeklyMail struct {
	mu     sync.Mutex
	sent   map[string]int
	broken string
	body   string
}

func (m *weeklyMail) Notify(_ context.Context, to, _, body string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if to == m.broken {
		return errors.New("synthetic transport down")
	}
	m.sent[to]++
	m.body = body
	return nil
}

func TestWeeklyEmailIsOffUntilAskedForAndSentOnce(t *testing.T) {
	f := p5ReportTestDB(t)
	ctx := context.Background()
	monday := time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC)
	at := monday.Add(7 * time.Hour)
	mail := &weeklyMail{sent: map[string]int{}, broken: "p5-report-admin-one@example.invalid"}
	service := func() *usagereport.WeeklyService {
		return usagereport.NewWeeklyService(f.repo, f.repo, mail, "https://app.example.invalid/", zerolog.Nop()).WithClock(func() time.Time { return at })
	}
	f.usage(t, p5ReportOrgOne, p5ReportOwnerOne, monday.Add(-time.Hour), "small", "1")
	f.usage(t, p5ReportOrgOff, p5ReportOwnerOne, monday.Add(-time.Hour), "small", "1")

	on, err := service().Email(ctx, p5ReportOrgOne)
	require.NoError(t, err)
	require.False(t, on)
	n, err := service().NotifyOnce(ctx)
	require.NoError(t, err)
	require.Zero(t, n, "nobody asked for it")

	for _, org := range []uint{p5ReportOrgOne, p5ReportOrgTwo, p5ReportOrgNew} {
		require.NoError(t, service().SetEmail(ctx, org, true, nil))
	}
	require.NoError(t, f.repo.SaveSettings(ctx, usagereport.Settings{OrganizationID: p5ReportOrgOne, MonthlyAuto: false, UpdatedAt: at}))
	on, err = service().Email(ctx, p5ReportOrgOne)
	require.NoError(t, err)
	require.True(t, on, "the monthly settings leave the weekly one alone")
	monthly, err := f.repo.Settings(ctx, p5ReportOrgNew)
	require.NoError(t, err)
	require.True(t, monthly.MonthlyAuto, "and the weekly one leaves the monthly ones alone")

	at = monday.Add(5 * time.Hour)
	n, err = service().NotifyOnce(ctx)
	require.NoError(t, err)
	require.Zero(t, n, "the figures have not settled")

	at = monday.Add(7 * time.Hour)
	var wait sync.WaitGroup
	for range 4 {
		wait.Go(func() {
			_, err := service().NotifyOnce(ctx)
			require.NoError(t, err)
		})
	}
	wait.Wait()
	require.Equal(t, map[string]int{"p5-report-owner-one@example.invalid": 1}, mail.sent, "one try, to the organization that used something")
	require.NotContains(t, mail.body, "$")
	require.Contains(t, mail.body, "https://app.example.invalid/insights?view=overview")

	mail.broken = ""
	n, err = service().NotifyOnce(ctx)
	require.NoError(t, err)
	require.Zero(t, n, "a failed try waits")
	at = at.Add(11 * time.Minute)
	_, err = service().NotifyOnce(ctx)
	require.NoError(t, err)
	at = at.Add(time.Hour)
	n, err = service().NotifyOnce(ctx)
	require.NoError(t, err)
	require.Zero(t, n)
	require.Equal(t, map[string]int{"p5-report-owner-one@example.invalid": 1, "p5-report-admin-one@example.invalid": 1}, mail.sent)
}

func TestWeeklyEmailGivesUp(t *testing.T) {
	f := p5ReportTestDB(t)
	ctx := context.Background()
	monday := time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC)
	at := monday.Add(7 * time.Hour)
	mail := &p5ReportFailMail{}
	service := usagereport.NewWeeklyService(f.repo, f.repo, mail, "", zerolog.Nop()).WithClock(func() time.Time { return at })
	f.usage(t, p5ReportOrgTwo, p5ReportOwnerTwo, monday.Add(-time.Hour), "small", "1")
	require.NoError(t, service.SetEmail(ctx, p5ReportOrgTwo, true, nil))
	for range 10 {
		_, err := service.NotifyOnce(ctx)
		require.NoError(t, err)
		at = at.Add(11 * time.Minute)
	}
	require.Equal(t, 5, mail.calls)
	require.NoError(t, f.db.Exec(`UPDATE org_weekly_emails SET attempts = 0`).Error)
	at = monday.Add(73 * time.Hour)
	n, err := service.NotifyOnce(ctx)
	require.NoError(t, err)
	require.Zero(t, n, "an old week is not announced")
}
