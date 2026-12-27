package usagereport

import (
	"context"
	"strings"
	"time"

	"github.com/rs/zerolog"
)

type MailKind string

const (
	WeeklyMail     MailKind = "weekly summary"
	SpendAlertMail MailKind = "unusual spend"

	mailRetryAfter = 10 * time.Minute
)

type MailClaim struct {
	OrganizationID uint
	Attempt        int
	Delivered      []string
}

type MailStore interface {
	MailSetting(ctx context.Context, kind MailKind, orgID uint) (bool, error)
	SetMailSetting(ctx context.Context, kind MailKind, orgID uint, on bool, by *uint, at time.Time) error
	ClaimMail(ctx context.Context, kind MailKind, day, now, leaseUntil time.Time, maxAttempts int) (*MailClaim, error)
	FinishMail(ctx context.Context, kind MailKind, orgID uint, day, held time.Time, sentAt, retryAt *time.Time, errMsg string, delivered []string) (bool, error)
	Recipients(ctx context.Context, orgID uint) ([]string, error)
}

type orgMail struct {
	kind     MailKind
	mails    MailStore
	data     DataReader
	notifier Notifier
	appURL   string
	log      zerolog.Logger
	now      func() time.Time
	lease    time.Duration
}

func newOrgMail(kind MailKind, mails MailStore, data DataReader, notifier Notifier, appURL string, log zerolog.Logger) orgMail {
	return orgMail{kind: kind, mails: mails, data: data, notifier: notifier, appURL: strings.TrimRight(appURL, "/"),
		log: log.With().Str("component", "organization-mail").Str("mail", string(kind)).Logger(), now: time.Now, lease: defaultLease}
}

func (m *orgMail) EmailConfigured() bool { return m.notifier != nil }

func (m *orgMail) Email(ctx context.Context, orgID uint) (bool, error) {
	return m.mails.MailSetting(ctx, m.kind, orgID)
}

func (m *orgMail) SetEmail(ctx context.Context, orgID uint, on bool, by *uint) error {
	return m.mails.SetMailSetting(ctx, m.kind, orgID, on, by, m.now().UTC())
}

type mailText func(orgName string, day time.Time, appURL string) (subject, body string)

func (m *orgMail) sendAll(ctx context.Context, day time.Time, text mailText) (int, error) {
	handled := 0
	for {
		claimedAt := m.now().UTC()
		held := claimedAt.Add(m.lease).Truncate(time.Microsecond)
		claim, err := m.mails.ClaimMail(ctx, m.kind, day, claimedAt, held, maxNotifyAttempts)
		if err != nil || claim == nil {
			return handled, err
		}
		handled++
		if err := m.send(ctx, *claim, day, held, text); err != nil {
			return handled, err
		}
	}
}

func (m *orgMail) send(ctx context.Context, claim MailClaim, day, held time.Time, text mailText) error {
	mail := announcement{notifier: m.notifier, now: m.now, held: held,
		recipients: func() ([]string, error) { return m.mails.Recipients(ctx, claim.OrganizationID) },
		text: func() (string, string, error) {
			org, err := m.data.Organization(ctx, claim.OrganizationID)
			if err != nil {
				return "", "", err
			}
			subject, body := text(org.Name, day, m.appURL)
			return subject, body, nil
		},
		panicked: func(value any) {
			m.log.Error().Uint("organization_id", claim.OrganizationID).Interface("panic", value).Msg("announcement panicked")
		}}
	delivered, err := mail.send(ctx, claim.Delivered)
	at := m.now().UTC()
	sentAt, retryAt, msg := &at, (*time.Time)(nil), ""
	if err != nil {
		m.log.Warn().Err(err).Uint("organization_id", claim.OrganizationID).Int("attempt", claim.Attempt).Msg("email failed")
		later := at.Add(mailRetryAfter)
		sentAt, retryAt, msg = nil, &later, err.Error()
	}
	ok, err := m.mails.FinishMail(ctx, m.kind, claim.OrganizationID, day, held, sentAt, retryAt, msg, delivered)
	if err == nil && !ok {
		m.log.Info().Uint("organization_id", claim.OrganizationID).Msg("lease taken over by another worker; leaving it")
	}
	return err
}
