package captureadmin

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"tokevo/contract"
	"tokevo/core/internal/application/audit"
	"tokevo/core/internal/domain/content/capture"
)

type failingReader struct{ r io.Reader }

func (f *failingReader) Read(p []byte) (int, error) {
	n, err := f.r.Read(p)
	if errors.Is(err, io.EOF) {
		return n, errors.New("read failed mid-way")
	}
	return n, err
}

type brokenStore struct{ *localLikeStore }

func (s brokenStore) Open(_ context.Context, k string) (io.ReadCloser, int64, error) {
	b, ok := s.objects[k]
	if !ok {
		return nil, 0, capture.ErrNotFound
	}
	if bytes.HasSuffix([]byte(k), []byte(".jsonl.gz")) {
		return io.NopCloser(&failingReader{bytes.NewReader(b)}), int64(2 * len(b)), nil
	}
	return io.NopCloser(bytes.NewReader(b)), int64(len(b)), nil
}

type brokenFactory struct{ store brokenStore }

func (f brokenFactory) Platform() capture.ObjectStore { return f.store }
func (f brokenFactory) ForDestination(context.Context, capture.Destination) (capture.ObjectStore, error) {
	return f.store, nil
}

func gzipped(t *testing.T, b []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	_, err := zw.Write(b)
	require.NoError(t, err)
	require.NoError(t, zw.Close())
	return buf.Bytes()
}

func streamServer(t *testing.T, objects map[string][]byte) *httptest.Server {
	srv, _ := streamServerAudited(t, objects)
	return srv
}

type auditLog struct {
	mu      sync.Mutex
	entries []audit.AdminAuditEntry
}

func (a *auditLog) add(e audit.AdminAuditEntry) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.entries = append(a.entries, e)
}

func (a *auditLog) take() []audit.AdminAuditEntry {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := a.entries
	a.entries = nil
	return out
}

func streamServerAudited(t *testing.T, objects map[string][]byte) (*httptest.Server, *auditLog) {
	t.Helper()
	repo := downloadFixture(t).svc.Repo().(*downloadRepo)
	repo.records[1]["exec_small"] = capture.Row{ExecutionID: "exec_small", StorageProvider: "platform", ObjectKey: "captures/org=1/small.json.gz"}
	ex := repo.exports[1]["cex_a"]
	files := append([]capture.ExportFile(nil), ex.Files...)
	for i := range files {
		if b, ok := objects[files[i].Key]; ok && strings.HasSuffix(files[i].Key, ".jsonl.gz") {
			files[i].Bytes = int64(2 * len(b))
		}
	}
	ex.Files = files
	repo.exports[1]["cex_a"] = ex
	store := brokenStore{&localLikeStore{objects: objects}}
	h := NewHandler(capture.NewService(capture.Config{Enabled: true}, repo, nil, brokenFactory{store}, nil, zerolog.Nop()), nil, nil, nil, nil)
	log := &auditLog{}
	h.observe = log.add
	gin.SetMode(gin.TestMode)
	e := gin.New()
	auth := func(c *gin.Context) { contract.SetAuthorizedRequest(c, contract.AuthorizedRequest{Principal: admin1}) }
	e.GET("/records/:executionId/raw", auth, h.RecordRaw)
	e.GET("/exports/:exportId/files/*fileName", auth, h.ExportFile)
	srv := httptest.NewServer(e)
	t.Cleanup(srv.Close)
	return srv, log
}

func fetch(t *testing.T, url string) (int, []byte, error) {
	t.Helper()
	resp, err := http.Get(url)
	require.NoError(t, err)
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	return resp.StatusCode, b, err
}

func TestServedDownloadFailuresAreNeverComplete(t *testing.T) {
	big := make([]byte, 512<<10)
	_, _ = rand.Read(big)
	gzBig := gzipped(t, big)
	gzSmall := gzipped(t, []byte(`{"request":{}}`))
	srv := streamServer(t, map[string][]byte{
		"captures/org=1/rec.json.gz":                            gzBig[:len(gzBig)/2],
		"captures/org=1/small.json.gz":                          gzSmall[:len(gzSmall)-6],
		"captures/org=1/exports/cex_a/data/part-00000.jsonl.gz": big,
	})

	status, body, err := fetch(t, srv.URL+"/records/exec_1/raw")
	require.Equal(t, http.StatusOK, status)
	require.ErrorIs(t, err, io.ErrUnexpectedEOF)
	require.Less(t, len(body), len(big))

	status, body, err = fetch(t, srv.URL+"/exports/cex_a/files/data/part-00000.jsonl.gz")
	require.Equal(t, http.StatusOK, status)
	require.ErrorIs(t, err, io.ErrUnexpectedEOF)
	require.LessOrEqual(t, len(body), len(big))

	status, body, err = fetch(t, srv.URL+"/records/exec_small/raw")
	require.NoError(t, err)
	require.Equal(t, http.StatusInternalServerError, status)
	require.Contains(t, string(body), "could not be read")
}

func TestDownloadAuditRecordsRealOutcome(t *testing.T) {
	big := make([]byte, 512<<10)
	_, _ = rand.Read(big)
	gzBig := gzipped(t, big)
	gzSmall := gzipped(t, []byte(`{"request":{}}`))
	srv, log := streamServerAudited(t, map[string][]byte{
		"captures/org=1/rec.json.gz":                            gzBig[:len(gzBig)/2],
		"captures/org=1/small.json.gz":                          gzSmall[:len(gzSmall)-6],
		"captures/org=1/exports/cex_a/data/part-00000.jsonl.gz": big,
		"captures/org=1/exports/cex_a/manifest.json":            []byte(`{"m":1}`),
	})
	one := func(url string) audit.AdminAuditEntry {
		t.Helper()
		_, _, _ = fetch(t, srv.URL+url)
		var entries []audit.AdminAuditEntry
		require.Eventually(t, func() bool { entries = append(entries, log.take()...); return len(entries) > 0 }, 5*time.Second, 10*time.Millisecond)
		require.Len(t, entries, 1, url)
		return entries[0]
	}

	e := one("/exports/cex_a/files/manifest.json")
	require.Equal(t, http.StatusOK, e.StatusCode)
	require.NoError(t, e.Error)
	require.Equal(t, "complete", e.Payload.(gin.H)["outcome"])

	e = one("/records/exec_small/raw")
	require.Equal(t, http.StatusInternalServerError, e.StatusCode)
	require.Error(t, e.Error)
	require.Equal(t, "failed", e.Payload.(gin.H)["outcome"])

	for _, url := range []string{"/records/exec_1/raw", "/exports/cex_a/files/data/part-00000.jsonl.gz"} {
		e = one(url)
		require.Error(t, e.Error, url)
		require.Equal(t, "aborted", e.Payload.(gin.H)["outcome"], url)
	}

	e = one("/exports/cex_a/files/nope.json")
	require.Equal(t, http.StatusNotFound, e.StatusCode)
}

type shortStore struct{ *localLikeStore }

func (s shortStore) Open(_ context.Context, k string) (io.ReadCloser, int64, error) {
	b, ok := s.objects[k]
	if !ok {
		return nil, 0, capture.ErrNotFound
	}
	return io.NopCloser(bytes.NewReader(b)), int64(len(b) + 100), nil
}

type shortFactory struct{ store shortStore }

func (f shortFactory) Platform() capture.ObjectStore { return f.store }
func (f shortFactory) ForDestination(context.Context, capture.Destination) (capture.ObjectStore, error) {
	return f.store, nil
}

func TestShortEOFIsNeverComplete(t *testing.T) {
	big := make([]byte, 512<<10)
	_, _ = rand.Read(big)
	repo := downloadFixture(t).svc.Repo().(*downloadRepo)
	ex := repo.exports[1]["cex_a"]
	files := append([]capture.ExportFile(nil), ex.Files...)
	files[0].Bytes = int64(len(big) + 100)
	files[1].Bytes = 7 + 100
	ex.Files = files
	repo.exports[1]["cex_a"] = ex
	store := shortStore{&localLikeStore{objects: map[string][]byte{
		"captures/org=1/exports/cex_a/data/part-00000.jsonl.gz": big,
		"captures/org=1/exports/cex_a/manifest.json":            []byte(`{"m":1}`),
	}}}
	h := NewHandler(capture.NewService(capture.Config{Enabled: true}, repo, nil, shortFactory{store}, nil, zerolog.Nop()), nil, nil, nil, nil)
	log := &auditLog{}
	h.observe = log.add
	gin.SetMode(gin.TestMode)
	e := gin.New()
	e.GET("/exports/:exportId/files/*fileName", func(c *gin.Context) {
		contract.SetAuthorizedRequest(c, contract.AuthorizedRequest{Principal: admin1})
	}, h.ExportFile)
	srv := httptest.NewServer(e)
	t.Cleanup(srv.Close)

	status, _, err := fetch(t, srv.URL+"/exports/cex_a/files/manifest.json")
	require.NoError(t, err)
	require.Equal(t, http.StatusInternalServerError, status)
	entries := log.take()
	require.Len(t, entries, 1)
	require.Equal(t, "failed", entries[0].Payload.(gin.H)["outcome"])
	require.ErrorIs(t, entries[0].Error, io.ErrUnexpectedEOF)

	status, _, err = fetch(t, srv.URL+"/exports/cex_a/files/data/part-00000.jsonl.gz")
	require.Equal(t, http.StatusOK, status)
	require.ErrorIs(t, err, io.ErrUnexpectedEOF)
	require.Eventually(t, func() bool { entries = append(entries[:0], log.take()...); return len(entries) == 1 }, 5*time.Second, 10*time.Millisecond)
	require.Equal(t, "aborted", entries[0].Payload.(gin.H)["outcome"])
	require.ErrorIs(t, entries[0].Error, io.ErrUnexpectedEOF)
}
