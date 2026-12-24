package capturerepo

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"tokevo/core/internal/domain/content/capture"
)

// memStore is a bucket in memory.
type memStore struct {
	mu       sync.Mutex
	objects  map[string][]byte
	failGet  string // a Get whose key contains it fails
	failDrop string // a Delete whose key contains it fails
}

func (s *memStore) Put(_ context.Context, key string, body []byte, _, _ string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.objects[key] = body
	return nil
}

func (s *memStore) Get(_ context.Context, key string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failGet != "" && strings.Contains(key, s.failGet) {
		return nil, errors.New("503 SlowDown")
	}
	b, ok := s.objects[key]
	if !ok {
		return nil, capture.ErrNotFound
	}
	return b, nil
}

func (s *memStore) Delete(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failDrop != "" && strings.Contains(key, s.failDrop) {
		return errors.New("503 SlowDown")
	}
	delete(s.objects, key)
	return nil
}

func (s *memStore) Presign(context.Context, string, time.Duration) (string, error) { return "", nil }
func (s *memStore) Bucket() string                                                 { return "bucket" }
func (s *memStore) Prefix() string                                                 { return "captures" }

// text is every stored object decoded and joined.
func (s *memStore) text(t *testing.T) string {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	var sb strings.Builder
	for key, b := range s.objects {
		raw, err := capture.Gunzip(b)
		require.NoError(t, err)
		sb.WriteString(key + "\n" + string(raw) + "\n")
	}
	return sb.String()
}

// memFactory holds the platform bucket and, when set, the organization's.
type memFactory struct{ store, org *memStore }

func (f memFactory) Platform() capture.ObjectStore { return f.store }
func (f memFactory) ForDestination(context.Context, capture.Destination) (capture.ObjectStore, error) {
	return f.org, nil
}

type plainCipher struct{}

func (plainCipher) Encrypt(p, _ string) (string, string, error) { return p, "v1", nil }
func (plainCipher) Decrypt(_, c, _ string) (string, error)      { return c, nil }

type captureStack struct {
	t     *testing.T
	repo  *Repository
	store *memStore
	org   *memStore
	svc   *capture.Service
	set   capture.Settings
}

func newCaptureStack(t *testing.T) *captureStack {
	t.Helper()
	repo, store, org := New(captureTestDB(t)), &memStore{objects: map[string][]byte{}}, &memStore{objects: map[string][]byte{}}
	set, err := repo.UpsertSettings(context.Background(), capture.Settings{OrganizationID: 1, Mode: capture.ModeFull, Images: capture.ImagesSidecar, RetentionDays: 90, DefaultTags: []string{}})
	require.NoError(t, err)
	svc := capture.NewService(capture.Config{Enabled: true, UploadWorkers: 2, MaxAttempts: 3}, repo, nil, memFactory{store: store, org: org}, plainCipher{}, zerolog.Nop())
	return &captureStack{t: t, repo: repo, store: store, org: org, svc: svc, set: set}
}

const sharedSystem = "You are the shared assistant."

// stage builds one record of a conversation and puts it in the outbox. Each
// prompt is one user message, the last one new.
func (c *captureStack) stage(id, user, session string, at time.Time, image []byte, prompts ...string) {
	c.t.Helper()
	msgs := make([]any, 0, len(prompts)+1)
	for _, p := range prompts {
		msgs = append(msgs, map[string]any{"role": "user", "content": p})
	}
	if image != nil {
		msgs = append(msgs, map[string]any{"role": "user", "content": []any{map[string]any{"type": "image",
			"source": map[string]any{"type": "base64", "media_type": "image/png", "data": base64.StdEncoding.EncodeToString(image)}}}})
	}
	body, err := json.Marshal(map[string]any{"model": "m", "system": sharedSystem, "messages": msgs})
	require.NoError(c.t, err)
	b, err := capture.Build(capture.Event{ExecutionID: id, OrganizationID: 1, UserID: user, ClientSessionID: session, Route: "/v1/messages",
		Request: body, Status: 200, StartedAt: at, EndedAt: at,
		Decision: capture.Decision{Capture: true, Mode: capture.ModeFull, Settings: c.set, Destination: capture.DestinationPlatform}}, "captures", "bucket")
	require.NoError(c.t, err)
	require.NoError(c.t, c.repo.InsertOutbox(context.Background(), []capture.Built{b}))
}

func (c *captureStack) upload() {
	c.t.Helper()
	ctx := context.Background()
	for capture.NewUploader(c.svc, zerolog.Nop()).Pass(ctx) > 0 {
	}
	capture.NewManifester(c.svc, time.Minute, zerolog.Nop()).Pass(ctx)
}

func (c *captureStack) sessions() map[string]capture.SessionRow {
	c.t.Helper()
	rows, _, err := c.svc.Sessions(context.Background(), 1, capture.Filter{From: time.Now().AddDate(-1, 0, 0)})
	require.NoError(c.t, err)
	out := map[string]capture.SessionRow{}
	for _, r := range rows {
		out[r.SessionKey] = r
	}
	return out
}

// A purge of one person removes every trace of what they sent, and nothing
// another record still needs.
func TestPurgeRemovesAPersonsContentOnlyPostgres(t *testing.T) {
	c := newCaptureStack(t)
	ctx, now := context.Background(), time.Now().UTC()
	ownImage, sharedImage := []byte(strings.Repeat("own-image ", 60)), []byte(strings.Repeat("shared-image ", 60))
	c.stage("b1", "8", "only-b", now.Add(-50*time.Minute), sharedImage, "bob asks about the weather")
	c.upload()
	c.stage("a1", "7", "only-a", now.Add(-40*time.Minute), ownImage, "alice secret plan")
	c.stage("a2", "7", "only-a", now.Add(-39*time.Minute), sharedImage, "alice secret plan", "alice second secret")
	c.stage("a3", "7", "both", now.Add(-30*time.Minute), nil, "alice starts the shared chat")
	c.stage("b2", "8", "both", now.Add(-20*time.Minute), nil, "bob continues the shared chat")
	c.upload()
	c.stage("a4", "7", "staged", now.Add(-5*time.Minute), nil, "alice staged secret")
	require.Len(t, c.sessions(), 3)
	require.Contains(t, c.store.text(t), "alice secret plan")

	n, err := c.svc.Purge(ctx, 1, "7", now.Add(-time.Hour), now)
	require.NoError(t, err)
	require.Equal(t, 4, n, "three stored records and the staged one")

	c.upload()
	text := c.store.text(t)
	for _, gone := range []string{"alice", "own-image", "only-a", "/a1.json", `"7"`} {
		require.NotContains(t, text, gone)
	}
	require.Contains(t, text, "shared-image", "media another record uses stays")
	left := c.sessions()
	require.Len(t, left, 2)
	require.Equal(t, 1, left["both"].RecordCount)
	require.Contains(t, left["both"].Title, "bob continues")
	for _, id := range []string{"b1", "b2"} {
		d, err := c.svc.Record(ctx, 1, id, time.Minute)
		require.NoError(t, err)
		raw, _ := json.Marshal(d.Envelope)
		require.NotContains(t, string(raw), "$tokevo_missing_block")
		require.Contains(t, string(raw), sharedSystem)
	}
	var blocks int64
	require.NoError(t, c.repo.db.Raw(`SELECT count(*) FROM capture_blocks`).Scan(&blocks).Error)
	require.EqualValues(t, 5, blocks, "the shared system block, two prompts, the image message and its image")
}

// A purge that cannot tell whether a block is still used keeps the record that
// leads to it, so repeating the purge finishes the work.
func TestPurgeKeepsRecordsWhoseBlocksAreUnresolvedPostgres(t *testing.T) {
	c := newCaptureStack(t)
	ctx, now := context.Background(), time.Now().UTC()
	c.stage("b1", "8", "sb", now.Add(-20*time.Minute), nil, "bob prompt")
	c.stage("a1", "7", "sa", now.Add(-10*time.Minute), nil, "alice prompt")
	c.upload()

	var partial *capture.PurgeIncompleteError
	for _, broken := range []func(string){func(v string) { c.store.failGet = v }, func(v string) { c.store.failDrop = v }} {
		broken("b1.json.gz")
		if c.store.failDrop != "" {
			broken("/blocks/")
		}
		n, err := c.svc.Purge(ctx, 1, "7", now.Add(-time.Hour), now)
		require.ErrorAs(t, err, &partial)
		require.Zero(t, n)
		broken("")
		_, err = c.repo.Record(ctx, 1, "a1")
		require.NoError(t, err, "the row stays")
	}
	n, err := c.svc.Purge(ctx, 1, "7", now.Add(-time.Hour), now)
	require.NoError(t, err)
	require.Equal(t, 1, n)
	require.NotContains(t, c.store.text(t), "alice")
	d, err := c.svc.Record(ctx, 1, "b1", time.Minute)
	require.NoError(t, err)
	require.NotContains(t, d.Envelope, "$tokevo_missing_block")
}

// The normal retention pass removes sessions that outlived their records,
// manifest first, and keeps a row whose manifest could not be deleted.
func TestRetentionRemovesEmptySessionsPostgres(t *testing.T) {
	c := newCaptureStack(t)
	ctx, now := context.Background(), time.Now().UTC()
	c.stage("a1", "7", "gone", now.Add(-2*time.Hour), nil, "an old secret title")
	c.stage("b1", "8", "live", now.Add(-time.Hour), nil, "still here")
	c.upload()
	// The state retention used to leave: the record gone, the session not.
	require.NoError(t, c.repo.db.Exec(`DELETE FROM capture_records WHERE execution_id = 'a1'`).Error)

	ret := capture.NewRetention(c.svc, time.Hour, zerolog.Nop())
	c.store.failDrop = "/sessions/"
	ret.Sweep(ctx, now)
	require.Len(t, c.sessions(), 2)
	c.store.failDrop = ""
	ret.Sweep(ctx, now)
	left := c.sessions()
	require.Len(t, left, 1)
	require.Contains(t, left, "live")
	require.NotContains(t, c.store.objects, capture.ManifestKey("captures", 1, "gone"))
	require.Contains(t, c.store.objects, capture.ManifestKey("captures", 1, "live"))
}

// A shorter retention applies to the records already stored, so no record
// outlives the blocks it needs; a longer one extends nothing.
func TestLoweringRetentionAppliesToStoredRecordsPostgres(t *testing.T) {
	c := newCaptureStack(t)
	ctx, now := context.Background(), time.Now().UTC()
	c.stage("old", "7", "s", now.AddDate(0, 0, -8), nil, "eight days old")
	c.stage("new", "7", "s2", now.Add(-time.Hour), nil, "an hour old")
	c.upload()
	c.stage("staged", "7", "s3", now.AddDate(0, 0, -8), nil, "staged under the old policy")
	expiry := func(id string) time.Time {
		var at []time.Time
		require.NoError(t, c.repo.db.Raw(`SELECT expires_at FROM capture_records WHERE execution_id = ?`, id).Scan(&at).Error)
		require.Len(t, at, 1, id)
		return at[0]
	}
	for _, step := range []struct{ days, want int }{{7, 7}, {365, 7}} {
		c.set.RetentionDays = step.days
		_, err := c.repo.UpsertSettings(ctx, c.set)
		require.NoError(t, err)
		require.WithinDuration(t, now.AddDate(0, 0, -8+step.want), expiry("old"), time.Second)
		require.WithinDuration(t, now.Add(-time.Hour).AddDate(0, 0, step.want), expiry("new"), time.Second)
		if step.days == 7 {
			c.upload()
			require.WithinDuration(t, now.AddDate(0, 0, -1), expiry("staged"), time.Second)
		}
	}
	records, _ := capture.NewRetention(c.svc, time.Hour, zerolog.Nop()).Sweep(ctx, now)
	require.Equal(t, 2, records)
	d, err := c.svc.Record(ctx, 1, "new", time.Minute)
	require.NoError(t, err)
	raw, _ := json.Marshal(d.Envelope)
	require.NotContains(t, string(raw), "$tokevo_missing_block")
}

// An upload that skipped a block because the bucket had it does not complete
// when that block was deleted meanwhile; the retry stores it again.
func TestAnUploadNoticesADeletedBlockPostgres(t *testing.T) {
	c := newCaptureStack(t)
	ctx, now := context.Background(), time.Now().UTC()
	c.stage("a1", "7", "s", now, nil, "hello")
	c.upload()
	var sha string
	require.NoError(t, c.repo.db.Raw(`SELECT sha256 FROM capture_blocks LIMIT 1`).Scan(&sha).Error)
	stored, err := c.repo.StoredBlocks(ctx, 1, capture.DestinationPlatform, []string{sha})
	require.NoError(t, err)
	require.Len(t, stored, 1)

	touched := stored[0]
	touched.LastSeen = touched.LastSeen.Add(-time.Second)
	removed, err := c.repo.RemoveBlock(ctx, touched, func() error { t.Fatal("a block touched since it was read must stay"); return nil })
	require.NoError(t, err)
	require.False(t, removed)
	removed, err = c.repo.RemoveBlock(ctx, stored[0], func() error { return nil })
	require.NoError(t, err)
	require.True(t, removed)

	c.stage("a2", "7", "s", now, nil, "hello")
	rows, err := c.repo.ClaimOutbox(ctx, 1, time.Minute)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	known := map[string]bool{sha: true}
	err = c.repo.CompleteOutbox(ctx, rows[0], []string{sha}, map[string]int{sha: 1}, known)
	require.ErrorIs(t, err, capture.ErrBlockGone)
	_, err = c.repo.Record(ctx, 1, "a2")
	require.ErrorIs(t, err, capture.ErrNotFound)
	require.NoError(t, c.repo.CompleteOutbox(ctx, rows[0], []string{sha}, map[string]int{sha: 1}, nil))
}

// An export reads each record from the bucket it was written to, writes to the
// current one, and counts a record whose prompt blocks are missing.
func TestExportReadsEachRecordsBucketPostgres(t *testing.T) {
	c := newCaptureStack(t)
	ctx, now := context.Background(), time.Now().UTC()
	c.stage("old", "7", "s1", now.Add(-time.Hour), nil, "kept in the platform bucket")
	c.stage("torn", "7", "s2", now.Add(-time.Hour), nil, "this block is lost")
	c.upload()
	verified := now
	require.NoError(t, c.repo.UpsertDestination(ctx, capture.Destination{OrganizationID: 1, Bucket: "own", Region: "r", AccessKeyID: "k", SecretCiphertext: "s", KeyID: "v1"}))
	require.NoError(t, c.repo.MarkDestinationVerified(ctx, 1, verified, nil))
	lost := capture.Hash(capture.Canonical(map[string]any{"role": "user", "content": "this block is lost"}))
	require.Contains(t, c.store.objects, capture.BlockKey("captures", 1, lost))
	delete(c.store.objects, capture.BlockKey("captures", 1, lost))

	e := capture.Export{ID: "cex_buckets", OrganizationID: 1, Format: capture.FormatNative, State: "queued", StorageProvider: capture.DestinationOrg, Scope: capture.ExportScopeOrg,
		Request: capture.ExportRequest{Format: capture.FormatNative, From: now.Add(-2 * time.Hour), To: now, Media: "ref"}}
	require.NoError(t, c.repo.CreateExport(ctx, e))
	require.True(t, capture.NewExporter(c.svc, time.Second, zerolog.Nop()).RunOnce(ctx))
	done, err := c.repo.Export(ctx, 1, e.ID)
	require.NoError(t, err)
	require.Equal(t, "done", done.State, "%v", done.Error)
	require.Equal(t, 2, done.Sessions)
	require.Equal(t, 1, done.Skipped, "the record with a missing block is counted")
	dataset := c.org.text(t)
	require.Contains(t, dataset, "kept in the platform bucket")
	require.Contains(t, dataset, "$tokevo_missing_block")
}
