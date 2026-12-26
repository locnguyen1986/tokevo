package capturerepo

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"tokevo/core/internal/domain/content/capture"
)

type langfuseOf struct {
	rows []capture.LangfuseObservation
	hold bool
}

func (l langfuseOf) Observations(ctx context.Context, _ capture.LangfuseAccess, q capture.LangfuseQuery) (capture.LangfusePage, error) {
	if q.Limit == 1 {
		return capture.LangfusePage{}, nil
	}
	if l.hold {
		<-ctx.Done()
		return capture.LangfusePage{}, ctx.Err()
	}
	return capture.LangfusePage{Rows: l.rows}, nil
}

func importRequest(from, to time.Time) capture.ImportRequest {
	return capture.ImportRequest{From: from, To: to, Access: capture.LangfuseAccess{BaseURL: "https://cloud.langfuse.com", PublicKey: "pk-lf-public", SecretKey: "sk-lf-secret"}}
}

type featureOn struct{}

func (featureOn) FeatureEnabled(context.Context, uint, string) (bool, error) { return true, nil }

func importStack(t *testing.T) *captureStack {
	t.Helper()
	c := newCaptureStack(t)
	c.svc = capture.NewService(capture.Config{Enabled: true, UploadWorkers: 2, MaxAttempts: 3}, c.repo, featureOn{}, memFactory{store: c.store, org: c.org}, plainCipher{}, zerolog.Nop())
	return c
}

func (c *captureStack) ended(m *capture.Importer, id string) capture.Import {
	c.t.Helper()
	var got capture.Import
	require.Eventually(c.t, func() bool {
		var err error
		got, err = m.Get(context.Background(), 1, id)
		require.NoError(c.t, err)
		return got.State != capture.ImportRunning
	}, 20*time.Second, 20*time.Millisecond)
	return got
}

func TestImportedCallsBehaveLikeOtherRecordsPostgres(t *testing.T) {
	c := importStack(t)
	ctx, now := context.Background(), time.Now().UTC()
	at := now.Add(-48 * time.Hour).Truncate(time.Millisecond)
	row := func(id, session, question string) capture.LangfuseObservation {
		input, _ := json.Marshal(fmt.Sprintf(`{"messages":[{"role":"system","content":%q},{"role":"user","content":%q}]}`, sharedSystem, question))
		return capture.LangfuseObservation{ID: id, ProjectID: "p1", TraceID: "t-" + id, SessionID: session, UserID: "7", Type: "GENERATION", Model: "m",
			StartTime: at, EndTime: at.Add(time.Second), Input: input, Output: json.RawMessage(`"an answer"`), Usage: map[string]json.Number{"input": "5"}, TotalCost: "0.25"}
	}
	c.stage("native", "7", "mine", now.Add(-time.Hour), nil, "alice asks through tokevo")
	m := capture.NewImporter(c.svc, langfuseOf{rows: []capture.LangfuseObservation{row("a", "s1", "where is the lighthouse"), row("b", "s1", "and the harbour"), row("c", "", "alone")}}, zerolog.Nop())
	t.Cleanup(m.Stop)
	req := importRequest(at.Add(-time.Hour), now)

	i, err := m.Create(ctx, 1, nil, req)
	require.NoError(t, err)
	got := c.ended(m, i.ID)
	require.Equal(t, capture.ImportDone, got.State, got.Error)
	require.Equal(t, 3, got.Imported)
	require.NotNil(t, got.FinishedAt)

	i, err = m.Create(ctx, 1, nil, req)
	require.NoError(t, err)
	got = c.ended(m, i.ID)
	require.Equal(t, []int{0, 3}, []int{got.Imported, got.AlreadyStored}, "staged calls are not staged again")
	c.upload()
	i, err = m.Create(ctx, 1, nil, req)
	require.NoError(t, err)
	got = c.ended(m, i.ID)
	require.Equal(t, []int{0, 3}, []int{got.Imported, got.AlreadyStored}, "stored calls are not stored again")

	rows, _, _, err := c.svc.List(ctx, 1, capture.Filter{From: at.Add(-time.Hour), To: now, Query: "lighthouse"})
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, capture.SourceLangfuse, rows[0].Source)
	require.Empty(t, rows[0].UserID, "a Langfuse user is never an account")
	require.WithinDuration(t, at.Add(time.Second), rows[0].CreatedAt, time.Millisecond)
	d, err := c.svc.Record(ctx, 1, rows[0].ExecutionID, time.Minute)
	require.NoError(t, err)
	require.Equal(t, "0.25", d.Envelope["imported"].(map[string]any)["reported_cost_usd"])

	sessions := c.sessions()
	require.Len(t, sessions, 3)
	require.Equal(t, 2, sessions["langfuse:p1:session:s1"].RecordCount)
	require.Equal(t, capture.SourceLangfuse, sessions["langfuse:p1:session:s1"].Source)
	require.Equal(t, capture.SourceTokevo, sessions["mine"].Source)

	n, err := c.svc.Purge(ctx, 1, "", at.Add(-time.Hour), at.Add(time.Hour))
	require.NoError(t, err)
	require.Equal(t, 3, n)
	text := c.store.text(t)
	require.NotContains(t, text, "lighthouse")
	require.Contains(t, text, "alice asks through tokevo")
	require.Len(t, c.sessions(), 1)
}

func TestImportNeverWritesTheKeyPostgres(t *testing.T) {
	c := importStack(t)
	ctx, now := context.Background(), time.Now().UTC()
	m := capture.NewImporter(c.svc, langfuseOf{hold: true}, zerolog.Nop())
	i, err := m.Create(ctx, 1, nil, importRequest(now.Add(-time.Hour), now))
	require.NoError(t, err)

	noKey := func() {
		var tables []string
		require.NoError(t, c.repo.db.Raw(`SELECT table_name FROM information_schema.tables WHERE table_schema = current_schema() AND table_type = 'BASE TABLE'`).Scan(&tables).Error)
		require.Contains(t, tables, "capture_imports")
		for _, table := range tables {
			var hits int64
			require.NoError(t, c.repo.db.Raw(fmt.Sprintf(`SELECT count(*) FROM %q x WHERE x::text ~ 'sk-lf-secret|pk-lf-public'`, table)).Scan(&hits).Error)
			require.Zero(t, hits, table)
		}
	}
	noKey()

	_, err = m.Create(ctx, 1, nil, importRequest(now.Add(-time.Hour), now))
	require.ErrorIs(t, err, capture.ErrImportInProgress)
	_, err = m.Get(ctx, 2, i.ID)
	require.ErrorIs(t, err, capture.ErrNotFound, "another organization cannot read it")
	_, err = m.Cancel(ctx, 2, i.ID)
	require.ErrorIs(t, err, capture.ErrNotFound, "another organization cannot cancel it")
	got, err := m.Cancel(ctx, 1, i.ID)
	require.NoError(t, err)
	require.Equal(t, capture.ImportCancelled, got.State)

	i, err = m.Create(ctx, 1, nil, importRequest(now.Add(-time.Hour), now))
	require.NoError(t, err)
	m.Stop()
	got, err = m.Get(ctx, 1, i.ID)
	require.NoError(t, err)
	require.Equal(t, capture.ImportInterrupted, got.State)
	require.NotEmpty(t, got.Error)
	noKey()
}

func TestASilentImportIsInterruptedPostgres(t *testing.T) {
	c := importStack(t)
	ctx, now := context.Background(), time.Now().UTC()
	row := capture.Import{ID: "cim_dead", OrganizationID: 1, Source: capture.SourceLangfuse, BaseURL: "https://cloud.langfuse.com", From: now, To: now, ReadFrom: now, CreatedAt: now}
	created, err := c.repo.CreateImport(ctx, row)
	require.NoError(t, err)
	require.True(t, created)
	row.ID = "cim_second"
	created, err = c.repo.CreateImport(ctx, row)
	require.NoError(t, err)
	require.False(t, created)
	alive, err := c.repo.TouchImport(ctx, "cim_dead")
	require.NoError(t, err)
	require.True(t, alive)

	require.NoError(t, c.repo.db.Exec(`UPDATE capture_imports SET heartbeat_at = now() - interval '3 minutes'`).Error)
	m := capture.NewImporter(c.svc, langfuseOf{}, zerolog.Nop())
	rows, err := m.List(ctx, 1)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, capture.ImportInterrupted, rows[0].State)
	alive, err = c.repo.TouchImport(ctx, "cim_dead")
	require.NoError(t, err)
	require.False(t, alive)
	changed, err := c.repo.FinishImport(ctx, "cim_dead", capture.ImportDone, "")
	require.NoError(t, err)
	require.False(t, changed, "an ended import keeps its state")
}
