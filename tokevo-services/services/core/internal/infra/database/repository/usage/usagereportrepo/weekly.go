package usagereportrepo

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/lib/pq"

	"tokevo/core/internal/domain/usage/usagereport"
)

var _ usagereport.WeeklyStore = (*Repository)(nil)

func (r *Repository) WeeklyEmail(ctx context.Context, orgID uint) (bool, error) {
	var on []bool
	err := r.conn(ctx).Raw(`SELECT email_weekly FROM org_usage_report_settings WHERE organization_id = ?`, orgID).Scan(&on).Error
	return len(on) > 0 && on[0], err
}

func (r *Repository) SetWeeklyEmail(ctx context.Context, orgID uint, on bool, by *uint, at time.Time) error {
	return r.conn(ctx).Exec(`
		INSERT INTO org_usage_report_settings (organization_id, email_weekly, updated_by, updated_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (organization_id) DO UPDATE SET email_weekly = EXCLUDED.email_weekly,
			updated_by = EXCLUDED.updated_by, updated_at = EXCLUDED.updated_at`, orgID, on, by, at).Error
}

func (r *Repository) QueueWeekly(ctx context.Context, start, end time.Time) (int, error) {
	res := r.conn(ctx).Exec(`
		INSERT INTO org_weekly_emails (organization_id, week_start)
		SELECT o.id, ?::text::date
		  FROM org_usage_report_settings s JOIN organizations o ON o.id = s.organization_id
		 WHERE s.email_weekly AND o.archived_at IS NULL
		   AND NOT EXISTS (SELECT 1 FROM org_weekly_emails e WHERE e.organization_id = o.id AND e.week_start = ?::text::date)
		   AND EXISTS (SELECT 1 FROM token_usage t WHERE t.organization_id = o.id AND t.created_at >= ? AND t.created_at < ?)
		ON CONFLICT DO NOTHING`, start.Format(time.DateOnly), start.Format(time.DateOnly), start, end)
	return int(res.RowsAffected), res.Error
}

func (r *Repository) ClaimWeekly(ctx context.Context, start, now, leaseUntil time.Time, maxAttempts int) (*usagereport.WeeklyClaim, error) {
	var rows []struct {
		OrganizationID uint
		Attempts       int
		Delivered      string
	}
	err := r.conn(ctx).Raw(`
		UPDATE org_weekly_emails e SET attempts = e.attempts + 1, lease_until = ?
		  FROM (SELECT w.organization_id, w.week_start
		          FROM org_weekly_emails w
		         WHERE w.week_start = ?::text::date AND w.sent_at IS NULL AND w.attempts < ?
		           AND (w.lease_until IS NULL OR w.lease_until < ?)
		           AND EXISTS (SELECT 1 FROM org_usage_report_settings s WHERE s.organization_id = w.organization_id AND s.email_weekly)
		         ORDER BY w.organization_id LIMIT 1 FOR UPDATE SKIP LOCKED) due
		 WHERE e.organization_id = due.organization_id AND e.week_start = due.week_start
		RETURNING e.organization_id, e.attempts, to_json(e.delivered)::text AS delivered`,
		leaseUntil, start.Format(time.DateOnly), maxAttempts, now).Scan(&rows).Error
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	claim := usagereport.WeeklyClaim{OrganizationID: rows[0].OrganizationID, Attempt: rows[0].Attempts}
	if err := json.Unmarshal([]byte(rows[0].Delivered), &claim.Delivered); err != nil {
		return nil, fmt.Errorf("decode weekly summary delivery set: %w", err)
	}
	return &claim, nil
}

func (r *Repository) FinishWeekly(ctx context.Context, orgID uint, start, held time.Time, sentAt, retryAt *time.Time, errMsg string, delivered []string) (bool, error) {
	var failure *string
	if errMsg != "" {
		errMsg = boundedText(errMsg, maxErrorBytes)
		failure = &errMsg
	}
	res := r.conn(ctx).Exec(`
		UPDATE org_weekly_emails SET sent_at = ?, lease_until = ?, error = ?,
			delivered = ARRAY(SELECT DISTINCT d FROM unnest(delivered || ?::text[]) AS d ORDER BY d)
		 WHERE organization_id = ? AND week_start = ?::text::date AND sent_at IS NULL AND lease_until = ?`,
		sentAt, retryAt, failure, pq.StringArray(append([]string{}, delivered...)), orgID, start.Format(time.DateOnly), held)
	return res.RowsAffected == 1, res.Error
}
