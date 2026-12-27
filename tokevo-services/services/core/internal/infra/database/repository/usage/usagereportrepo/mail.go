package usagereportrepo

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/lib/pq"

	"tokevo/core/internal/domain/usage/usagereport"
)

var _ usagereport.SpendAlertStore = (*Repository)(nil)

var mailTables = map[usagereport.MailKind]*strings.Replacer{
	usagereport.WeeklyMail:     strings.NewReplacer("{table}", "org_weekly_emails", "{day}", "week_start", "{setting}", "email_weekly"),
	usagereport.SpendAlertMail: strings.NewReplacer("{table}", "org_spend_alert_emails", "{day}", "day", "{setting}", "email_unusual_days"),
}

func (r *Repository) MailSetting(ctx context.Context, kind usagereport.MailKind, orgID uint) (bool, error) {
	var on []bool
	err := r.conn(ctx).Raw(mailTables[kind].Replace(`SELECT {setting} FROM org_usage_report_settings WHERE organization_id = ?`), orgID).Scan(&on).Error
	return len(on) > 0 && on[0], err
}

func (r *Repository) SetMailSetting(ctx context.Context, kind usagereport.MailKind, orgID uint, on bool, by *uint, at time.Time) error {
	return r.conn(ctx).Exec(mailTables[kind].Replace(`
		INSERT INTO org_usage_report_settings (organization_id, {setting}, updated_by, updated_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (organization_id) DO UPDATE SET {setting} = EXCLUDED.{setting},
			updated_by = EXCLUDED.updated_by, updated_at = EXCLUDED.updated_at`), orgID, on, by, at).Error
}

func (r *Repository) SpendAlertCandidates(ctx context.Context, day time.Time) ([]uint, error) {
	var ids []uint
	err := r.conn(ctx).Raw(`
		SELECT o.id FROM org_usage_report_settings s JOIN organizations o ON o.id = s.organization_id
		 WHERE s.email_unusual_days AND o.archived_at IS NULL
		   AND NOT EXISTS (SELECT 1 FROM org_spend_alert_emails e WHERE e.organization_id = o.id AND e.day = ?::text::date)
		 ORDER BY o.id`, day.Format(time.DateOnly)).Scan(&ids).Error
	return ids, err
}

func (r *Repository) QueueSpendAlert(ctx context.Context, orgID uint, day time.Time) error {
	return r.conn(ctx).Exec(`INSERT INTO org_spend_alert_emails (organization_id, day) VALUES (?, ?::text::date) ON CONFLICT DO NOTHING`,
		orgID, day.Format(time.DateOnly)).Error
}

func (r *Repository) ClaimMail(ctx context.Context, kind usagereport.MailKind, day, now, leaseUntil time.Time, maxAttempts int) (*usagereport.MailClaim, error) {
	var rows []struct {
		OrganizationID uint
		Attempts       int
		Delivered      string
	}
	err := r.conn(ctx).Raw(mailTables[kind].Replace(`
		UPDATE {table} e SET attempts = e.attempts + 1, lease_until = ?
		  FROM (SELECT w.organization_id, w.{day}
		          FROM {table} w
		         WHERE w.{day} = ?::text::date AND w.sent_at IS NULL AND w.attempts < ?
		           AND (w.lease_until IS NULL OR w.lease_until < ?)
		           AND EXISTS (SELECT 1 FROM org_usage_report_settings s WHERE s.organization_id = w.organization_id AND s.{setting})
		         ORDER BY w.organization_id LIMIT 1 FOR UPDATE SKIP LOCKED) due
		 WHERE e.organization_id = due.organization_id AND e.{day} = due.{day}
		RETURNING e.organization_id, e.attempts, to_json(e.delivered)::text AS delivered`),
		leaseUntil, day.Format(time.DateOnly), maxAttempts, now).Scan(&rows).Error
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	claim := usagereport.MailClaim{OrganizationID: rows[0].OrganizationID, Attempt: rows[0].Attempts}
	if err := json.Unmarshal([]byte(rows[0].Delivered), &claim.Delivered); err != nil {
		return nil, fmt.Errorf("decode %s email delivery set: %w", kind, err)
	}
	return &claim, nil
}

func (r *Repository) FinishMail(ctx context.Context, kind usagereport.MailKind, orgID uint, day, held time.Time, sentAt, retryAt *time.Time, errMsg string, delivered []string) (bool, error) {
	var failure *string
	if errMsg != "" {
		errMsg = boundedText(errMsg, maxErrorBytes)
		failure = &errMsg
	}
	res := r.conn(ctx).Exec(mailTables[kind].Replace(`
		UPDATE {table} SET sent_at = ?, lease_until = ?, error = ?,
			delivered = ARRAY(SELECT DISTINCT d FROM unnest(delivered || ?::text[]) AS d ORDER BY d)
		 WHERE organization_id = ? AND {day} = ?::text::date AND sent_at IS NULL AND lease_until = ?`),
		sentAt, retryAt, failure, pq.StringArray(append([]string{}, delivered...)), orgID, day.Format(time.DateOnly), held)
	return res.RowsAffected == 1, res.Error
}
