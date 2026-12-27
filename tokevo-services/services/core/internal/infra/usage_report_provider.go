package infrastructure

import (
	"context"
	"time"

	"github.com/rs/zerolog"

	"tokevo/core/internal/config"
	"tokevo/core/internal/domain/insights/routinginsights"
	"tokevo/core/internal/domain/limits/budgetalerts"
	"tokevo/core/internal/domain/people/organization"
	"tokevo/core/internal/domain/usage/tokenusage"
	"tokevo/core/internal/domain/usage/usagereport"
	"tokevo/core/internal/infra/database/repository/usage/usagereportrepo"
	"tokevo/core/internal/infra/notifymail"
)

type reportMailer struct{ sender *notifymail.Sender }

func (m reportMailer) Notify(ctx context.Context, to, subject, body string) error {
	return m.sender.Send(ctx, budgetalerts.Message{To: to, Subject: subject, Body: body})
}

func usageReportNotifier(cfg *config.Config) (usagereport.Notifier, error) {
	sender, err := notifymail.New(notifymail.Config{
		Host: cfg.NotificationSMTPHost, Port: cfg.NotificationSMTPPort,
		Username: cfg.NotificationSMTPUsername, Password: cfg.NotificationSMTPPassword,
		From: cfg.NotificationSMTPFrom, RequireTLS: cfg.NotificationSMTPRequireTLS,
	})
	if err != nil || sender == nil {
		return nil, err
	}
	return reportMailer{sender: sender}, nil
}

func ProvideUsageReportService(cfg *config.Config, repo *usagereportrepo.Repository, usage *tokenusage.Service,
	routing *routinginsights.Service, orgs *organization.Service, log zerolog.Logger) (*usagereport.Service, error) {
	notifier, err := usageReportNotifier(cfg)
	if err != nil {
		return nil, err
	}
	var routingReader usagereport.RoutingReader
	if routing != nil {
		routingReader = routing
	}
	builder := usagereport.NewBuilder(repo, usage, routingReader, orgs)
	return usagereport.NewService(repo, builder, repo, notifier, cfg.NotificationAppURL, log), nil
}

func ProvideWeeklySummaryService(cfg *config.Config, repo *usagereportrepo.Repository, log zerolog.Logger) (*usagereport.WeeklyService, error) {
	notifier, err := usageReportNotifier(cfg)
	if err != nil {
		return nil, err
	}
	return usagereport.NewWeeklyService(repo, repo, notifier, cfg.NotificationAppURL, log), nil
}

func ProvideSpendAlertService(cfg *config.Config, repo *usagereportrepo.Repository, usage *tokenusage.Service, log zerolog.Logger) (*usagereport.SpendAlertService, error) {
	notifier, err := usageReportNotifier(cfg)
	if err != nil {
		return nil, err
	}
	return usagereport.NewSpendAlertService(repo, spendDays{usage: usage}, repo, notifier, cfg.NotificationAppURL, log), nil
}

type spendDays struct{ usage *tokenusage.Service }

func (s spendDays) UnusualDays(ctx context.Context, orgID uint, now time.Time) ([]time.Time, error) {
	forecast, err := s.usage.GetSpendForecast(ctx, tokenusage.AnalyticsScope{OrganizationID: &orgID}, now)
	if err != nil {
		return nil, err
	}
	days := make([]time.Time, 0, len(forecast.UnusualDays))
	for _, d := range forecast.UnusualDays {
		days = append(days, d.Day)
	}
	return days, nil
}

func ProvideUsageReportJob(svc *usagereport.Service, weekly *usagereport.WeeklyService, spend *usagereport.SpendAlertService) *usagereport.Job {
	return usagereport.NewJob(svc, 0, 0).WithWeekly(weekly).WithSpendAlerts(spend)
}
