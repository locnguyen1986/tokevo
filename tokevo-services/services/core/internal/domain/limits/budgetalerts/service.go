package budgetalerts

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/rs/zerolog"
	"github.com/shopspring/decimal"

	"tokevo/core/internal/domain/limits/usagelimits"
	"tokevo/core/internal/domain/platform/notificationwebhook"
)

const (
	StatusSent    = "sent"
	StatusFailed  = "failed"
	StatusSkipped = "skipped"
)

const ChannelEmail = "email"

const MaxAttempts = 6

const leaseDuration = 5 * time.Minute

type Pending struct {
	OutboxID   int64
	Attempts   int
	LeaseUntil time.Time

	Event            usagelimits.Event
	Policy           usagelimits.Policy
	OrganizationName string
	ScopeName        string
}

type Recipient struct {
	Email  string
	Reason string
}

type Delivery struct {
	Channel   string    `json:"channel"`
	Recipient string    `json:"recipient"`
	Status    string    `json:"status"`
	Error     string    `json:"error,omitempty"`
	At        time.Time `json:"attempted_at"`
}

type EventView struct {
	usagelimits.Event
	Deliveries []Delivery `json:"deliveries"`
}

type Repository interface {
	ClaimDue(ctx context.Context, now, leaseUntil time.Time, limit int) ([]Pending, error)
	Renew(ctx context.Context, outboxID int64, held, until time.Time) (bool, error)
	Recipients(ctx context.Context, p Pending) ([]Recipient, error)
	RecordDeliveries(ctx context.Context, outboxID int64, deliveries []Delivery) error
	Complete(ctx context.Context, outboxID int64, status string, now time.Time) error
	Retry(ctx context.Context, outboxID int64, attempts int, next time.Time, lastErr string) error
	ListEvents(ctx context.Context, policyID int64, limit int) ([]EventView, error)
}

type Message struct {
	To      string
	Subject string
	Body    string
}

type Mailer interface {
	Send(ctx context.Context, msg Message) error
}

type Service struct {
	Webhooks *notificationwebhook.Service
	repo     Repository
	mailer   Mailer
	appURL   string
	log      zerolog.Logger
	now      func() time.Time
}

func NewService(repo Repository, mailer Mailer, appURL string, log zerolog.Logger) *Service {
	return &Service{repo: repo, mailer: mailer, appURL: strings.TrimRight(appURL, "/"), log: log, now: time.Now}
}

func (s *Service) EmailConfigured() bool { return s != nil && s.mailer != nil }

func (s *Service) ListEvents(ctx context.Context, policyID int64) ([]EventView, error) {
	if s == nil || s.repo == nil {
		return []EventView{}, nil
	}
	return s.repo.ListEvents(ctx, policyID, 50)
}

func (s *Service) DispatchOnce(ctx context.Context) (int, error) {
	if s == nil || s.repo == nil {
		return 0, nil
	}
	now := s.now()
	pending, err := s.repo.ClaimDue(ctx, now, leaseFrom(now), 20)
	if err != nil {
		return 0, err
	}
	for _, p := range pending {
		if err := s.deliver(ctx, p, now); err != nil {
			s.log.Warn().Err(err).Int64("outbox_id", p.OutboxID).Msg("budget alert delivery failed")
		}
	}
	return len(pending), nil
}

func (s *Service) deliver(ctx context.Context, p Pending, now time.Time) error {
	attempts := p.Attempts + 1
	giveUpOrRetry := func(cause error) error {
		if attempts >= MaxAttempts {
			return errors.Join(cause, s.repo.Complete(ctx, p.OutboxID, "failed", now))
		}
		return errors.Join(cause, s.repo.Retry(ctx, p.OutboxID, attempts, now.Add(Backoff(attempts)), cause.Error()))
	}
	hold := func() (bool, error) {
		until := leaseFrom(s.now())
		ok, err := s.repo.Renew(ctx, p.OutboxID, p.LeaseUntil, until)
		if err != nil || !ok {
			return false, err
		}
		p.LeaseUntil = until
		return true, nil
	}
	lost := func() error {
		s.log.Info().Int64("outbox_id", p.OutboxID).Msg("budget alert lease taken over by another dispatcher; leaving the row to it")
		return nil
	}
	if ok, err := hold(); err != nil {
		return err
	} else if !ok {
		return lost()
	}
	recipients, err := s.repo.Recipients(ctx, p)
	if err != nil {
		return giveUpOrRetry(err)
	}
	if len(recipients) == 0 {
		if err := s.repo.RecordDeliveries(ctx, p.OutboxID, []Delivery{{
			Channel: ChannelEmail, Recipient: "—", Status: StatusSkipped, At: now,
			Error: "no one to notify: the budget has no organization or the organization has no budget managers",
		}}); err != nil {
			return giveUpOrRetry(err)
		}
		return s.repo.Complete(ctx, p.OutboxID, "delivered", now)
	}
	msg := Render(p, s.appURL)
	failed := 0
	var lastErr error
	for _, r := range recipients {
		d := Delivery{Channel: ChannelEmail, Recipient: r.Email, At: now}
		switch s.mailer {
		case nil:
			d.Status, d.Error = StatusSkipped, "email is not configured on this deployment"
		default:
			if ok, err := hold(); err != nil {
				return err
			} else if !ok {
				return lost()
			}
			msg.To = r.Email
			if err := s.mailer.Send(ctx, msg); err != nil {
				d.Status, d.Error = StatusFailed, err.Error()
				failed++
				lastErr = err
			} else {
				d.Status = StatusSent
			}
		}
		if err := s.repo.RecordDeliveries(ctx, p.OutboxID, []Delivery{d}); err != nil {
			return giveUpOrRetry(err)
		}
	}
	if failed > 0 {
		if attempts >= MaxAttempts {
			return s.repo.Complete(ctx, p.OutboxID, "failed", now)
		}
		s.log.Info().Err(lastErr).Int64("outbox_id", p.OutboxID).Int("failed", failed).Int("attempt", attempts).Msg("budget alert partially delivered; retrying")
		return s.repo.Retry(ctx, p.OutboxID, attempts, now.Add(Backoff(attempts)), lastErr.Error())
	}
	return s.repo.Complete(ctx, p.OutboxID, "delivered", now)
}

func leaseFrom(now time.Time) time.Time {
	return now.Add(leaseDuration).Truncate(time.Microsecond)
}

func Backoff(attempts int) time.Duration {
	minutes := math.Min(60, math.Pow(2, float64(attempts-1)))
	return time.Duration(minutes) * time.Minute
}

func Render(p Pending, appURL string) Message {
	name := budgetName(p)
	subject := fmt.Sprintf("[Tokevo] Budget %q reached %d%%", name, p.Event.Threshold)
	var b strings.Builder
	fmt.Fprintf(&b, "The budget %q", name)
	if p.ScopeName != "" {
		fmt.Fprintf(&b, " (%s)", p.ScopeName)
	}
	if p.OrganizationName != "" {
		fmt.Fprintf(&b, " in %s", p.OrganizationName)
	}
	fmt.Fprintf(&b, " has used %d%% of its limit.\n\n", p.Event.Threshold)
	fmt.Fprintf(&b, "Used: %s of %s\n", amount(p.Event.Dimension, p.Event.Used), amount(p.Event.Dimension, p.Event.Limit))
	fmt.Fprintf(&b, "Period: %s\n", PeriodLabel(p.Policy))
	if strings.HasPrefix(p.Event.SubjectKey, "user:") {
		b.WriteString("This is one member's own allowance.\n")
	}
	when := p.Event.PeriodEnd.In(p.Policy.Location()).Format("Mon 2 Jan 2006 15:04 MST")
	if usagelimits.NormalizedWindowKind(p.Policy.WindowKind) == usagelimits.WindowRolling {
		fmt.Fprintf(&b, "The oldest day's usage is released at %s.\n", when)
	} else if usagelimits.NormalizedWindowKind(p.Policy.WindowKind) == usagelimits.WindowDateRange {
		fmt.Fprintf(&b, "The budget ends at %s.\n", when)
	} else {
		fmt.Fprintf(&b, "It resets at %s.\n", when)
	}
	if p.Policy.EnforcementMode == usagelimits.EnforcementBlock {
		if p.Event.Threshold >= 100 {
			b.WriteString("\nRequests this budget covers are now refused until it resets.\n")
		} else {
			b.WriteString("\nAt 100% requests this budget covers are refused until it resets.\n")
		}
	} else {
		b.WriteString("\nThis budget only tracks usage; requests are not refused.\n")
	}
	if appURL != "" {
		fmt.Fprintf(&b, "\nReview it: %s/admin/organization/limits?policy=%d\n", appURL, p.Policy.ID)
	}
	b.WriteString("\nYou receive this because you manage this organization's budgets or are subject to this budget.\n")
	return Message{Subject: subject, Body: b.String()}
}

func budgetName(p Pending) string {
	if p.Policy.Name != nil && strings.TrimSpace(*p.Policy.Name) != "" {
		return strings.TrimSpace(*p.Policy.Name)
	}
	return "Budget #" + strconv.FormatInt(p.Policy.ID, 10)
}

func amount(dimension usagelimits.LimitDimension, v decimal.Decimal) string {
	switch dimension {
	case usagelimits.DimensionUSD:
		return "$" + v.StringFixed(2)
	case usagelimits.DimensionRequests:
		return v.StringFixed(0) + " requests"
	default:
		return v.StringFixed(0) + " tokens"
	}
}

func PeriodLabel(p usagelimits.Policy) string {
	zone := ""
	if name := p.Location().String(); name != "UTC" {
		zone = " (" + name + ")"
	} else if usagelimits.IsZoned(usagelimits.NormalizedWindowKind(p.WindowKind)) {
		zone = " (UTC)"
	}
	switch usagelimits.NormalizedWindowKind(p.WindowKind) {
	case usagelimits.WindowRolling:
		days := 0
		if p.RollingDays != nil {
			days = *p.RollingDays
		}
		return fmt.Sprintf("rolling %d days%s", days, zone)
	case usagelimits.WindowCalendarWeek:
		return "calendar week" + zone
	case usagelimits.WindowCalendarMonth:
		return "calendar month" + zone
	case usagelimits.WindowCalendarQuarter:
		return "calendar quarter" + zone
	case usagelimits.WindowCalendarYear:
		return "calendar year" + zone
	case usagelimits.WindowDateRange:
		if p.StartsAt != nil && p.EndsAt != nil {
			return fmt.Sprintf("%s to %s", p.StartsAt.UTC().Format("2 Jan 2006"), p.EndsAt.UTC().Format("2 Jan 2006"))
		}
		return "date range"
	default:
		return (time.Duration(p.WindowSeconds) * time.Second).String() + " from the first request"
	}
}
