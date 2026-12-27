package usagereportrepo

import (
	"context"
	"time"

	"tokevo/core/internal/domain/usage/usagereport"
)

var _ usagereport.WeeklyStore = (*Repository)(nil)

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
