package capturerepo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/lib/pq"
	"gorm.io/gorm"

	"tokevo/core/internal/domain/content/capture"
)

var _ capture.SyncRepository = (*Repository)(nil)

type syncRow struct {
	OrganizationID   uint
	BaseURL          string `gorm:"column:base_url"`
	PublicKey        string
	ProjectID        string
	LangfuseProject  string
	ProjectName      string
	SecretCiphertext string
	KeyID            string
	Content          string
	People           string
	Scope            string
	State            string
	ErrorCode        string
	Failures         int
	RetryAt          *time.Time
	CreatedBy        *uint
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

func (r syncRow) domain() (capture.Sync, error) {
	var scope capture.Scope
	if err := json.Unmarshal([]byte(r.Scope), &scope); err != nil {
		return capture.Sync{}, fmt.Errorf("langfuse sync scope of organization %d: %w", r.OrganizationID, err)
	}
	return capture.Sync{OrganizationID: r.OrganizationID, BaseURL: r.BaseURL, PublicKey: r.PublicKey, ProjectID: r.ProjectID,
		LangfuseProject: r.LangfuseProject, ProjectName: r.ProjectName, SecretCiphertext: r.SecretCiphertext, KeyID: r.KeyID, Content: r.Content, People: r.People,
		Scope: scope, State: r.State, ErrorCode: r.ErrorCode, Failures: r.Failures, RetryAt: r.RetryAt,
		CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}, nil
}

const syncDelay = "15 seconds"

func queueSync(tx *gorm.DB, i capture.IndexRow) error {
	s, err := syncOf(tx, i.OrganizationID)
	if errors.Is(err, capture.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	where, args := scopeSQL(s.Scope, recordColumns)
	return tx.Exec(`INSERT INTO langfuse_sync_records (execution_id, organization_id, next_attempt_at)
SELECT cr.execution_id, cr.organization_id, now() + ?::interval
  FROM capture_records cr JOIN org_langfuse_syncs s ON s.organization_id = cr.organization_id
 WHERE cr.execution_id = ? AND cr.organization_id = ? AND cr.source = 'tokevo' AND `+where+`
ON CONFLICT (execution_id) DO NOTHING`, append([]any{syncDelay, i.ExecutionID, i.OrganizationID}, args...)...).Error
}

func (r *Repository) GetSync(ctx context.Context, orgID uint) (capture.Sync, error) {
	return syncOf(r.db.WithContext(ctx), orgID)
}

func syncOf(db *gorm.DB, orgID uint) (capture.Sync, error) {
	var rows []syncRow
	if err := db.Raw(`SELECT * FROM org_langfuse_syncs WHERE organization_id = ?`, orgID).Scan(&rows).Error; err != nil {
		return capture.Sync{}, err
	}
	if len(rows) == 0 {
		return capture.Sync{}, capture.ErrNotFound
	}
	return rows[0].domain()
}

func (r *Repository) SaveSync(ctx context.Context, s capture.Sync, forget bool) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		err := tx.Exec(`INSERT INTO org_langfuse_syncs (organization_id, base_url, public_key, project_id, langfuse_project, project_name, secret_ciphertext, key_id,
    content, people, scope, state, created_by)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?::jsonb, ?, ?)
ON CONFLICT (organization_id) DO UPDATE SET base_url = EXCLUDED.base_url, public_key = EXCLUDED.public_key, project_id = EXCLUDED.project_id,
    langfuse_project = EXCLUDED.langfuse_project, project_name = EXCLUDED.project_name, secret_ciphertext = EXCLUDED.secret_ciphertext, key_id = EXCLUDED.key_id, content = EXCLUDED.content,
    people = EXCLUDED.people, scope = EXCLUDED.scope, state = EXCLUDED.state, error_code = '', failures = 0, retry_at = NULL, updated_at = now()`,
			s.OrganizationID, s.BaseURL, s.PublicKey, s.ProjectID, s.LangfuseProject, s.ProjectName, s.SecretCiphertext, s.KeyID, s.Content, s.People,
			jsonOf(s.Scope), s.State, s.CreatedBy).Error
		if err != nil {
			return err
		}
		if forget {
			return tx.Exec(`DELETE FROM langfuse_sync_records WHERE organization_id = ?`, s.OrganizationID).Error
		}
		if s.Scope.Empty() {
			return nil
		}
		where, args := scopeSQL(s.Scope, recordColumns)
		return tx.Exec(`DELETE FROM langfuse_sync_records q USING capture_records cr
 WHERE q.organization_id = ? AND q.state <> 'sent' AND cr.execution_id = q.execution_id AND (`+where+`) IS NOT TRUE`,
			append([]any{s.OrganizationID}, args...)...).Error
	})
}

func (r *Repository) SetSyncState(ctx context.Context, orgID uint, state string) (bool, error) {
	res := r.db.WithContext(ctx).Exec(`UPDATE org_langfuse_syncs SET state = ?, error_code = '', failures = 0, retry_at = NULL, updated_at = now()
 WHERE organization_id = ?`, state, orgID)
	return res.RowsAffected == 1, res.Error
}

func (r *Repository) DeleteSync(ctx context.Context, orgID uint) (bool, error) {
	res := r.db.WithContext(ctx).Exec(`DELETE FROM org_langfuse_syncs WHERE organization_id = ?`, orgID)
	return res.RowsAffected == 1, res.Error
}

func (r *Repository) QueuePast(ctx context.Context, orgID uint, since time.Time) (int64, error) {
	s, err := r.GetSync(ctx, orgID)
	if err != nil {
		return 0, err
	}
	where, args := scopeSQL(s.Scope, recordColumns)
	res := r.db.WithContext(ctx).Exec(`INSERT INTO langfuse_sync_records (execution_id, organization_id)
SELECT cr.execution_id, cr.organization_id
  FROM capture_records cr JOIN org_langfuse_syncs s ON s.organization_id = cr.organization_id
 WHERE cr.organization_id = ? AND cr.created_at >= ? AND cr.source = 'tokevo' AND `+where+`
ON CONFLICT (execution_id) DO NOTHING`, append([]any{orgID, since}, args...)...)
	return res.RowsAffected, res.Error
}

func (r *Repository) SyncCounts(ctx context.Context, orgID uint) (capture.SyncCounts, error) {
	var c struct {
		SentToday     int64
		Sent          int64
		Waiting       int64
		Failed        int64
		FailedError   string
		LastSentAt    *time.Time
		OldestWaiting *time.Time
	}
	err := r.db.WithContext(ctx).Raw(`SELECT count(*) FILTER (WHERE state = 'sent' AND sent_at >= date_trunc('day', now() AT TIME ZONE 'UTC') AT TIME ZONE 'UTC') AS sent_today,
       count(*) FILTER (WHERE state = 'sent') AS sent, count(*) FILTER (WHERE state = 'waiting') AS waiting,
       count(*) FILTER (WHERE state = 'failed') AS failed,
       COALESCE((array_agg(error_code ORDER BY queued_at DESC) FILTER (WHERE state = 'failed'))[1], '') AS failed_error,
       max(sent_at) AS last_sent_at, min(queued_at) FILTER (WHERE state = 'waiting') AS oldest_waiting
  FROM langfuse_sync_records WHERE organization_id = ?`, orgID).Scan(&c).Error
	return capture.SyncCounts(c), err
}

func (r *Repository) DueSyncs(ctx context.Context, limit int) ([]capture.Sync, error) {
	var rows []syncRow
	err := r.db.WithContext(ctx).Raw(`SELECT s.* FROM org_langfuse_syncs s
  JOIN LATERAL (SELECT min(next_attempt_at) AS due FROM langfuse_sync_records q WHERE q.organization_id = s.organization_id AND q.state = 'waiting') w ON w.due <= now()
 WHERE s.state = 'on' AND (s.retry_at IS NULL OR s.retry_at <= now())
 ORDER BY w.due LIMIT ?`, limit).Scan(&rows).Error
	out := make([]capture.Sync, 0, len(rows))
	for _, row := range rows {
		s, bad := row.domain()
		if bad != nil {
			return out, bad
		}
		out = append(out, s)
	}
	return out, err
}

func (r *Repository) ClaimSync(ctx context.Context, orgID uint, limit int, lease time.Duration) ([]capture.SyncItem, error) {
	var items []capture.SyncItem
	err := r.db.WithContext(ctx).Raw(`WITH picked AS (
    SELECT execution_id FROM langfuse_sync_records
     WHERE organization_id = ? AND state = 'waiting' AND next_attempt_at <= now()
     ORDER BY next_attempt_at LIMIT ? FOR UPDATE SKIP LOCKED)
UPDATE langfuse_sync_records q SET next_attempt_at = now() + (? * interval '1 second')
  FROM picked WHERE q.execution_id = picked.execution_id
RETURNING q.execution_id, q.attempts, q.queued_at`, orgID, limit, lease.Seconds()).Scan(&items).Error
	return items, err
}

func (r *Repository) MarkSent(ctx context.Context, orgID uint, ids []string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`UPDATE langfuse_sync_records SET state = 'sent', sent_at = now(), error_code = ''
 WHERE execution_id = ANY(?)`, pq.StringArray(ids)).Error; err != nil {
			return err
		}
		return tx.Exec(`UPDATE org_langfuse_syncs SET error_code = '', failures = 0, retry_at = NULL WHERE organization_id = ? AND (failures > 0 OR error_code <> '')`, orgID).Error
	})
}

func (r *Repository) PostponeSync(ctx context.Context, ids []string, until time.Time) error {
	return r.db.WithContext(ctx).Exec(`UPDATE langfuse_sync_records SET next_attempt_at = ? WHERE execution_id = ANY(?) AND state = 'waiting'`,
		until, pq.StringArray(ids)).Error
}

func (r *Repository) FailSync(ctx context.Context, id, code string, next time.Time, final bool) error {
	return r.db.WithContext(ctx).Exec(`UPDATE langfuse_sync_records SET attempts = attempts + 1, error_code = ?, next_attempt_at = ?,
    state = CASE WHEN ? THEN 'failed' ELSE state END WHERE execution_id = ? AND state = 'waiting'`, code, next, final, id).Error
}

func (r *Repository) HoldSync(ctx context.Context, orgID uint, code string, until time.Time) error {
	return r.db.WithContext(ctx).Exec(`UPDATE org_langfuse_syncs SET error_code = ?, failures = failures + 1, retry_at = ? WHERE organization_id = ?`, code, until, orgID).Error
}

func (r *Repository) RetrySync(ctx context.Context, orgID uint) (int64, error) {
	var n int64
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Exec(`UPDATE langfuse_sync_records SET state = 'waiting', attempts = 0, error_code = '', next_attempt_at = now()
 WHERE organization_id = ? AND state = 'failed'`, orgID)
		if n = res.RowsAffected; res.Error != nil {
			return res.Error
		}
		return tx.Exec(`UPDATE org_langfuse_syncs SET error_code = '', failures = 0, retry_at = NULL WHERE organization_id = ?`, orgID).Error
	})
	return n, err
}
