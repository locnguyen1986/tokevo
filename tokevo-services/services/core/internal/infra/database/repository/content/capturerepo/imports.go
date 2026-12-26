package capturerepo

import (
	"context"
	"time"

	"github.com/lib/pq"

	"tokevo/core/internal/domain/content/capture"
)

var _ capture.ImportRepository = (*Repository)(nil)

type importRow struct {
	ID                string
	OrganizationID    uint
	Source            string
	BaseURL           string `gorm:"column:base_url"`
	RangeFrom         time.Time
	RangeTo           time.Time
	ReadFrom          time.Time
	State             string
	Imported          int
	AlreadyStored     int
	ContentTooLarge   int
	SkippedRetention  int
	SkippedUnreadable int
	LimitReached      bool
	ErrorCode         string
	CreatedBy         *uint
	CreatedByEmail    string
	CreatedAt         time.Time
	WaitingUntil      *time.Time
	FinishedAt        *time.Time
}

func (r importRow) domain() capture.Import {
	return capture.Import{ID: r.ID, OrganizationID: r.OrganizationID, Source: r.Source, BaseURL: r.BaseURL, From: r.RangeFrom,
		To: r.RangeTo, ReadFrom: r.ReadFrom, State: r.State, ErrorCode: r.ErrorCode, CreatedBy: r.CreatedBy,
		CreatedByEmail: r.CreatedByEmail, CreatedAt: r.CreatedAt, WaitingUntil: r.WaitingUntil, FinishedAt: r.FinishedAt,
		ImportCounts: capture.ImportCounts{Imported: r.Imported, AlreadyStored: r.AlreadyStored, ContentTooLarge: r.ContentTooLarge,
			SkippedRetention: r.SkippedRetention, SkippedUnreadable: r.SkippedUnreadable, LimitReached: r.LimitReached}}
}

const importSelect = `SELECT i.*, COALESCE(u.email, '') AS created_by_email
  FROM capture_imports i LEFT JOIN users u ON u.id = i.created_by`

func (r *Repository) CreateImport(ctx context.Context, i capture.Import) (bool, error) {
	res := r.db.WithContext(ctx).Exec(`INSERT INTO capture_imports (id, organization_id, source, base_url, range_from, range_to, read_from, created_by, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (organization_id) WHERE state = 'running' DO NOTHING`,
		i.ID, i.OrganizationID, i.Source, i.BaseURL, i.From, i.To, i.ReadFrom, i.CreatedBy, i.CreatedAt)
	return res.RowsAffected == 1, res.Error
}

func (r *Repository) Imports(ctx context.Context, orgID uint, limit int) ([]capture.Import, error) {
	return r.imports(ctx, importSelect+` WHERE i.organization_id = ? ORDER BY i.created_at DESC, i.id LIMIT ?`, orgID, limit)
}

func (r *Repository) Import(ctx context.Context, orgID uint, id string) (capture.Import, error) {
	rows, err := r.imports(ctx, importSelect+` WHERE i.organization_id = ? AND i.id = ?`, orgID, id)
	if err != nil {
		return capture.Import{}, err
	}
	if len(rows) == 0 {
		return capture.Import{}, capture.ErrNotFound
	}
	return rows[0], nil
}

func (r *Repository) imports(ctx context.Context, query string, args ...any) ([]capture.Import, error) {
	var rows []importRow
	if err := r.db.WithContext(ctx).Raw(query, args...).Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]capture.Import, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.domain())
	}
	return out, nil
}

func (r *Repository) InterruptStaleImports(ctx context.Context, orgID uint, silentFor time.Duration) error {
	return r.db.WithContext(ctx).Exec(`UPDATE capture_imports SET state = 'interrupted', error_code = 'interrupted', waiting_until = NULL, finished_at = now()
 WHERE organization_id = ? AND state = 'running' AND heartbeat_at < now() - (? * interval '1 second')`, orgID, silentFor.Seconds()).Error
}

func (r *Repository) TouchImport(ctx context.Context, id string) (bool, error) {
	res := r.db.WithContext(ctx).Exec(`UPDATE capture_imports SET heartbeat_at = now() WHERE id = ? AND state = 'running'`, id)
	return res.RowsAffected == 1, res.Error
}

func (r *Repository) SaveImportProgress(ctx context.Context, id string, c capture.ImportCounts, waitingUntil *time.Time) error {
	return r.db.WithContext(ctx).Exec(`UPDATE capture_imports SET imported = ?, already_stored = ?, content_too_large = ?,
    skipped_retention = ?, skipped_unreadable = ?, limit_reached = ?, waiting_until = CASE WHEN state = 'running' THEN ?::timestamptz END
 WHERE id = ?`, c.Imported, c.AlreadyStored, c.ContentTooLarge, c.SkippedRetention, c.SkippedUnreadable, c.LimitReached, waitingUntil, id).Error
}

func (r *Repository) FinishImport(ctx context.Context, id, state, errorCode string) (bool, error) {
	res := r.db.WithContext(ctx).Exec(`UPDATE capture_imports SET state = ?, error_code = ?, waiting_until = NULL, finished_at = now()
 WHERE id = ? AND state = 'running'`, state, errorCode, id)
	return res.RowsAffected == 1, res.Error
}

func (r *Repository) StoredExecutions(ctx context.Context, orgID uint, ids []string) (map[string]bool, error) {
	out := map[string]bool{}
	if len(ids) == 0 {
		return out, nil
	}
	var found []string
	list := pq.StringArray(ids)
	err := r.db.WithContext(ctx).Raw(`SELECT execution_id FROM capture_records WHERE organization_id = ? AND execution_id = ANY(?)
UNION SELECT execution_id FROM capture_outbox WHERE organization_id = ? AND execution_id = ANY(?)`, orgID, list, orgID, list).Scan(&found).Error
	for _, id := range found {
		out[id] = true
	}
	return out, err
}

func (r *Repository) StagedCount(ctx context.Context, orgID uint) (int64, error) {
	var n int64
	err := r.db.WithContext(ctx).Raw(`SELECT count(*) FROM capture_outbox WHERE organization_id = ? AND dead_lettered_at IS NULL`, orgID).Scan(&n).Error
	return n, err
}
