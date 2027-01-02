package capturerepo

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"tokevo/core/internal/domain/content/capture"
)

func (c *captureStack) rewrite(id, set string) {
	c.t.Helper()
	require.NoError(c.t, c.repo.db.Exec(`UPDATE capture_outbox SET index_row = index_row || ?::jsonb WHERE execution_id = ?`, set, id).Error)
}

func TestThePreviewDecidesLikeTheRequestPathPostgres(t *testing.T) {
	c := importStack(t)
	ctx, now := context.Background(), time.Now().UTC()
	keys := []string{uuid.NewString(), uuid.NewString()}
	models := []string{"claude-haiku-5.5", "Claude-Opus", "gpt_5%x", "gpt-5-x"}
	calls := []capture.Call{}
	for n := range 240 {
		call := capture.Call{APIKeyID: keys[n%2], UserID: fmt.Sprint(n % 5), TeamID: int64(n % 3), Models: []string{"tokevo/auto", models[n%4]}, Session: fmt.Sprintf("s%d", n/3)}
		if n%4 == 0 {
			call.Tags = []string{"research"}
		}
		calls = append(calls, call)
		var tags any
		if len(call.Tags) > 0 {
			tags = "{research}"
		}
		require.NoError(t, c.repo.db.Exec(`INSERT INTO token_usage (user_id, model, routing_target, provider, organization_id, api_key_id, team_id, tags, client_session_id, execution_id, created_at)
VALUES (?, ?, ?, 'p', 1, ?::uuid, ?, ?::text[], ?, ?::uuid, ?)`, call.UserID, call.Models[0], call.Models[1], call.APIKeyID, call.TeamID, tags, call.Session, uuid.NewString(), now.Add(-time.Hour)).Error)
	}
	for name, r := range map[string]capture.Rules{
		"none":    {},
		"rest":    {Rest: capture.ModeOff, Items: []capture.Rule{{Record: capture.ModeFull, Scope: capture.Scope{APIKeyIDs: keys[:1]}}}},
		"sample":  {SamplePercent: 30},
		"escapes": {Items: []capture.Rule{{Record: capture.ModeOff, Scope: capture.Scope{Models: []string{"gpt_5%*"}}}}},
		"mixed": {Rest: capture.ModeMetadataOnly, SamplePercent: 50, Items: []capture.Rule{
			{Record: capture.ModeFull, Scope: capture.Scope{Tags: []string{"research"}, TeamIDs: []int64{0, 1}}},
			{Record: capture.ModeOff, Scope: capture.Scope{Models: []string{"CLAUDE-haiku*"}, UserIDs: []string{"1", "2"}}},
			{Record: capture.ModeMetadataOnly, Scope: capture.Scope{UserIDs: []string{"3"}}}}},
	} {
		for _, mode := range []capture.Mode{capture.ModeFull, capture.ModeMetadataOnly, capture.ModeOff} {
			r, err := r.Normalize()
			require.NoError(t, err)
			s := capture.DefaultSettings(1)
			s.Mode, s.Rules = mode, r
			s, err = c.svc.UpdateSettings(ctx, s)
			require.NoError(t, err)
			require.Equal(t, r, s.Rules)
			want := capture.RulesPreview{Days: 7, Calls: int64(len(calls))}
			for _, call := range calls {
				switch capture.ApplyRules(capture.Decide(true, s, false, "", false), call).Mode {
				case capture.ModeFull:
					want.Full++
				case capture.ModeMetadataOnly:
					want.Figures++
				default:
					want.NotRecorded++
				}
			}
			got, err := c.svc.PreviewRules(ctx, 1, r)
			require.NoError(t, err)
			require.Equal(t, []string{"Claude-Opus", "claude-haiku-5.5", "gpt-5-x", "gpt_5%x", "tokevo/auto"}, slices.Sorted(slices.Values(got.Models)))
			got.Bytes, got.BytesKnown, got.Models = 0, false, nil
			require.Equal(t, want, got, "%s %s", name, mode)
		}
	}
}

func TestAScopeNarrowsExportAndLangfusePostgres(t *testing.T) {
	c := importStack(t)
	ctx, now, to := context.Background(), time.Now().UTC(), &langfuseTo{}
	m := capture.NewSyncer(c.svc, to, zerolog.Nop())
	for _, id := range []string{"opus", "haiku", "other"} {
		session := "s"
		if id == "other" {
			session = "s2"
		}
		c.stage(id, "7", session, now, nil, "question "+id)
	}
	c.rewrite("opus", `{"model_requested": "tokevo/auto", "model_upstream": "claude-opus", "api_key_id": "k1", "team_id": 3}`)
	c.rewrite("haiku", `{"model_requested": "claude-haiku", "model_upstream": "claude-haiku", "api_key_id": "k1"}`)
	c.rewrite("other", `{"model_requested": "gpt", "model_upstream": "gpt", "api_key_id": "k2"}`)
	c.upload()

	req := capture.ExportRequest{From: now.Add(-time.Hour), To: now.Add(time.Hour)}
	steps := func(change func(*capture.ExportRequest)) []int {
		r := req
		change(&r)
		p, err := c.svc.PreviewExport(ctx, 1, r)
		require.NoError(t, err)
		sessions, err := c.repo.ExportSessions(ctx, 1, r, 10)
		require.NoError(t, err)
		require.Len(t, sessions, p.Sessions)
		n := 0
		for _, s := range sessions {
			rows, err := c.repo.ExportRecords(ctx, 1, s.SessionKey, r, 10)
			require.NoError(t, err)
			n += len(rows)
		}
		require.Equal(t, n, p.Steps)
		return []int{p.Sessions, p.Steps}
	}
	require.Equal(t, []int{2, 3}, steps(func(*capture.ExportRequest) {}))
	require.Equal(t, []int{1, 1}, steps(func(r *capture.ExportRequest) { r.Models = []string{"claude-opus*"} }))
	require.Equal(t, []int{1, 2}, steps(func(r *capture.ExportRequest) { r.APIKeyIDs = []string{"k1"} }))
	require.Equal(t, []int{0, 0}, steps(func(r *capture.ExportRequest) { r.TeamIDs, r.APIKeyIDs = []int64{3}, []string{"k2"} }))
	require.Equal(t, []int{1, 1}, steps(func(r *capture.ExportRequest) { r.SubjectUserID, r.Models = "7", []string{"gpt"} }))

	st, err := m.Connect(ctx, 1, nil, connect(7, nil))
	require.NoError(t, err)
	require.EqualValues(t, 3, st.Waiting)
	st, err = m.Connect(ctx, 1, nil, connect(7, func(r *capture.SyncRequest) {
		r.Scope.Models = []string{"claude-*"}
		r.Scope.APIKeyIDs = []string{"k1"}
	}))
	require.NoError(t, err)
	require.EqualValues(t, 2, st.Waiting, "a narrower scope takes waiting calls off the list")
	c.stage("late", "7", "s3", now, nil, "late")
	c.rewrite("late", `{"model_upstream": "gpt", "api_key_id": "k1"}`)
	c.upload()
	for m.Pass(ctx) > 0 {
	}
	got := to.take()
	require.Len(t, got, 2)
	require.Contains(t, got, "opus")
	require.Contains(t, got, "haiku")
}

func TestAFullStorageStopsTextAndFreesAgainPostgres(t *testing.T) {
	c := importStack(t)
	ctx, now := context.Background(), time.Now().UTC()
	s := capture.DefaultSettings(1)
	s.Mode, s.StorageLimitBytes = capture.ModeFull, 100
	_, err := c.svc.UpdateSettings(ctx, s)
	require.NoError(t, err)
	require.Equal(t, capture.ModeFull, c.svc.Decide(ctx, 1, "", false).Mode)
	c.stage("a", "7", "s", now, nil, "a question")
	c.upload()
	measure := func() []uint {
		require.NoError(t, c.repo.db.Exec(`UPDATE org_capture_settings SET storage_measured_at = NULL`).Error)
		orgs, err := c.repo.MeasureStorage(ctx)
		require.NoError(t, err)
		c.svc.Invalidate(1)
		return orgs
	}
	require.Equal(t, []uint{1}, measure())
	require.Empty(t, measure(), "nothing changed")
	d := c.svc.Decide(ctx, 1, "", false)
	require.Equal(t, capture.ModeMetadataOnly, d.Mode)
	require.True(t, d.ContentOmitted)
	st, _, err := c.svc.Settings(ctx, 1)
	require.NoError(t, err)
	var want int64
	require.NoError(t, c.repo.db.Raw(`SELECT (SELECT sum(stored_bytes) FROM capture_records) + (SELECT sum(stored_bytes) FROM capture_blocks)`).Scan(&want).Error)
	require.Equal(t, want, st.StorageUsedBytes)
	saved, err := c.svc.UpdateSettings(ctx, st)
	require.NoError(t, err)
	require.Equal(t, want, saved.StorageUsedBytes, "saving settings keeps the figure")

	_, err = c.svc.Purge(ctx, 1, "", now.Add(-time.Hour), now.Add(time.Hour))
	require.NoError(t, err)
	require.NoError(t, c.repo.db.Exec(`DELETE FROM capture_blocks`).Error)
	measure()
	require.Equal(t, capture.ModeFull, c.svc.Decide(ctx, 1, "", false).Mode)
}
