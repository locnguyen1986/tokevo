package capture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

type importRepo struct {
	Repository
	mu       sync.Mutex
	settings Settings
	imports  map[string]Import
	rows     map[string]Built
	waits    int
	full     bool
}

func newImportRepo() *importRepo {
	s := DefaultSettings(1)
	s.Mode, s.RetentionDays = ModeFull, 30
	return &importRepo{settings: s, imports: map[string]Import{}, rows: map[string]Built{}}
}

func (r *importRepo) GetSettings(context.Context, uint) (Settings, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.settings, nil
}
func (r *importRepo) GetDestination(context.Context, uint) (Destination, error) {
	return Destination{}, ErrNotFound
}
func (r *importRepo) InsertOutbox(_ context.Context, rows []Built) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, b := range rows {
		r.rows[b.ExecutionID] = b
	}
	return nil
}
func (r *importRepo) CreateImport(_ context.Context, i Import) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, other := range r.imports {
		if other.State == ImportRunning {
			return false, nil
		}
	}
	r.imports[i.ID] = i
	return true, nil
}
func (r *importRepo) Imports(context.Context, uint, int) ([]Import, error) { return nil, nil }
func (r *importRepo) Import(_ context.Context, _ uint, id string) (Import, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if i, ok := r.imports[id]; ok {
		return i, nil
	}
	return Import{}, ErrNotFound
}
func (r *importRepo) InterruptStaleImports(context.Context, uint, time.Duration) error { return nil }
func (r *importRepo) TouchImport(context.Context, string) (bool, error)                { return true, nil }
func (r *importRepo) SaveImportProgress(_ context.Context, id string, c ImportCounts, until *time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	i := r.imports[id]
	i.ImportCounts, i.WaitingUntil = c, until
	if until != nil {
		r.waits++
	}
	r.imports[id] = i
	return nil
}
func (r *importRepo) FinishImport(_ context.Context, id, state, code string) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	i := r.imports[id]
	if i.State != ImportRunning {
		return false, nil
	}
	i.State, i.ErrorCode = state, code
	r.imports[id] = i
	return true, nil
}
func (r *importRepo) StoredExecutions(_ context.Context, _ uint, ids []string) (map[string]bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := map[string]bool{}
	for _, id := range ids {
		if _, ok := r.rows[id]; ok {
			out[id] = true
		}
	}
	return out, nil
}
func (r *importRepo) StagedCount(context.Context, uint) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.full {
		return importStagedMax, nil
	}
	return 0, nil
}

type answers func(n int, q LangfuseQuery) (LangfusePage, error)

type scriptedLangfuse struct {
	mu     sync.Mutex
	asked  []LangfuseQuery
	answer answers
}

func (s *scriptedLangfuse) Observations(ctx context.Context, _ LangfuseAccess, q LangfuseQuery) (LangfusePage, error) {
	s.mu.Lock()
	if q.Limit == 1 && q.Fields == importFieldsCore {
		s.mu.Unlock()
		return LangfusePage{}, nil
	}
	s.asked = append(s.asked, q)
	n := len(s.asked)
	s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return LangfusePage{}, err
	}
	return s.answer(n, q)
}

var importNow = time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

func generation(id string, at time.Time) LangfuseObservation {
	return LangfuseObservation{ID: id, TraceID: "t1", ProjectID: "p1", Type: langfuseGeneration, Model: "some-model", StartTime: at,
		EndTime: at.Add(time.Second), Input: json.RawMessage(`"question ` + id + `"`), Output: json.RawMessage(`"answer"`)}
}

func importerWith(repo *importRepo, answer answers) (*Importer, *scriptedLangfuse, *[]time.Duration) {
	src := &scriptedLangfuse{answer: answer}
	svc := NewService(Config{Enabled: true}, repo, featuresOn{}, reviewFactory{platform: newReviewStore()}, nil, zerolog.Nop())
	m := NewImporter(svc, src, zerolog.Nop())
	slept := &[]time.Duration{}
	m.now = func() time.Time { return importNow }
	m.sleep = func(ctx context.Context, d time.Duration) error {
		*slept = append(*slept, d)
		return ctx.Err()
	}
	return m, src, slept
}

func langfuseRequest(days int) ImportRequest {
	return ImportRequest{From: importNow.AddDate(0, 0, -days), To: importNow,
		Access: LangfuseAccess{BaseURL: "https://cloud.langfuse.com", PublicKey: "pk-lf-1", SecretKey: "sk-lf-secret"}}
}

func finished(t *testing.T, m *Importer, repo *importRepo, req ImportRequest) Import {
	t.Helper()
	i, err := m.Create(context.Background(), 1, nil, req)
	require.NoError(t, err)
	m.wg.Wait()
	require.Empty(t, m.running, "nothing keeps the key once the import has ended")
	got, err := m.Get(context.Background(), 1, i.ID)
	require.NoError(t, err)
	return got
}

func TestImportFollowsTheCursorThroughAnEmptyPageAndStoresOnce(t *testing.T) {
	repo := newImportRepo()
	at := importNow.Add(-time.Hour)
	script := func(n int, q LangfuseQuery) (LangfusePage, error) {
		switch q.Cursor {
		case "":
			return LangfusePage{Rows: []LangfuseObservation{generation("a", at), generation("a", at)}, Cursor: "1"}, nil
		case "1":
			return LangfusePage{Cursor: "2"}, nil
		}
		return LangfusePage{Rows: []LangfuseObservation{generation("b", at)}, Unreadable: 1}, nil
	}
	m, src, _ := importerWith(repo, script)
	got := finished(t, m, repo, langfuseRequest(2))
	require.Equal(t, ImportDone, got.State)
	require.Equal(t, ImportCounts{Imported: 2, AlreadyStored: 1, SkippedUnreadable: 1}, got.ImportCounts)
	require.Len(t, src.asked, 3)
	for _, b := range repo.rows {
		require.Equal(t, SourceLangfuse, b.Index.Source)
		require.Empty(t, b.Index.UserID)
		require.Equal(t, at.Add(time.Second), b.Index.CreatedAt)
		require.Contains(t, b.Index.PreviewText, "question")
	}
	again := finished(t, m, repo, langfuseRequest(2))
	require.Zero(t, again.Imported)
	require.Equal(t, 3, again.AlreadyStored)
	require.Len(t, repo.rows, 2)
}

func TestImportWaitsAsLongAsLangfuseSays(t *testing.T) {
	repo := newImportRepo()
	m, _, slept := importerWith(repo, func(n int, _ LangfuseQuery) (LangfusePage, error) {
		if n == 1 {
			return LangfusePage{}, &LangfuseError{Code: LangfuseLimited, RetryAfter: 42 * time.Second}
		}
		return LangfusePage{Rows: []LangfuseObservation{generation("a", importNow.Add(-time.Hour))}}, nil
	})
	got := finished(t, m, repo, langfuseRequest(2))
	require.Equal(t, 1, got.Imported)
	require.Equal(t, []time.Duration{42 * time.Second}, *slept)
	require.Equal(t, 1, repo.waits)
	require.Nil(t, got.WaitingUntil)

	m, _, _ = importerWith(repo, func(int, LangfuseQuery) (LangfusePage, error) {
		return LangfusePage{}, &LangfuseError{Code: LangfuseLimited, RetryAfter: time.Hour}
	})
	got = finished(t, m, repo, langfuseRequest(2))
	require.Equal(t, ImportFailed, got.State)
	require.Equal(t, LangfuseLimited, got.ErrorCode)
	require.NotEmpty(t, got.Error)
}

func TestImportHalvesThePageAndKeepsTheRecordWithoutText(t *testing.T) {
	repo := newImportRepo()
	m, src, _ := importerWith(repo, func(_ int, q LangfuseQuery) (LangfusePage, error) {
		if strings.Contains(q.Fields, "io") {
			return LangfusePage{}, &LangfuseError{Code: LangfuseTooLarge}
		}
		return LangfusePage{Rows: []LangfuseObservation{generation("huge", importNow.Add(-time.Hour))}}, nil
	})
	got := finished(t, m, repo, langfuseRequest(2))
	require.Equal(t, ImportCounts{Imported: 1, ContentTooLarge: 1}, got.ImportCounts)
	limits := []int{}
	for _, q := range src.asked {
		limits = append(limits, q.Limit)
	}
	require.Equal(t, []int{100, 50, 25, 12, 6, 3, 1, 1}, limits)
	for _, b := range repo.rows {
		require.True(t, b.Index.ContentOmitted)
		require.Empty(t, b.Index.PreviewText)
	}
}

func TestImportNeverReadsPastRetention(t *testing.T) {
	repo := newImportRepo()
	oldest := importNow.AddDate(0, 0, -30)
	m, src, _ := importerWith(repo, func(_ int, q LangfuseQuery) (LangfusePage, error) {
		if !q.From.Before(oldest) {
			return LangfusePage{Rows: []LangfuseObservation{generation("old", oldest.Add(-time.Minute)), generation("new", oldest.Add(time.Hour))}}, nil
		}
		return LangfusePage{Rows: make([]LangfuseObservation, 7)}, nil
	})
	p, err := m.Preview(context.Background(), 1, langfuseRequest(90))
	require.NoError(t, err)
	require.Equal(t, oldest, p.ReadFrom)
	require.Equal(t, 2, p.Count)
	require.Equal(t, 7, p.Expired)
	require.True(t, p.CountComplete && p.ExpiredComplete)
	require.Equal(t, 30, p.RetentionDays)

	src.asked = nil
	got := finished(t, m, repo, langfuseRequest(90))
	require.Equal(t, oldest, src.asked[0].From)
	require.Equal(t, ImportCounts{Imported: 1, SkippedRetention: 1}, got.ImportCounts)
}

func TestPreviewStopsAtItsLimit(t *testing.T) {
	m, src, _ := importerWith(newImportRepo(), func(n int, _ LangfuseQuery) (LangfusePage, error) {
		return LangfusePage{Rows: make([]LangfuseObservation, 5), Cursor: fmt.Sprint(n)}, nil
	})
	p, err := m.Preview(context.Background(), 1, langfuseRequest(2))
	require.NoError(t, err)
	require.False(t, p.CountComplete)
	require.Equal(t, 5*previewPages, p.Count)
	require.Len(t, src.asked, previewPages)
}

func TestImportStopsWhenCancelledOrWhenTheServerStops(t *testing.T) {
	for _, shutdown := range []bool{false, true} {
		repo := newImportRepo()
		reading := make(chan struct{})
		m, _, _ := importerWith(repo, func(int, LangfuseQuery) (LangfusePage, error) { return LangfusePage{}, nil })
		m.reader = blockingLangfuse{reading}
		i, err := m.Create(context.Background(), 1, nil, langfuseRequest(2))
		require.NoError(t, err)
		_, err = m.Create(context.Background(), 1, nil, langfuseRequest(2))
		require.ErrorIs(t, err, ErrImportInProgress)
		<-reading
		if shutdown {
			m.Stop()
			_, err = m.Create(context.Background(), 1, nil, langfuseRequest(2))
			require.ErrorIs(t, err, ErrImportsBusy)
		} else {
			_, err = m.Cancel(context.Background(), 1, i.ID)
			require.NoError(t, err)
			m.wg.Wait()
		}
		require.Empty(t, m.running)
		got, _ := m.Get(context.Background(), 1, i.ID)
		require.Equal(t, map[bool]string{false: ImportCancelled, true: ImportInterrupted}[shutdown], got.State)
		require.Empty(t, repo.rows)
	}
}

type blockingLangfuse struct{ reading chan struct{} }

func (b blockingLangfuse) Observations(ctx context.Context, _ LangfuseAccess, q LangfuseQuery) (LangfusePage, error) {
	if q.Fields == importFieldsCore {
		return LangfusePage{}, nil
	}
	close(b.reading)
	<-ctx.Done()
	return LangfusePage{}, &LangfuseError{Code: LangfuseUnavailable}
}

func TestImportFailsForAReasonItCanName(t *testing.T) {
	loop := func(int, LangfuseQuery) (LangfusePage, error) { return LangfusePage{Cursor: "same"}, nil }
	for name, tc := range map[string]struct {
		answer answers
		change func(*importRepo)
		code   string
	}{
		"a cursor that never moves": {answer: loop, code: LangfuseBadAnswer},
		"an address that stops answering": {code: LangfuseUnavailable, answer: func(int, LangfuseQuery) (LangfusePage, error) {
			return LangfusePage{}, &LangfuseError{Code: LangfuseUnavailable}
		}},
		"an unknown error": {code: importInternal, answer: func(int, LangfuseQuery) (LangfusePage, error) {
			return LangfusePage{}, errors.New("x")
		}},
		"a panic":                  {code: importInternal, answer: func(int, LangfuseQuery) (LangfusePage, error) { panic("x") }},
		"a bucket that is stalled": {code: importStalled, answer: loop, change: func(r *importRepo) { r.full = true }},
	} {
		repo := newImportRepo()
		if tc.change != nil {
			tc.change(repo)
		}
		m, _, _ := importerWith(repo, tc.answer)
		got := finished(t, m, repo, langfuseRequest(2))
		require.Equal(t, ImportFailed, got.State, name)
		require.Equal(t, tc.code, got.ErrorCode, name)
		require.NotEmpty(t, got.Error, name)
	}
}

func TestImportStopsWhenCaptureIsTurnedOff(t *testing.T) {
	repo := newImportRepo()
	m, _, _ := importerWith(repo, func(n int, _ LangfuseQuery) (LangfusePage, error) {
		repo.mu.Lock()
		repo.settings.Mode = ModeOff
		repo.mu.Unlock()
		return LangfusePage{Cursor: fmt.Sprint(n)}, nil
	})
	require.Equal(t, importCaptureOff, finished(t, m, repo, langfuseRequest(2)).ErrorCode)
	_, err := m.Create(context.Background(), 1, nil, langfuseRequest(2))
	require.ErrorIs(t, err, ErrInvalid)
}

func TestMetadataOnlyImportNeverAsksForText(t *testing.T) {
	repo := newImportRepo()
	repo.settings.Mode = ModeMetadataOnly
	m, src, _ := importerWith(repo, func(int, LangfuseQuery) (LangfusePage, error) {
		return LangfusePage{Rows: []LangfuseObservation{generation("a", importNow.Add(-time.Hour))}}, nil
	})
	require.Equal(t, 1, finished(t, m, repo, langfuseRequest(2)).Imported)
	require.NotContains(t, src.asked[0].Fields, "io")
	for _, b := range repo.rows {
		raw, err := Gunzip(b.Payload)
		require.NoError(t, err)
		require.NotContains(t, string(raw), "question")
		require.True(t, b.Index.ContentOmitted)
	}
}

func TestImportRequestValidation(t *testing.T) {
	for _, bad := range []string{"", "cloud.langfuse.com", "http://cloud.langfuse.com", "https://127.0.0.1", "https://10.0.0.8", "https://localhost",
		"https://[::1]", "https://langfuse", "https://metadata.google.internal", "https://user:pw@cloud.langfuse.com", "https://cloud.langfuse.com?x=1",
		"https://cloud.langfuse.com/../x", "https://cloud.langfuse.com/%2e%2e/x", "ftp://cloud.langfuse.com"} {
		_, err := NormalizeLangfuseURL(bad, false)
		require.ErrorIs(t, err, ErrInvalid, bad)
	}
	for in, want := range map[string]string{" https://cloud.langfuse.com/ ": "https://cloud.langfuse.com",
		"https://example.com/langfuse/api/public": "https://example.com/langfuse"} {
		got, err := NormalizeLangfuseURL(in, false)
		require.NoError(t, err)
		require.Equal(t, want, got)
	}
	_, err := NormalizeLangfuseURL("http://langfuse:3000", true)
	require.NoError(t, err)
	_, err = NormalizeLangfuseURL("http://169.254.169.254", true)
	require.ErrorIs(t, err, ErrInvalid)

	for name, change := range map[string]func(*ImportRequest){
		"no secret":   func(r *ImportRequest) { r.Access.SecretKey = "" },
		"a new line":  func(r *ImportRequest) { r.Access.SecretKey = "a\r\nX: y" },
		"both ids":    func(r *ImportRequest) { r.Access.ProjectID = "p" },
		"no id":       func(r *ImportRequest) { r.Access.PublicKey = "" },
		"no range":    func(r *ImportRequest) { r.From = time.Time{} },
		"a backwards": func(r *ImportRequest) { r.To = r.From },
	} {
		r := langfuseRequest(2)
		change(&r)
		_, err := r.normalize(importNow, false)
		require.ErrorIs(t, err, ErrInvalid, name)
	}
	a := langfuseRequest(2).Access
	encoded, err := json.Marshal(a)
	require.NoError(t, err)
	require.NotContains(t, fmt.Sprintf("%v %+v %#v %s", a, a, a, encoded), "sk-lf-secret")
}
