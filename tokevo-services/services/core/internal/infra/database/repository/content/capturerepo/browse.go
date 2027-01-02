package capturerepo

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/lib/pq"
	"gorm.io/gorm"

	"tokevo/core/internal/domain/content/capture"
)

var (
	_ capture.BrowseRepository = (*Repository)(nil)
	_ capture.AnnotationSource = (*Repository)(nil)
	_ capture.MemberChecker    = (*Repository)(nil)
)

const rowSelect = `
SELECT cr.execution_id, cr.created_at, COALESCE(cr.user_id, '') AS user_id, COALESCE(u.email, '') AS user_email,
       COALESCE(u.name, '') AS user_name, cr.team_id, COALESCE(cr.model_requested, '') AS model_requested,
       COALESCE(cr.model_upstream, '') AS model_upstream, COALESCE(cr.provider, '') AS provider,
       COALESCE(cr.client_name, '') AS client_name, COALESCE(cr.tags, '{}') AS tags, COALESCE(cr.status, 0) AS status,
       COALESCE(cr.upstream_status, 0) AS upstream_status, COALESCE(cr.error_class, '') AS error_class,
       COALESCE(cr.finish_reason, '') AS finish_reason, cr.stream, cr.partial, cr.truncated, cr.content_omitted,
       cr.prompt_tokens, cr.completion_tokens, cr.cache_read_tokens, cr.cache_creation_tokens,
       COALESCE(cr.duration_ms, 0) AS duration_ms, COALESCE(cr.ttft_ms, 0) AS ttft_ms,
       tu.estimated_cost_usd::text AS cost_usd, cr.session_key, COALESCE(cr.client_session_id, '') AS client_session_id,
       COALESCE(cr.launch_id, '') AS launch_id, left(COALESCE(cr.preview_text, ''), 300) AS preview, cr.capture_mode,
       cr.storage_provider, cr.bucket, cr.object_key, cr.redactions, cr.dialect, cr.source
  FROM capture_records cr
  LEFT JOIN users u ON u.id::text = cr.user_id
  LEFT JOIN LATERAL (
      SELECT t.estimated_cost_usd FROM token_usage t
       WHERE cr.execution_id ~ '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'
         AND t.execution_id = cr.execution_id::uuid
       LIMIT 1) tu ON true`

type dbRow struct {
	ExecutionID         string
	CreatedAt           time.Time
	UserID              string
	UserEmail           string
	UserName            string
	TeamID              *int64
	ModelRequested      string
	ModelUpstream       string
	Provider            string
	ClientName          string
	Tags                pq.StringArray `gorm:"type:text[]"`
	Status              int
	UpstreamStatus      int
	ErrorClass          string
	FinishReason        string
	Stream              bool
	Partial             bool
	Truncated           bool
	ContentOmitted      bool
	PromptTokens        int
	CompletionTokens    int
	CacheReadTokens     int
	CacheCreationTokens int
	DurationMS          int `gorm:"column:duration_ms"`
	TTFTMS              int `gorm:"column:ttft_ms"`
	CostUSD             *string
	SessionKey          string
	ClientSessionID     string
	LaunchID            string
	Preview             string
	CaptureMode         string
	StorageProvider     string
	Bucket              string
	ObjectKey           string
	Redactions          int
	Dialect             string
	Source              string
}

func (r dbRow) domain() capture.Row {
	tags := []string(r.Tags)
	if tags == nil {
		tags = []string{}
	}
	return capture.Row{ExecutionID: r.ExecutionID, CreatedAt: r.CreatedAt, UserID: r.UserID, UserEmail: r.UserEmail,
		UserName: r.UserName, TeamID: r.TeamID, ModelRequested: r.ModelRequested, ModelUpstream: r.ModelUpstream,
		Provider: r.Provider, ClientName: r.ClientName, Tags: tags, Status: r.Status, UpstreamStatus: r.UpstreamStatus,
		ErrorClass: r.ErrorClass, FinishReason: r.FinishReason, Stream: r.Stream, Partial: r.Partial, Truncated: r.Truncated,
		ContentOmitted: r.ContentOmitted, PromptTokens: r.PromptTokens, CompletionTokens: r.CompletionTokens,
		CacheReadTokens: r.CacheReadTokens, CacheCreationTokens: r.CacheCreationTokens, DurationMS: r.DurationMS,
		TTFTMS: r.TTFTMS, CostUSD: r.CostUSD, SessionKey: r.SessionKey, ClientSessionID: r.ClientSessionID,
		LaunchID: r.LaunchID, Preview: r.Preview, CaptureMode: r.CaptureMode, StorageProvider: r.StorageProvider,
		Bucket: r.Bucket, ObjectKey: r.ObjectKey, Redactions: r.Redactions, Dialect: r.Dialect, Source: r.Source}
}

func where(orgID uint, f capture.Filter) (string, []any) {
	parts := []string{"cr.organization_id = ?", "cr.created_at >= ?", "cr.created_at < ?"}
	args := []any{orgID, f.From, f.To}
	if len(f.Tags) > 0 {
		parts = append(parts, "cr.tags @> ?::text[]")
		args = append(args, pq.StringArray(f.Tags))
	}
	if f.UserID != "" {
		parts = append(parts, "cr.user_id = ?")
		args = append(args, f.UserID)
	}
	if f.Model != "" {
		parts = append(parts, "(cr.model_requested = ? OR cr.model_upstream = ?)")
		args = append(args, f.Model, f.Model)
	}
	if f.Client != "" {
		parts = append(parts, "cr.client_name = ?")
		args = append(args, f.Client)
	}
	if f.Session != "" {
		parts = append(parts, "cr.session_key = ?")
		args = append(args, f.Session)
	}
	switch f.Status {
	case "ok":
		parts = append(parts, "NOT "+failedPredicate)
	case "error":
		parts = append(parts, failedPredicate)
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		parts = append(parts, "cr.preview @@ "+tsQuery)
		args = append(args, q)
	}
	return strings.Join(parts, " AND "), args
}

const failedPredicate = "(cr.status NOT BETWEEN 200 AND 299 OR cr.partial OR cr.error_class IS NOT NULL)"

const tsQuery = `to_tsquery('simple', (SELECT string_agg(quote_literal(w) || ':*', ' & ')
    FROM regexp_split_to_table(lower(regexp_replace(?, '[^[:alnum:][:space:]]+', ' ', 'g')), '\s+') AS w WHERE w <> ''))`

func encodeCursor(t time.Time, id string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(t.UTC().Format(time.RFC3339Nano) + "|" + id))
}

func decodeCursor(c string) (time.Time, string, bool) {
	b, err := base64.RawURLEncoding.DecodeString(c)
	if err != nil {
		return time.Time{}, "", false
	}
	ts, id, ok := strings.Cut(string(b), "|")
	if !ok {
		return time.Time{}, "", false
	}
	t, err := time.Parse(time.RFC3339Nano, ts)
	return t, id, err == nil
}

func (r *Repository) List(ctx context.Context, orgID uint, f capture.Filter) ([]capture.Row, string, error) {
	clause, args := where(orgID, f)
	if t, id, ok := decodeCursor(f.Cursor); ok {
		clause += " AND (cr.created_at, cr.execution_id) < (?, ?)"
		args = append(args, t, id)
	}
	args = append(args, f.Limit+1)
	var rows []dbRow
	if err := r.db.WithContext(ctx).Raw(rowSelect+" WHERE "+clause+" ORDER BY cr.created_at DESC, cr.execution_id DESC LIMIT ?", args...).
		Scan(&rows).Error; err != nil {
		return nil, "", err
	}
	next := ""
	if len(rows) > f.Limit {
		rows = rows[:f.Limit]
		last := rows[len(rows)-1]
		next = encodeCursor(last.CreatedAt, last.ExecutionID)
	}
	out := make([]capture.Row, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.domain())
	}
	return out, next, nil
}

func (r *Repository) Summarize(ctx context.Context, orgID uint, f capture.Filter) (capture.Summary, error) {
	clause, args := where(orgID, f)
	var s struct {
		Records          int64
		Sessions         int64
		PromptTokens     int64
		CompletionTokens int64
		CostUSD          string
		Failed           int64
	}
	err := r.db.WithContext(ctx).Raw(`
SELECT count(*) AS records, count(DISTINCT cr.session_key) AS sessions,
       COALESCE(sum(cr.prompt_tokens), 0) AS prompt_tokens, COALESCE(sum(cr.completion_tokens), 0) AS completion_tokens,
       COALESCE(sum(t.estimated_cost_usd), 0)::text AS cost_usd,
       count(*) FILTER (WHERE `+failedPredicate+`) AS failed
  FROM capture_records cr
  LEFT JOIN LATERAL (SELECT estimated_cost_usd FROM token_usage tt
       WHERE cr.execution_id ~ '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'
         AND tt.execution_id = cr.execution_id::uuid LIMIT 1) t ON true
 WHERE `+clause, args...).Scan(&s).Error
	return capture.Summary{Records: s.Records, Sessions: s.Sessions, PromptTokens: s.PromptTokens,
		CompletionTokens: s.CompletionTokens, CostUSD: s.CostUSD, Failed: s.Failed}, err
}

func (r *Repository) Record(ctx context.Context, orgID uint, executionID string) (capture.Row, error) {
	var rows []dbRow
	if err := r.db.WithContext(ctx).Raw(rowSelect+" WHERE cr.organization_id = ? AND cr.execution_id = ?", orgID, executionID).
		Scan(&rows).Error; err != nil {
		return capture.Row{}, err
	}
	if len(rows) == 0 {
		return capture.Row{}, capture.ErrNotFound
	}
	return rows[0].domain(), nil
}

func (r *Repository) UserSessionRecords(ctx context.Context, orgID uint, key, userID string, limit int) ([]capture.Row, error) {
	var rows []dbRow
	if err := r.db.WithContext(ctx).Raw(rowSelect+" WHERE cr.organization_id = ? AND cr.session_key = ? AND cr.user_id = ? ORDER BY cr.created_at ASC, cr.execution_id LIMIT ?",
		orgID, key, userID, limit).Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]capture.Row, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.domain())
	}
	return out, nil
}

func (r *Repository) SessionRecords(ctx context.Context, orgID uint, key string, limit int) ([]capture.Row, error) {
	var rows []dbRow
	if err := r.db.WithContext(ctx).Raw(rowSelect+" WHERE cr.organization_id = ? AND cr.session_key = ? ORDER BY cr.created_at ASC, cr.execution_id LIMIT ?",
		orgID, key, limit).Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]capture.Row, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.domain())
	}
	return out, nil
}

func (r *Repository) ExportRecords(ctx context.Context, orgID uint, key string, req capture.ExportRequest, limit int) ([]capture.Row, error) {
	where, scoped := scopeSQL(req.Scope(), recordColumns)
	args := append([]any{orgID, key}, scoped...)
	if req.SubjectUserID != "" {
		where += " AND cr.user_id = ?"
		args = append(args, req.SubjectUserID)
	}
	var rows []dbRow
	if err := r.db.WithContext(ctx).Raw(rowSelect+" WHERE cr.organization_id = ? AND cr.session_key = ? AND "+where+" ORDER BY cr.created_at ASC, cr.execution_id LIMIT ?",
		append(args, limit)...).Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]capture.Row, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.domain())
	}
	return out, nil
}

const sessionSelect = `
SELECT s.organization_id, s.session_key, COALESCE(s.user_id, '') AS user_id, COALESCE(u.email, '') AS user_email,
       COALESCE(u.name, '') AS user_name, COALESCE(s.client_name, '') AS client_name, s.tags, s.labels, s.resolved,
       s.reward::float8 AS reward, s.label_source, s.note, s.label_time, s.record_count, s.first_at, s.last_at,
       s.prompt_tokens, s.completion_tokens, s.models, COALESCE(s.title, '') AS title, s.source, s.storage_provider,
       COALESCE(s.manifest_key, '') AS manifest_key,
       (SELECT sum(t.estimated_cost_usd)::text FROM capture_records cr
          JOIN token_usage t ON cr.execution_id ~ '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'
                            AND t.execution_id = cr.execution_id::uuid
         WHERE cr.organization_id = s.organization_id AND cr.session_key = s.session_key) AS cost_usd
  FROM capture_sessions s
  LEFT JOIN users u ON u.id::text = s.user_id`

type sessionDB struct {
	OrganizationID   uint
	SessionKey       string
	UserID           string
	UserEmail        string
	UserName         string
	ClientName       string
	Tags             pq.StringArray `gorm:"type:text[]"`
	Labels           pq.StringArray `gorm:"type:text[]"`
	Resolved         *bool
	Reward           *float64
	LabelSource      *string
	Note             *string
	LabelTime        *time.Time
	RecordCount      int
	FirstAt          time.Time
	LastAt           time.Time
	PromptTokens     int64
	CompletionTokens int64
	Models           pq.StringArray `gorm:"type:text[]"`
	Title            string
	Source           string
	StorageProvider  string
	ManifestKey      string
	CostUSD          *string
}

func (s sessionDB) domain() capture.SessionRow {
	nn := func(a pq.StringArray) []string {
		if a == nil {
			return []string{}
		}
		return []string(a)
	}
	return capture.SessionRow{SessionKey: s.SessionKey, UserID: s.UserID, UserEmail: s.UserEmail, UserName: s.UserName,
		ClientName: s.ClientName, Tags: nn(s.Tags), Labels: nn(s.Labels), Resolved: s.Resolved, Reward: s.Reward,
		LabelSource: s.LabelSource, Note: s.Note, LabelTime: s.LabelTime, RecordCount: s.RecordCount, FirstAt: s.FirstAt,
		LastAt: s.LastAt, PromptTokens: s.PromptTokens, CompletionTokens: s.CompletionTokens, CostUSD: s.CostUSD,
		Models: nn(s.Models), Title: s.Title, Source: s.Source, StorageProvider: s.StorageProvider, ManifestKey: s.ManifestKey}
}

func (r *Repository) Sessions(ctx context.Context, orgID uint, f capture.Filter) ([]capture.SessionRow, string, error) {
	parts := []string{"s.organization_id = ?", "s.last_at >= ?", "s.first_at < ?"}
	args := []any{orgID, f.From, f.To}
	if len(f.Tags) > 0 {
		parts = append(parts, "s.tags @> ?::text[]")
		args = append(args, pq.StringArray(f.Tags))
	}
	if f.UserID != "" {
		parts = append(parts, "s.user_id = ?")
		args = append(args, f.UserID)
	}
	if f.Client != "" {
		parts = append(parts, "s.client_name = ?")
		args = append(args, f.Client)
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		parts = append(parts, "(s.title ILIKE ? OR ? = ANY(s.labels))")
		args = append(args, "%"+q+"%", strings.ToLower(q))
	}
	if t, id, ok := decodeCursor(f.Cursor); ok {
		parts = append(parts, "(s.last_at, s.session_key) < (?, ?)")
		args = append(args, t, id)
	}
	args = append(args, f.Limit+1)
	var rows []sessionDB
	if err := r.db.WithContext(ctx).Raw(sessionSelect+" WHERE "+strings.Join(parts, " AND ")+" ORDER BY s.last_at DESC, s.session_key DESC LIMIT ?", args...).
		Scan(&rows).Error; err != nil {
		return nil, "", err
	}
	next := ""
	if len(rows) > f.Limit {
		rows = rows[:f.Limit]
		last := rows[len(rows)-1]
		next = encodeCursor(last.LastAt, last.SessionKey)
	}
	out := make([]capture.SessionRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.domain())
	}
	return out, next, nil
}

func (r *Repository) Session(ctx context.Context, orgID uint, key string) (capture.SessionRow, error) {
	var rows []sessionDB
	if err := r.db.WithContext(ctx).Raw(sessionSelect+" WHERE s.organization_id = ? AND s.session_key = ?", orgID, key).Scan(&rows).Error; err != nil {
		return capture.SessionRow{}, err
	}
	if len(rows) == 0 {
		return capture.SessionRow{}, capture.ErrNotFound
	}
	return rows[0].domain(), nil
}

func (r *Repository) SessionTelemetry(ctx context.Context, orgID uint, key string) (*capture.Telemetry, error) {
	var rows []struct {
		Prompts       int
		ToolDecisions int
		ToolResults   int
		APIErrors     int `gorm:"column:api_errors"`
		PullRequests  int
		LinesAdded    int
		LinesRemoved  int
		Commits       int
		ActiveSeconds float64
		Repository    string
	}
	err := r.db.WithContext(ctx).Raw(`SELECT sum(prompts)::int AS prompts, sum(tool_decisions)::int AS tool_decisions,
       sum(tool_results)::int AS tool_results, sum(api_errors)::int AS api_errors, sum(pull_requests)::int AS pull_requests,
       sum(lines_added)::int AS lines_added, sum(lines_removed)::int AS lines_removed, sum(commits)::int AS commits,
       sum(active_seconds) AS active_seconds, max(repository) AS repository
  FROM client_sessions WHERE organization_id = ? AND (session_id = ? OR launch_id = ?)
 HAVING count(*) > 0`, orgID, key, key).Scan(&rows).Error
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	t := rows[0]
	return &capture.Telemetry{Prompts: t.Prompts, ToolDecisions: t.ToolDecisions, ToolResults: t.ToolResults, APIErrors: t.APIErrors,
		PullRequests: t.PullRequests, LinesAdded: t.LinesAdded, LinesRemoved: t.LinesRemoved, Commits: t.Commits,
		ActiveMinutes: int(t.ActiveSeconds / 60), Repository: t.Repository}, nil
}

func (r *Repository) SessionAnnotation(ctx context.Context, orgID uint, key string) (*capture.Annotation, error) {
	var rows []struct {
		Summary string
		Themes  pq.StringArray `gorm:"type:text[]"`
		Model   string
	}
	err := r.db.WithContext(ctx).Raw(`SELECT s.summary, s.themes, s.model FROM client_session_summaries s
  JOIN client_sessions c ON c.id = s.session_row_id
 WHERE c.organization_id = ? AND (c.session_id = ? OR c.launch_id = ?) AND s.summary <> ''
 ORDER BY s.generated_at DESC LIMIT 1`, orgID, key, key).Scan(&rows).Error
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return &capture.Annotation{Summary: rows[0].Summary, Themes: []string(rows[0].Themes), Model: rows[0].Model}, nil
}

func (r *Repository) SetLabels(ctx context.Context, orgID uint, key string, l capture.Labels, by *uint) error {
	return r.db.WithContext(ctx).Exec(`UPDATE capture_sessions SET labels = ?, resolved = ?, reward = ?, label_source = ?, note = ?,
    label_time = now(), labelled_by = ?, updated_at = now() WHERE organization_id = ? AND session_key = ?`,
		pq.StringArray(l.Labels), l.Resolved, l.Reward, l.LabelSource, l.Note, by, orgID, key).Error
}

func (r *Repository) FoldSessions(ctx context.Context, since time.Time) (int64, error) {
	res := r.db.WithContext(ctx).Exec(foldSessionsSQL(`SELECT DISTINCT organization_id, session_key FROM capture_records WHERE uploaded_at >= ?`), since)
	return res.RowsAffected, res.Error
}

func foldSessionsSQL(touched string) string {
	return "WITH touched AS (" + touched + `
), agg AS (
    SELECT cr.organization_id, cr.session_key,
           (array_agg(cr.user_id ORDER BY cr.created_at))[1] AS user_id,
           (array_agg(cr.client_name ORDER BY cr.created_at))[1] AS client_name,
           COALESCE((SELECT array_agg(DISTINCT t ORDER BY t) FROM capture_records c2, unnest(c2.tags) t
                      WHERE c2.organization_id = cr.organization_id AND c2.session_key = cr.session_key), '{}') AS tags,
           COALESCE(array_agg(DISTINCT cr.model_requested) FILTER (WHERE cr.model_requested IS NOT NULL), '{}') AS models,
           left(split_part((array_agg(cr.preview_text ORDER BY cr.created_at) FILTER (WHERE cr.preview_text IS NOT NULL))[1], E'\n', 1), 200) AS title,
           count(*) AS record_count, sum(cr.prompt_tokens) AS prompt_tokens, sum(cr.completion_tokens) AS completion_tokens,
           min(cr.created_at) AS first_at, max(cr.created_at) AS last_at,
           (array_agg(cr.storage_provider ORDER BY cr.created_at DESC))[1] AS storage_provider,
           (array_agg(cr.source ORDER BY cr.created_at))[1] AS source
      FROM capture_records cr JOIN touched t USING (organization_id, session_key)
     GROUP BY cr.organization_id, cr.session_key)
INSERT INTO capture_sessions (organization_id, session_key, user_id, client_name, tags, models, title, record_count,
    prompt_tokens, completion_tokens, first_at, last_at, storage_provider, source, updated_at)
SELECT organization_id, session_key, user_id, client_name, tags, models, title, record_count, prompt_tokens,
       completion_tokens, first_at, last_at, storage_provider, source, now() FROM agg
ON CONFLICT (organization_id, session_key) DO UPDATE SET user_id = EXCLUDED.user_id, client_name = EXCLUDED.client_name,
    tags = EXCLUDED.tags, models = EXCLUDED.models, title = EXCLUDED.title, record_count = EXCLUDED.record_count,
    prompt_tokens = EXCLUDED.prompt_tokens, completion_tokens = EXCLUDED.completion_tokens, first_at = EXCLUDED.first_at,
    last_at = EXCLUDED.last_at, storage_provider = EXCLUDED.storage_provider, source = EXCLUDED.source,
    updated_at = CASE WHEN capture_sessions.record_count IS DISTINCT FROM EXCLUDED.record_count THEN now() ELSE capture_sessions.updated_at END`
}

func (r *Repository) DueManifests(ctx context.Context, limit int) ([]capture.SessionRow, []uint, error) {
	var rows []sessionDB
	if err := r.db.WithContext(ctx).Raw(sessionSelect+" WHERE s.manifest_at IS NULL OR s.manifest_at < s.updated_at ORDER BY s.updated_at LIMIT ?", limit).
		Scan(&rows).Error; err != nil {
		return nil, nil, err
	}
	out := make([]capture.SessionRow, 0, len(rows))
	orgs := make([]uint, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.domain())
		orgs = append(orgs, row.OrganizationID)
	}
	return out, orgs, nil
}

func (r *Repository) MarkManifest(ctx context.Context, orgID uint, key, manifestKey string) error {
	res := r.db.WithContext(ctx).Exec(`UPDATE capture_sessions SET manifest_key = ?, manifest_at = now() WHERE organization_id = ? AND session_key = ?`,
		manifestKey, orgID, key)
	if res.Error == nil && res.RowsAffected == 0 {
		return capture.ErrNotFound
	}
	return res.Error
}

type exportDB struct {
	ID              string
	OrganizationID  uint
	Format          string
	Request         []byte
	State           string
	StorageProvider string
	ObjectPrefix    *string
	Files           []byte
	Sessions        int
	Steps           int
	Skipped         int
	Bytes           int64
	Error           *string
	CreatedBy       *uint
	CreatedByEmail  string
	Scope           string
	SubjectUserID   *string
	CreatedAt       time.Time
	StartedAt       *time.Time
	FinishedAt      *time.Time
	LeaseUntil      *time.Time
}

func (e exportDB) domain() capture.Export {
	out := capture.Export{ID: e.ID, OrganizationID: e.OrganizationID, Format: e.Format, State: e.State,
		StorageProvider: e.StorageProvider, Sessions: e.Sessions, Steps: e.Steps, Skipped: e.Skipped, Bytes: e.Bytes, Error: e.Error,
		CreatedBy: e.CreatedBy, CreatedAt: e.CreatedAt, StartedAt: e.StartedAt, FinishedAt: e.FinishedAt, LeaseUntil: e.LeaseUntil,
		Files: []capture.ExportFile{}}
	if e.ObjectPrefix != nil {
		out.ObjectPrefix = *e.ObjectPrefix
	}
	_ = json.Unmarshal(e.Request, &out.Request)
	_ = json.Unmarshal(e.Files, &out.Files)
	out.CreatedByEmail, out.Scope = e.CreatedByEmail, e.Scope
	if out.Scope == "" {
		out.Scope = capture.ExportScopeOrg
	}
	if e.SubjectUserID != nil {
		out.SubjectUserID = *e.SubjectUserID
		out.Request.SubjectUserID = *e.SubjectUserID
		out.Request.UserIDs = []string{}
	}
	return out
}

const selfExportGuardUserID = "member-self-export"

const exportSelect = `SELECT e.*, COALESCE(u.email, '') AS created_by_email
  FROM capture_exports e LEFT JOIN users u ON u.id = e.created_by`

func (r *Repository) CreateExport(ctx context.Context, e capture.Export) error {
	req, err := json.Marshal(e.Request) //nolint:gosec // G117: session_keys are capture session identifiers, not credentials
	if err != nil {
		return err
	}
	if e.SubjectUserID != "" {
		return errors.New("capture: a self export must be queued by CreateSelfExport")
	}
	return r.db.WithContext(ctx).Exec(`INSERT INTO capture_exports (id, organization_id, format, request, storage_provider, created_by)
VALUES (?, ?, ?, ?::jsonb, ?, ?)`, e.ID, e.OrganizationID, e.Format, string(req), e.StorageProvider, e.CreatedBy).Error
}

func (r *Repository) CreateSelfExport(ctx context.Context, e capture.Export) (bool, error) {
	if e.SubjectUserID == "" {
		return false, errors.New("capture: a self export needs a subject")
	}
	stored := e.Request
	stored.UserIDs = []string{selfExportGuardUserID}
	req, err := json.Marshal(stored) //nolint:gosec // G117: session_keys are capture session identifiers, not credentials
	if err != nil {
		return false, err
	}
	queued := false
	err = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`SELECT pg_advisory_xact_lock(hashtextextended(?, 0))`,
			fmt.Sprintf("capture-self-export:%d:%s", e.OrganizationID, e.SubjectUserID)).Error; err != nil {
			return err
		}
		var active int64
		if err := tx.Raw(`SELECT count(*) FROM capture_exports WHERE organization_id = ? AND scope = 'self'
   AND subject_user_id = ? AND state IN ('queued', 'running')`, e.OrganizationID, e.SubjectUserID).Scan(&active).Error; err != nil {
			return err
		}
		if active >= capture.MaxActiveSelfExports {
			return nil
		}
		if err := tx.Exec(`INSERT INTO capture_exports (id, organization_id, format, request, storage_provider, created_by,
    scope, subject_user_id)
VALUES (?, ?, ?, ?::jsonb, ?, ?, 'self', ?)`, e.ID, e.OrganizationID, e.Format, string(req), e.StorageProvider, e.CreatedBy,
			e.SubjectUserID).Error; err != nil {
			return err
		}
		queued = true
		return nil
	})
	return queued, err
}

func (r *Repository) SelfExports(ctx context.Context, orgID uint, userID string, limit int) ([]capture.Export, error) {
	var rows []exportDB
	if err := r.db.WithContext(ctx).Raw(exportSelect+` WHERE e.organization_id = ? AND e.scope = 'self' AND e.subject_user_id = ?
 ORDER BY e.created_at DESC LIMIT ?`, orgID, userID, limit).Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]capture.Export, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.domain())
	}
	return out, nil
}

func (r *Repository) SelfCounts(ctx context.Context, orgID uint, userID string, from, to time.Time) (capture.SelfCounts, error) {
	var c capture.SelfCounts
	if err := r.db.WithContext(ctx).Raw(`SELECT count(*) AS records, count(*) FILTER (WHERE NOT content_omitted) AS content_records,
       count(DISTINCT session_key) AS sessions
  FROM capture_records WHERE organization_id = ? AND user_id = ? AND created_at >= ? AND created_at < ?`,
		orgID, userID, from, to).Scan(&c).Error; err != nil {
		return c, err
	}
	if err := r.db.WithContext(ctx).Raw(`SELECT count(*) FROM capture_exports WHERE organization_id = ? AND scope = 'self'
   AND subject_user_id = ? AND state IN ('queued', 'running')`, orgID, userID).Scan(&c.ActiveExports).Error; err != nil {
		return c, err
	}
	return c, nil
}

func (r *Repository) ForeignSessionKeys(ctx context.Context, orgID uint, userID string, keys []string) ([]string, error) {
	out := []string{}
	if len(keys) == 0 {
		return out, nil
	}
	if err := r.db.WithContext(ctx).Raw(`SELECT k FROM unnest(?::text[]) AS k WHERE NOT EXISTS (
  SELECT 1 FROM capture_records cr WHERE cr.organization_id = ? AND cr.session_key = k AND cr.user_id = ?) ORDER BY k`,
		pq.StringArray(keys), orgID, userID).Scan(&out).Error; err != nil {
		return nil, err
	}
	return out, nil
}

func (r *Repository) SharedSessionKeys(ctx context.Context, orgID uint, userID string, keys []string) ([]string, error) {
	out := []string{}
	if len(keys) == 0 {
		return out, nil
	}
	if err := r.db.WithContext(ctx).Raw(`SELECT k FROM unnest(?::text[]) AS k WHERE EXISTS (
  SELECT 1 FROM capture_records co WHERE co.organization_id = ? AND co.session_key = k AND co.user_id IS DISTINCT FROM ?) ORDER BY k`,
		pq.StringArray(keys), orgID, userID).Scan(&out).Error; err != nil {
		return nil, err
	}
	return out, nil
}

func (r *Repository) Exports(ctx context.Context, orgID uint, limit int) ([]capture.Export, error) {
	var rows []exportDB
	if err := r.db.WithContext(ctx).Raw(exportSelect+` WHERE e.organization_id = ? ORDER BY e.created_at DESC LIMIT ?`, orgID, limit).
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]capture.Export, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.domain())
	}
	return out, nil
}

func (r *Repository) Export(ctx context.Context, orgID uint, id string) (capture.Export, error) {
	var rows []exportDB
	if err := r.db.WithContext(ctx).Raw(exportSelect+` WHERE e.organization_id = ? AND e.id = ?`, orgID, id).Scan(&rows).Error; err != nil {
		return capture.Export{}, err
	}
	if len(rows) == 0 {
		return capture.Export{}, capture.ErrNotFound
	}
	return rows[0].domain(), nil
}

const claimableExport = `(e.state = 'queued' OR (e.state = 'running' AND e.lease_until < now()))`

const liveOrgExport = `EXISTS (SELECT 1 FROM capture_exports o WHERE o.organization_id = e.organization_id
                  AND o.state = 'running' AND o.lease_until >= now() AND o.id <> e.id)`

const exportClaimCandidates = 16

func (r *Repository) ClaimExport(ctx context.Context, lease time.Duration) (*capture.Export, error) {
	var claimed *capture.Export
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var orgs []uint
		if err := tx.Raw(`SELECT e.organization_id FROM capture_exports e
 WHERE `+claimableExport+` AND NOT `+liveOrgExport+`
 GROUP BY e.organization_id ORDER BY min(e.created_at) LIMIT ?`, exportClaimCandidates).Scan(&orgs).Error; err != nil {
			return err
		}
		for _, org := range orgs {
			var locked bool
			if err := tx.Raw(`SELECT pg_try_advisory_xact_lock(hashtextextended(?, 0))`, fmt.Sprintf("capture-export:%d", org)).
				Scan(&locked).Error; err != nil {
				return err
			}
			if !locked {
				continue
			}
			var rows []exportDB
			if err := tx.Raw(`
WITH next AS (
    SELECT e.id FROM capture_exports e
     WHERE e.organization_id = ? AND `+claimableExport+` AND NOT `+liveOrgExport+`
     ORDER BY e.created_at LIMIT 1 FOR UPDATE SKIP LOCKED)
UPDATE capture_exports x SET state = 'running', started_at = COALESCE(x.started_at, now()),
       lease_until = now() + (? * interval '1 second')
  FROM next WHERE x.id = next.id
RETURNING x.*`, org, int(lease.Seconds())).Scan(&rows).Error; err != nil {
				return err
			}
			if len(rows) > 0 {
				e := rows[0].domain()
				claimed = &e
				return nil
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return claimed, nil
}

func (r *Repository) RenewExport(ctx context.Context, id string, held time.Time, lease time.Duration) (*time.Time, error) {
	var next []struct{ LeaseUntil time.Time }
	if err := r.db.WithContext(ctx).Raw(`UPDATE capture_exports SET lease_until = now() + (? * interval '1 second')
 WHERE id = ? AND state = 'running' AND lease_until = ? RETURNING lease_until`, int(lease.Seconds()), id, held).
		Scan(&next).Error; err != nil {
		return nil, err
	}
	if len(next) == 0 {
		return nil, nil
	}
	return &next[0].LeaseUntil, nil
}

func (r *Repository) FinishExport(ctx context.Context, e capture.Export) (bool, error) {
	if e.LeaseUntil == nil {
		return false, nil
	}
	files, _ := json.Marshal(e.Files)
	res := r.db.WithContext(ctx).Exec(`UPDATE capture_exports SET state = ?, object_prefix = ?, files = ?::jsonb, sessions = ?, steps = ?,
    skipped = ?, bytes = ?, error = ?, finished_at = ?, lease_until = NULL WHERE id = ? AND state = 'running' AND lease_until = ?`,
		e.State, e.ObjectPrefix, string(files), e.Sessions, e.Steps, e.Skipped, e.Bytes, e.Error, e.FinishedAt, e.ID, *e.LeaseUntil)
	return res.RowsAffected > 0, res.Error
}

func exportSessionsWhere(orgID uint, req capture.ExportRequest) (string, []any) {
	parts := []string{"s.organization_id = ?", "s.last_at >= ?", "s.first_at < ?"}
	args := []any{orgID, req.From, req.To}
	if len(req.Tags) > 0 && req.SubjectUserID == "" {
		parts = append(parts, "s.tags @> ?::text[]")
		args = append(args, pq.StringArray(req.Tags))
	}
	if req.SubjectUserID != "" && len(req.Tags) > 0 {
		parts = append(parts, `ARRAY(SELECT DISTINCT t FROM capture_records ct, unnest(ct.tags) AS t
   WHERE ct.organization_id = s.organization_id AND ct.session_key = s.session_key AND ct.user_id = ?) @> ?::text[]`)
		args = append(args, req.SubjectUserID, pq.StringArray(req.Tags))
	}
	if req.SubjectUserID != "" {
		parts = append(parts, `EXISTS (SELECT 1 FROM capture_records cr WHERE cr.organization_id = s.organization_id
   AND cr.session_key = s.session_key AND cr.user_id = ? AND cr.created_at >= ? AND cr.created_at < ?)`)
		args = append(args, req.SubjectUserID, req.From, req.To)
	} else if len(req.UserIDs) > 0 {
		parts = append(parts, "s.user_id = ANY(?::text[])")
		args = append(args, pq.StringArray(req.UserIDs))
	}
	if scope := req.Scope(); !scope.Empty() {
		where, scoped := scopeSQL(scope, recordColumns)
		parts = append(parts, `EXISTS (SELECT 1 FROM capture_records cr WHERE cr.organization_id = s.organization_id AND cr.session_key = s.session_key AND `+where+`)`)
		args = append(args, scoped...)
	}
	if len(req.SessionKeys) > 0 {
		parts = append(parts, "s.session_key = ANY(?::text[])")
		args = append(args, pq.StringArray(req.SessionKeys))
	}
	if req.Filters.ResolvedOnly {
		parts = append(parts, "s.resolved IS TRUE")
		if req.SubjectUserID != "" {
			parts = append(parts, "NOT EXISTS ("+othersRecords+")")
			args = append(args, req.SubjectUserID)
		}
	}
	return strings.Join(parts, " AND "), args
}

func (r *Repository) ExportSessions(ctx context.Context, orgID uint, req capture.ExportRequest, limit int) ([]capture.SessionRow, error) {
	clause, args := exportSessionsWhere(orgID, req)
	args = append(args, limit)
	var rows []sessionDB
	if err := r.db.WithContext(ctx).Raw(sessionSelect+" WHERE "+clause+" ORDER BY s.first_at LIMIT ?", args...).
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]capture.SessionRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.domain())
	}
	return out, nil
}

func (r *Repository) PreviewExport(ctx context.Context, orgID uint, req capture.ExportRequest) (capture.ExportPreview, error) {
	if req.SubjectUserID != "" {
		return r.previewSelfExport(ctx, orgID, req)
	}
	clause, args := exportSessionsWhere(orgID, req)
	if req.Filters.MaxTurns > 0 {
		clause += " AND s.record_count <= ?"
		args = append(args, req.Filters.MaxTurns)
	}
	var p struct {
		Sessions int
		Steps    int
		Labelled int
	}
	steps := "s.record_count"
	if scope := req.Scope(); !scope.Empty() {
		where, scoped := scopeSQL(scope, recordColumns)
		steps = "(SELECT count(*) FROM capture_records cr WHERE cr.organization_id = s.organization_id AND cr.session_key = s.session_key AND " + where + ")"
		args = append(scoped, args...)
	}
	if err := r.db.WithContext(ctx).Raw(`SELECT count(*) AS sessions, COALESCE(sum(`+steps+`), 0) AS steps,
       count(*) FILTER (WHERE cardinality(s.labels) > 0 OR s.resolved IS NOT NULL) AS labelled
  FROM capture_sessions s WHERE `+clause, args...).Scan(&p).Error; err != nil {
		return capture.ExportPreview{}, err
	}
	return capture.ExportPreview{Sessions: p.Sessions, Steps: p.Steps, Labelled: p.Labelled}, nil
}

func (r *Repository) Facets(ctx context.Context, orgID uint, from, to time.Time) (capture.Facets, error) {
	f := capture.Facets{Users: []capture.FacetUser{}, Models: []string{}, Clients: []string{}, Tags: []string{}}
	db := r.db.WithContext(ctx)
	var users []struct {
		ID    string
		Email string
		Name  string
	}
	if err := db.Raw(`SELECT DISTINCT cr.user_id AS id, COALESCE(u.email, '') AS email, COALESCE(u.name, '') AS name
  FROM capture_records cr LEFT JOIN users u ON u.id::text = cr.user_id
 WHERE cr.organization_id = ? AND cr.created_at >= ? AND cr.created_at < ? AND cr.user_id IS NOT NULL
 ORDER BY 2 LIMIT 500`, orgID, from, to).Scan(&users).Error; err != nil {
		return f, err
	}
	for _, u := range users {
		f.Users = append(f.Users, capture.FacetUser{ID: u.ID, Email: u.Email, Name: u.Name})
	}
	col := func(expr string, into *[]string) error {
		var vals []string
		if err := db.Raw(`SELECT DISTINCT v FROM (SELECT `+expr+` AS v FROM capture_records
  WHERE organization_id = ? AND created_at >= ? AND created_at < ?) x WHERE v IS NOT NULL AND v <> '' ORDER BY v LIMIT 500`,
			orgID, from, to).Scan(&vals).Error; err != nil {
			return err
		}
		*into = append(*into, vals...)
		return nil
	}
	if err := col("model_requested", &f.Models); err != nil {
		return f, err
	}
	if err := col("client_name", &f.Clients); err != nil {
		return f, err
	}
	return f, col("unnest(tags)", &f.Tags)
}

const othersRecords = `SELECT 1 FROM capture_records co WHERE co.organization_id = s.organization_id
   AND co.session_key = s.session_key AND co.user_id IS DISTINCT FROM ?`

func (r *Repository) previewSelfExport(ctx context.Context, orgID uint, req capture.ExportRequest) (capture.ExportPreview, error) {
	clause, args := exportSessionsWhere(orgID, req)
	where, scoped := scopeSQL(req.Scope(), recordColumns)
	own := `FROM capture_records cr WHERE cr.organization_id = s.organization_id AND cr.session_key = s.session_key AND cr.user_id = ? AND ` + where
	q := `SELECT count(*) FILTER (WHERE x.n > 0) AS sessions, COALESCE(sum(x.n), 0) AS steps,
       count(*) FILTER (WHERE x.n > 0 AND x.labelled) AS labelled, COALESCE(sum(x.omitted), 0) AS metadata_only
  FROM (SELECT ((cardinality(s.labels) > 0 OR s.resolved IS NOT NULL) AND NOT EXISTS (` + othersRecords + `)) AS labelled,
               (SELECT count(*) ` + own + ` AND NOT cr.content_omitted) AS n,
               (SELECT count(*) ` + own + ` AND cr.content_omitted) AS omitted
          FROM capture_sessions s WHERE ` + clause + `) x
 WHERE x.n + x.omitted > 0`
	all := []any{req.SubjectUserID}
	for range 2 {
		all = append(append(all, req.SubjectUserID), scoped...)
	}
	all = append(all, args...)
	if req.Filters.MaxTurns > 0 {
		q += " AND x.n <= ?"
		all = append(all, req.Filters.MaxTurns)
	}
	var p struct {
		Sessions     int
		Steps        int
		Labelled     int
		MetadataOnly int
	}
	if err := r.db.WithContext(ctx).Raw(q, all...).Scan(&p).Error; err != nil {
		return capture.ExportPreview{}, err
	}
	return capture.ExportPreview{Sessions: p.Sessions, Steps: p.Steps, Labelled: p.Labelled, MetadataOnly: p.MetadataOnly}, nil
}

func (r *Repository) IsMember(ctx context.Context, orgID, userID uint) (bool, error) {
	var n int64
	if err := r.db.WithContext(ctx).Raw(`SELECT count(*) FROM organization_members m JOIN users u ON u.id = m.user_id
 WHERE m.organization_id = ? AND m.user_id = ? AND u.deleted_at IS NULL`, orgID, userID).Scan(&n).Error; err != nil {
		return false, err
	}
	return n > 0, nil
}
