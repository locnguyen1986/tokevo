package usagereport

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/rs/zerolog"
)

type SpendDays interface {
	UnusualDays(ctx context.Context, orgID uint, now time.Time) ([]time.Time, error)
}

type SpendAlertStore interface {
	MailStore
	SpendAlertCandidates(ctx context.Context, day time.Time) ([]uint, error)
	QueueSpendAlert(ctx context.Context, orgID uint, day time.Time) error
}

type SpendAlertService struct {
	orgMail
	store SpendAlertStore
	spend SpendDays
}

func NewSpendAlertService(store SpendAlertStore, spend SpendDays, data DataReader, notifier Notifier, appURL string, log zerolog.Logger) *SpendAlertService {
	return &SpendAlertService{store: store, spend: spend, orgMail: newOrgMail(SpendAlertMail, store, data, notifier, appURL, log)}
}

func (s *SpendAlertService) WithClock(now func() time.Time) *SpendAlertService {
	s.now = now
	return s
}

func (s *SpendAlertService) NotifyOnce(ctx context.Context) (int, error) {
	if s.notifier == nil {
		return 0, nil
	}
	now := s.now().UTC()
	today := now.Truncate(24 * time.Hour)
	yesterday := today.AddDate(0, 0, -1)
	candidates, err := s.store.SpendAlertCandidates(ctx, today)
	if err != nil {
		return 0, err
	}
	var failed []error
	for _, orgID := range candidates {
		days, err := s.spend.UnusualDays(ctx, orgID, now)
		if err != nil {
			failed = append(failed, fmt.Errorf("organization %d: %w", orgID, err))
			continue
		}
		for _, day := range days {
			if day.Before(yesterday) {
				continue
			}
			if err := s.store.QueueSpendAlert(ctx, orgID, day); err != nil {
				return 0, err
			}
		}
	}
	handled := 0
	for _, day := range []time.Time{yesterday, today} {
		n, err := s.sendAll(ctx, day, SpendAlertText)
		handled += n
		if err != nil {
			return handled, err
		}
	}
	return handled, errors.Join(failed...)
}

const SpendAlertPath = "/analytics?scope=org&tab=tokenomics"

func SpendAlertText(orgName string, day time.Time, appURL string) (string, string) {
	var b strings.Builder
	fmt.Fprintf(&b, "%s spent over three times its usual day on AI models on %s (UTC).\n\n", orgName, day.Format("2 January 2006"))
	b.WriteString("This can be planned work. It can also be a tool that repeats itself or a key that leaked.\n\n")
	if appURL != "" {
		fmt.Fprintf(&b, "See what caused it in Tokevo: %s%s\n\n", appURL, SpendAlertPath)
	} else {
		b.WriteString("See what caused it in Tokevo under Analytics > Tokenomics.\n\n")
	}
	b.WriteString("You receive this because you are an owner or admin of the organization and it emails unusual days. ")
	b.WriteString("An organization admin can turn this off on the Insights page, under Emails.\n")
	return fmt.Sprintf("Unusual AI spending in %s", orgName), b.String()
}
