package infrastructure

import (
	"context"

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

func ProvideUsageReportService(cfg *config.Config, repo *usagereportrepo.Repository, usage *tokenusage.Service,
	routing *routinginsights.Service, orgs *organization.Service, log zerolog.Logger) (*usagereport.Service, error) {
	sender, err := notifymail.New(notifymail.Config{
		Host: cfg.NotificationSMTPHost, Port: cfg.NotificationSMTPPort,
		Username: cfg.NotificationSMTPUsername, Password: cfg.NotificationSMTPPassword,
		From: cfg.NotificationSMTPFrom, RequireTLS: cfg.NotificationSMTPRequireTLS,
	})
	if err != nil {
		return nil, err
	}
	var notifier usagereport.Notifier
	if sender != nil {
		notifier = reportMailer{sender: sender}
	}
	var routingReader usagereport.RoutingReader
	if routing != nil {
		routingReader = routing
	}
	builder := usagereport.NewBuilder(repo, usage, routingReader, orgs)
	return usagereport.NewService(repo, builder, repo, notifier, cfg.NotificationAppURL, log), nil
}

func ProvideUsageReportJob(svc *usagereport.Service) *usagereport.Job {
	return usagereport.NewJob(svc, 0, 0)
}
