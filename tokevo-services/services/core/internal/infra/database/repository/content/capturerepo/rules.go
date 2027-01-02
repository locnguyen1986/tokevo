package capturerepo

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/lib/pq"

	"tokevo/core/internal/domain/content/capture"
)

var _ capture.RulesRepository = (*Repository)(nil)

type scopeColumns struct {
	key, user, team, tags string
	models                []string
}

var recordColumns = scopeColumns{key: "cr.api_key_id", user: "cr.user_id", team: "cr.team_id", tags: "cr.tags",
	models: []string{"cr.model_requested", "cr.model_upstream"}}

var likeEscape = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

func modelPatterns(models []string) pq.StringArray {
	out := make(pq.StringArray, 0, len(models))
	for _, m := range models {
		prefix, wide := strings.CutSuffix(strings.ToLower(m), "*")
		p := likeEscape.Replace(prefix)
		if wide {
			p += "%"
		}
		out = append(out, p)
	}
	return out
}

func scopeSQL(s capture.Scope, c scopeColumns) (string, []any) {
	parts, args := []string{"true"}, []any{}
	add := func(part string, arg any) { parts, args = append(parts, part), append(args, arg) }
	if len(s.APIKeyIDs) > 0 {
		add(c.key+" = ANY(?::text[])", pq.StringArray(s.APIKeyIDs))
	}
	if len(s.UserIDs) > 0 {
		add(c.user+" = ANY(?::text[])", pq.StringArray(s.UserIDs))
	}
	if len(s.TeamIDs) > 0 {
		add(c.team+" = ANY(?::bigint[])", pq.Int64Array(s.TeamIDs))
	}
	if len(s.Tags) > 0 {
		add(c.tags+" && ?::text[]", pq.StringArray(s.Tags))
	}
	if len(s.Models) > 0 {
		any := make([]string, 0, len(c.models))
		for _, m := range c.models {
			any = append(any, "lower("+m+") LIKE ANY(?::text[])")
			args = append(args, modelPatterns(s.Models))
		}
		parts = append(parts, "("+strings.Join(any, " OR ")+")")
	}
	return strings.Join(parts, " AND "), args
}

func jsonOf(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(b)
}

func (r *Repository) PreviewRules(ctx context.Context, orgID uint, req capture.RulesPreviewRequest) (capture.RulesPreview, error) {
	cols := scopeColumns{key: "c.key_id", user: "c.user_id", team: "c.team_id", tags: "c.tags", models: []string{"c.model", "c.routing_target"}}
	var decide strings.Builder
	args := []any{}
	decide.WriteString("CASE")
	if req.Mode == capture.ModeOff {
		decide.WriteString(" WHEN true THEN 'off'")
	}
	if req.RequireTag {
		decide.WriteString(" WHEN NOT c.tagged THEN 'off'")
	}
	for _, mode := range []capture.Mode{capture.ModeOff, capture.ModeMetadataOnly, capture.ModeFull} {
		for _, it := range req.Rules.Items {
			if it.Record != mode {
				continue
			}
			cond, a := scopeSQL(it.Scope, cols)
			decide.WriteString(" WHEN " + cond + " THEN '" + string(mode) + "'")
			args = append(args, a...)
		}
	}
	decide.WriteString(` WHEN ('x' || encode(substr(sha256(convert_to(c.session, 'UTF8')), 1, 4), 'hex'))::bit(32)::bigint % 100 >= ? THEN 'off' ELSE ? END`)
	args = append(args, req.Rules.SamplePercent, string(req.Rules.RestMode()))
	args = append(args, pq.StringArray(req.Tags), orgID, req.Since)
	var c struct{ Calls, Full, Figures int64 }
	err := r.db.WithContext(ctx).Raw(`SELECT count(*) AS calls, count(*) FILTER (WHERE d.mode = 'full') AS full, count(*) FILTER (WHERE d.mode = 'metadata_only') AS figures
  FROM (SELECT `+decide.String()+` AS mode
          FROM (SELECT api_key_id::text AS key_id, user_id, team_id, model, routing_target, COALESCE(tags, '{}') || ?::text[] AS tags,
                       COALESCE(cardinality(tags), 0) > 0 AS tagged, COALESCE(client_session_id, launch_id, execution_id::text, id::text) AS session
                  FROM token_usage WHERE organization_id = ? AND created_at >= ?) c) d`, args...).Scan(&c).Error
	if err != nil {
		return capture.RulesPreview{}, err
	}
	if req.Mode == capture.ModeMetadataOnly {
		c.Full, c.Figures = 0, c.Full+c.Figures
	}
	out := capture.RulesPreview{Calls: c.Calls, Full: c.Full, Figures: c.Figures, NotRecorded: c.Calls - c.Full - c.Figures}
	var size struct{ Full, FullBytes, Figures, FiguresBytes, BlockBytes int64 }
	if err := r.db.WithContext(ctx).Raw(`SELECT r.*, COALESCE((SELECT sum(COALESCE(stored_bytes, bytes / 4)) FROM capture_blocks WHERE organization_id = ?), 0) AS block_bytes
  FROM (SELECT count(*) FILTER (WHERE capture_mode = 'full') AS full, COALESCE(sum(stored_bytes) FILTER (WHERE capture_mode = 'full'), 0) AS full_bytes,
               count(*) FILTER (WHERE capture_mode <> 'full') AS figures, COALESCE(sum(stored_bytes) FILTER (WHERE capture_mode <> 'full'), 0) AS figures_bytes
          FROM capture_records WHERE organization_id = ?) r`, orgID, orgID).Scan(&size).Error; err != nil {
		return capture.RulesPreview{}, err
	}
	out.Models = []string{}
	if err := r.db.WithContext(ctx).Raw(`SELECT m FROM (SELECT model AS m FROM token_usage WHERE organization_id = ? AND created_at >= ?
  UNION SELECT routing_target FROM token_usage WHERE organization_id = ? AND created_at >= ?) x WHERE m <> '' ORDER BY m LIMIT 500`,
		orgID, req.Since, orgID, req.Since).Scan(&out.Models).Error; err != nil {
		return capture.RulesPreview{}, err
	}
	out.BytesKnown = (out.Full == 0 || size.Full > 0) && (out.Figures == 0 || size.Figures > 0 || size.Full > 0)
	if size.Full > 0 {
		out.Bytes = int64(float64(out.Full) * float64(size.FullBytes+size.BlockBytes) / float64(size.Full))
	}
	if size.Figures > 0 {
		out.Bytes += int64(float64(out.Figures) * float64(size.FiguresBytes) / float64(size.Figures))
	}
	return out, nil
}

func (r *Repository) MeasureStorage(ctx context.Context) ([]uint, error) {
	var orgs []uint
	err := r.db.WithContext(ctx).Raw(`WITH due AS (
    SELECT o.organization_id, CASE WHEN d.organization_id IS NULL THEN 'platform' ELSE 'org' END AS provider
      FROM (SELECT organization_id FROM org_capture_settings UNION SELECT DISTINCT organization_id FROM capture_sessions) o
      LEFT JOIN org_capture_settings s ON s.organization_id = o.organization_id
      LEFT JOIN org_capture_destinations d ON d.organization_id = o.organization_id
     WHERE s.storage_measured_at IS NULL OR s.storage_measured_at < now() - interval '50 seconds'),
measured AS (
    SELECT due.organization_id,
           COALESCE((SELECT sum(cr.stored_bytes) FROM capture_records cr WHERE cr.organization_id = due.organization_id AND cr.storage_provider = due.provider), 0)
         + COALESCE((SELECT sum(COALESCE(b.stored_bytes, b.bytes / 4)) FROM capture_blocks b WHERE b.organization_id = due.organization_id AND b.storage_provider = due.provider), 0) AS used
      FROM due),
before AS (SELECT m.organization_id, m.used, COALESCE(s.storage_used_bytes, 0) AS was FROM measured m LEFT JOIN org_capture_settings s USING (organization_id)),
saved AS (
    INSERT INTO org_capture_settings (organization_id, storage_used_bytes, storage_measured_at) SELECT organization_id, used, now() FROM measured
    ON CONFLICT (organization_id) DO UPDATE SET storage_used_bytes = EXCLUDED.storage_used_bytes, storage_measured_at = EXCLUDED.storage_measured_at
    RETURNING organization_id)
SELECT b.organization_id FROM before b JOIN saved USING (organization_id) WHERE b.used <> b.was`).Scan(&orgs).Error
	return orgs, err
}
