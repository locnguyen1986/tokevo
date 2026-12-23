package budgetalertrepo

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/rs/zerolog/log"

	"gorm.io/gorm"

	"tokevo/contract/dbutil"
	"tokevo/core/internal/domain/limits/budgetalerts"
	"tokevo/core/internal/domain/limits/usagelimits"
	"tokevo/core/internal/infra/database/repository/limits/usagelimitsrepo"
	"tokevo/core/internal/infra/database/transaction"
)

const maxMemberRecipients = 50

var managerRoles = []string{"owner", "admin", "billing_admin"}

type Repository struct {
	db *transaction.Database
}

var _ budgetalerts.Repository = (*Repository)(nil)

func NewRepository(db *transaction.Database) *Repository {
	return &Repository{db: db}
}

func (r *Repository) conn(ctx context.Context) *gorm.DB { return r.db.GetTx(ctx).WithContext(ctx) }

type claimedRow struct {
	ID            int64
	Attempts      int
	BudgetEventID int64
}

func (r *Repository) ClaimDue(ctx context.Context, now, leaseUntil time.Time, limit int) ([]budgetalerts.Pending, error) {
	var rows []claimedRow
	err := r.conn(ctx).Raw(`
		UPDATE notification_outbox o SET next_attempt_at = ?
		 WHERE o.id IN (
			SELECT id FROM notification_outbox
			 WHERE status = 'pending' AND kind = ? AND next_attempt_at <= ?
			 ORDER BY next_attempt_at, id
			 LIMIT ? FOR UPDATE SKIP LOCKED)
		RETURNING o.id, o.attempts, o.budget_event_id`,
		leaseUntil, usagelimitsrepo.NotificationKindBudgetThreshold, now, limit).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make([]budgetalerts.Pending, 0, len(rows))
	for _, row := range rows {
		p, err := r.load(ctx, row)
		p.LeaseUntil = leaseUntil
		if err != nil {
			attempts := row.Attempts + 1
			var resched error
			if attempts >= budgetalerts.MaxAttempts {
				resched = r.Complete(ctx, row.ID, "failed", now)
			} else {
				resched = r.Retry(ctx, row.ID, attempts, now.Add(budgetalerts.Backoff(attempts)), err.Error())
			}
			log.Warn().Err(err).AnErr("reschedule_error", resched).Int64("outbox_id", row.ID).Int("attempt", attempts).Msg("[budget-alerts] outbox row could not be loaded")
			continue
		}
		out = append(out, p)
	}
	return out, nil
}

func (r *Repository) load(ctx context.Context, row claimedRow) (budgetalerts.Pending, error) {
	p := budgetalerts.Pending{OutboxID: row.ID, Attempts: row.Attempts}
	if err := r.conn(ctx).First(&p.Event, row.BudgetEventID).Error; err != nil {
		return p, err
	}
	if err := r.conn(ctx).First(&p.Policy, p.Event.PolicyID).Error; err != nil {
		return p, err
	}
	if p.Event.OrganizationID != nil {
		var names []string
		if err := r.conn(ctx).Table("organizations").Where("id = ?", *p.Event.OrganizationID).Pluck("name", &names).Error; err != nil {
			return p, err
		}
		if len(names) == 1 {
			p.OrganizationName = names[0]
		}
	}
	name, err := r.scopeName(ctx, p.Policy)
	if err != nil {
		return p, err
	}
	p.ScopeName = name
	return p, nil
}

func (r *Repository) scopeName(ctx context.Context, policy usagelimits.Policy) (string, error) {
	if policy.ScopeID == nil {
		return "", nil
	}
	var names []string
	var err error
	switch policy.ScopeKind {
	case usagelimits.ScopeTeam:
		err = r.conn(ctx).Table("teams").Where("id = ?", *policy.ScopeID).Pluck("name", &names).Error
		if len(names) == 1 {
			names[0] = "team " + names[0]
		}
	case usagelimits.ScopeUser:
		err = r.conn(ctx).Table("users").Where("id = ?", *policy.ScopeID).Pluck("email", &names).Error
	default:
		return "", nil
	}
	if err != nil || len(names) != 1 {
		return "", err
	}
	return names[0], nil
}

const activeMember = "m.organization_id = ? AND m.disabled_at IS NULL AND u.deleted_at IS NULL"

func (r *Repository) Recipients(ctx context.Context, p budgetalerts.Pending) ([]budgetalerts.Recipient, error) {
	var out []budgetalerts.Recipient
	seen := map[string]bool{}
	add := func(emails []string, reason string) {
		for _, e := range emails {
			e = strings.ToLower(strings.TrimSpace(e))
			if e == "" || seen[e] {
				continue
			}
			seen[e] = true
			out = append(out, budgetalerts.Recipient{Email: e, Reason: reason})
		}
	}
	if p.Event.OrganizationID == nil {
		return nil, nil
	}
	org := *p.Event.OrganizationID
	var managers []string
	if err := r.conn(ctx).Table("organization_members m").Joins("JOIN users u ON u.id = m.user_id").
		Where(activeMember+" AND m.role IN ?", org, managerRoles).Order("u.id").Pluck("u.email", &managers).Error; err != nil {
		return nil, err
	}
	add(managers, "manager")

	var members []string
	switch {
	case strings.HasPrefix(p.Event.SubjectKey, "user:"):
		id, err := strconv.ParseUint(strings.TrimPrefix(p.Event.SubjectKey, "user:"), 10, 64)
		if err == nil {
			if err := r.conn(ctx).Table("organization_members m").Joins("JOIN users u ON u.id = m.user_id").
				Where(activeMember+" AND u.id = ?", org, id).Pluck("u.email", &members).Error; err != nil {
				return nil, err
			}
		}
	case p.Policy.ScopeKind == usagelimits.ScopeTeam && p.Policy.ScopeID != nil:
		if err := r.conn(ctx).Table("team_members tm").Joins("JOIN organization_members m ON m.user_id = tm.user_id").
			Joins("JOIN users u ON u.id = m.user_id").
			Where(activeMember+" AND tm.team_id = ?", org, *p.Policy.ScopeID).Order("u.id").Limit(maxMemberRecipients).Pluck("u.email", &members).Error; err != nil {
			return nil, err
		}
	}
	add(members, "member")

	var reached []string
	if err := r.conn(ctx).Table("notification_deliveries").Where("outbox_id = ? AND status = ?", p.OutboxID, budgetalerts.StatusSent).
		Pluck("recipient", &reached).Error; err != nil {
		return nil, err
	}
	done := map[string]bool{}
	for _, e := range reached {
		done[e] = true
	}
	remaining := out[:0]
	for _, rcpt := range out {
		if !done[rcpt.Email] {
			remaining = append(remaining, rcpt)
		}
	}
	return remaining, nil
}

func (r *Repository) RecordDeliveries(ctx context.Context, outboxID int64, deliveries []budgetalerts.Delivery) error {
	for _, d := range deliveries {
		if err := r.conn(ctx).Exec(`INSERT INTO notification_deliveries (outbox_id, channel, recipient, status, error, attempted_at) VALUES (?, ?, ?, ?, NULLIF(?, ''), ?)`,
			outboxID, d.Channel, d.Recipient, d.Status, dbutil.TruncateText(d.Error, 1000), d.At).Error; err != nil {
			return err
		}
	}
	return nil
}

func (r *Repository) Renew(ctx context.Context, outboxID int64, held, until time.Time) (bool, error) {
	res := r.conn(ctx).Exec(`UPDATE notification_outbox SET next_attempt_at = ? WHERE id = ? AND status = 'pending' AND next_attempt_at = ?`,
		until, outboxID, held)
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1, nil
}

func (r *Repository) Complete(ctx context.Context, outboxID int64, status string, now time.Time) error {
	return r.conn(ctx).Exec(`UPDATE notification_outbox SET status = ?, completed_at = ?, attempts = attempts + 1 WHERE id = ?`, status, now, outboxID).Error
}

func (r *Repository) Retry(ctx context.Context, outboxID int64, attempts int, next time.Time, lastErr string) error {
	return r.conn(ctx).Exec(`UPDATE notification_outbox SET attempts = ?, next_attempt_at = ?, last_error = ? WHERE id = ?`, attempts, next, dbutil.TruncateText(lastErr, 1000), outboxID).Error
}

type deliveryRow struct {
	EventID     int64
	Channel     string
	Recipient   string
	Status      string
	Error       *string
	AttemptedAt time.Time
}

func (r *Repository) ListEvents(ctx context.Context, policyID int64, limit int) ([]budgetalerts.EventView, error) {
	var events []usagelimits.Event
	if err := r.conn(ctx).Where("policy_id = ?", policyID).Order("occurred_at DESC, id DESC").Limit(limit).Find(&events).Error; err != nil {
		return nil, err
	}
	out := make([]budgetalerts.EventView, 0, len(events))
	if len(events) == 0 {
		return out, nil
	}
	ids := make([]int64, 0, len(events))
	for _, e := range events {
		ids = append(ids, e.ID)
	}
	var rows []deliveryRow
	if err := r.conn(ctx).Raw(`SELECT o.budget_event_id AS event_id, d.channel, d.recipient, d.status, d.error, d.attempted_at
		FROM notification_deliveries d JOIN notification_outbox o ON o.id = d.outbox_id
		WHERE o.budget_event_id IN ? ORDER BY d.attempted_at, d.id`, ids).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("load budget alert deliveries: %w", err)
	}
	byEvent := map[int64][]budgetalerts.Delivery{}
	for _, row := range rows {
		d := budgetalerts.Delivery{Channel: row.Channel, Recipient: row.Recipient, Status: row.Status, At: row.AttemptedAt}
		if row.Error != nil {
			d.Error = *row.Error
		}
		byEvent[row.EventID] = append(byEvent[row.EventID], d)
	}
	for _, e := range events {
		deliveries := byEvent[e.ID]
		if deliveries == nil {
			deliveries = []budgetalerts.Delivery{}
		}
		out = append(out, budgetalerts.EventView{Event: e, Deliveries: deliveries})
	}
	return out, nil
}
