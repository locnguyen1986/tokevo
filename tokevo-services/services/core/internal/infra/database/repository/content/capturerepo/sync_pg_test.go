package capturerepo

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"tokevo/core/internal/domain/content/capture"
)

type langfuseTo struct {
	mu   sync.Mutex
	got  []capture.LangfuseSpan
	fail error
}

func (l *langfuseTo) Project(_ context.Context, a capture.LangfuseAccess) (capture.LangfuseProject, error) {
	return capture.LangfuseProject{ID: strings.Split(a.PublicKey, "-")[0], Name: "Research"}, nil
}

func (l *langfuseTo) Send(_ context.Context, a capture.LangfuseAccess, s []capture.LangfuseSpan) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if a.SecretKey != "sk" {
		return errors.New("the key was not decrypted")
	}
	if l.fail != nil {
		return l.fail
	}
	l.got = append(l.got, s...)
	return nil
}

func (l *langfuseTo) take() map[string]capture.LangfuseSpan {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := map[string]capture.LangfuseSpan{}
	for _, s := range l.got {
		out[s.ExecutionID] = s
	}
	if len(out) != len(l.got) {
		out["a call was sent twice"] = capture.LangfuseSpan{}
	}
	l.got = nil
	return out
}

func connect(past int, change func(*capture.SyncRequest)) capture.SyncRequest {
	r := capture.SyncRequest{Access: capture.LangfuseAccess{BaseURL: "https://cloud.langfuse.com", PublicKey: "pk", SecretKey: "sk"}, PastDays: past}
	if change != nil {
		change(&r)
	}
	return r
}

func TestLangfuseSyncSendsEachCallOncePostgres(t *testing.T) {
	c := importStack(t)
	ctx, now, to := context.Background(), time.Now().UTC(), &langfuseTo{}
	m := capture.NewSyncer(c.svc, to, zerolog.Nop())
	due := func() {
		require.NoError(t, c.repo.db.Exec(`UPDATE langfuse_sync_records SET next_attempt_at = now() WHERE state = 'waiting'`).Error)
	}
	pass := func() map[string]capture.LangfuseSpan {
		for m.Pass(ctx) > 0 {
		}
		return to.take()
	}

	c.stage("old", "7", "s", now.AddDate(0, 0, -20), nil, "an old question")
	c.stage("past", "7", "s", now.AddDate(0, 0, -2), nil, "a past question")
	c.upload()
	require.Empty(t, pass(), "nothing is sent before an administrator connects")
	st, err := m.Connect(ctx, 1, nil, connect(7, nil))
	require.NoError(t, err)
	require.Equal(t, []any{"Research", "full", "names", int64(1)}, []any{st.ProjectName, st.Content, st.People, st.Waiting})
	got := pass()
	require.Len(t, got, 1)
	require.Contains(t, got["past"].Text["langfuse.observation.input"], "a past question")
	require.Contains(t, got["past"].Text["langfuse.observation.input"], sharedSystem)

	c.stage("new", "7", "s", now, []byte("an image that is long enough to be stored as its own object, which means more than two hundred and fifty-six characters once it is written in base64, so this sentence goes on and on until it has become quite a bit longer than that, and then it stops here."), "a new question")
	c.upload()
	require.Empty(t, pass(), "a new call waits until its cost is known")
	due()
	got = pass()
	require.Len(t, got, 1)
	require.Contains(t, got["new"].Text["langfuse.observation.input"], "data:image/png;base64,")
	due()
	require.Empty(t, pass())

	_, err = m.Connect(ctx, 1, nil, connect(30, func(r *capture.SyncRequest) { r.Access.SecretKey = "" }))
	require.NoError(t, err)
	got = pass()
	require.Len(t, got, 1, "a longer past sends only what was not sent")
	require.Contains(t, got, "old")

	st, err = m.Connect(ctx, 1, nil, connect(30, func(r *capture.SyncRequest) { r.Access.PublicKey = "pk-rotated" }))
	require.NoError(t, err)
	require.EqualValues(t, 3, st.Sent, "a new key of the same project keeps the list")
	require.Empty(t, pass())

	st, err = m.Connect(ctx, 1, nil, connect(1, func(r *capture.SyncRequest) { r.Access.PublicKey = "other-key" }))
	require.NoError(t, err)
	require.Zero(t, st.Sent, "another project starts with nothing")
	require.Len(t, pass(), 1)
	require.NoError(t, c.svc.Disconnect(ctx, 1))
	require.ErrorIs(t, c.svc.Disconnect(ctx, 1), capture.ErrNotFound)
	c.stage("after", "7", "s", now, nil, "after")
	c.upload()
	var n int64
	require.NoError(t, c.repo.db.Raw(`SELECT count(*) FROM langfuse_sync_records`).Scan(&n).Error)
	require.Zero(t, n)
}

func TestLangfuseSyncWaitsOutAnOutageAndPausePostgres(t *testing.T) {
	c := importStack(t)
	ctx, now, to := context.Background(), time.Now().UTC(), &langfuseTo{fail: &capture.LangfuseError{Code: capture.LangfuseLimited, RetryAfter: time.Hour}}
	m := capture.NewSyncer(c.svc, to, zerolog.Nop())
	c.stage("a", "7", "s", now, nil, "one")
	c.stage("gone", "8", "s2", now, nil, "two")
	c.upload()
	_, err := m.Connect(ctx, 1, nil, connect(1, nil))
	require.NoError(t, err)
	require.Zero(t, m.Pass(ctx))
	st, err := c.svc.SyncStatus(ctx, 1)
	require.NoError(t, err)
	require.Equal(t, capture.LangfuseLimited, st.ErrorCode)
	require.NotEmpty(t, st.Error)
	require.Greater(t, time.Until(*st.RetryAt), 50*time.Minute)
	require.EqualValues(t, 2, st.Waiting)
	to.fail = nil
	require.Zero(t, m.Pass(ctx), "the wait is kept")

	_, err = c.svc.SetSyncState(ctx, 1, capture.SyncPaused)
	require.NoError(t, err)
	require.Zero(t, m.Pass(ctx))
	_, err = c.svc.Purge(ctx, 1, "8", now.Add(-time.Hour), now.Add(time.Hour))
	require.NoError(t, err)
	_, err = c.svc.SetSyncState(ctx, 1, capture.SyncOn)
	require.NoError(t, err)
	for m.Pass(ctx) > 0 {
	}
	got := to.take()
	require.Len(t, got, 1, "a purged call is not sent any more")
	require.Contains(t, got, "a")

	to.fail = &capture.LangfuseError{Code: capture.LangfuseBadAnswer}
	c.stage("bad", "7", "s", now, nil, "three")
	c.upload()
	require.NoError(t, c.repo.db.Exec(`UPDATE langfuse_sync_records SET next_attempt_at = now() WHERE state = 'waiting'`).Error)
	m.Pass(ctx)
	st, err = c.svc.SyncStatus(ctx, 1)
	require.NoError(t, err)
	require.Equal(t, []int64{1, 0, 1}, []int64{st.Sent, st.Waiting, st.Failed})
	require.NotEmpty(t, st.FailedError)
	to.fail = nil
	n, err := c.svc.RetrySync(ctx, 1)
	require.NoError(t, err)
	require.EqualValues(t, 1, n)
	m.Pass(ctx)
	require.Contains(t, to.take(), "bad")
}

func TestLangfuseSyncFollowsTagsAndNeverReturnsImportsPostgres(t *testing.T) {
	c := importStack(t)
	ctx, now, to := context.Background(), time.Now().UTC(), &langfuseTo{}
	m := capture.NewSyncer(c.svc, to, zerolog.Nop())
	_, err := m.Connect(ctx, 1, nil, connect(0, func(r *capture.SyncRequest) { r.Scope.Tags = []string{"research", "eval"} }))
	require.NoError(t, err)
	c.stage("plain", "7", "s", now, nil, "one")
	c.stage("tagged", "7", "s", now, nil, "two")
	c.stage("imported", "7", "s", now, nil, "three")
	require.NoError(t, c.repo.db.Exec(`UPDATE capture_outbox SET index_row = jsonb_set(index_row, '{tags}', '["eval"]') WHERE execution_id <> 'plain'`).Error)
	require.NoError(t, c.repo.db.Exec(`UPDATE capture_outbox SET index_row = jsonb_set(index_row, '{source}', '"langfuse"') WHERE execution_id = 'imported'`).Error)
	c.upload()
	require.NoError(t, c.repo.db.Exec(`UPDATE langfuse_sync_records SET next_attempt_at = now()`).Error)
	m.Pass(ctx)
	got := to.take()
	require.Len(t, got, 1)
	require.Contains(t, got, "tagged")
}
