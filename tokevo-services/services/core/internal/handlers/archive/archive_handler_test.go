package archive

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"tokevo/core/internal/application/audit"
	"tokevo/core/internal/domain"
	"tokevo/core/internal/domain/archive"
)

type records struct{ archive.Repository }

func (records) List(context.Context, archive.ArchiveFilter) ([]archive.ArchiveRecord, int64, error) {
	return nil, 0, nil
}

func (records) GetByRequestID(_ context.Context, id string) (*archive.ArchiveRecord, error) {
	return &archive.ArchiveRecord{RequestID: id, UserID: "7", S3Key: "k"}, nil
}

type urls struct{}

func (urls) Upload(context.Context, string, io.Reader, int64, string) error { return nil }
func (urls) Download(context.Context, string) (io.ReadCloser, error)        { return nil, nil }
func (urls) GeneratePresignedURL(context.Context, string) (string, error) {
	return "https://s3.example/k", nil
}

type auditRows struct{ rows []audit.AdminAuditEntry }

func (a *auditRows) Log(_ context.Context, e audit.AdminAuditEntry) { a.rows = append(a.rows, e) }

func archiveRouter() (*gin.Engine, *auditRows) {
	gin.SetMode(gin.TestMode)
	log := &auditRows{}
	h := &ArchiveHandler{service: archive.NewService(records{}, urls{}, archive.ServiceConfig{}, zerolog.Nop()), audit: log, log: zerolog.Nop()}
	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set("principal", domain.Principal{ID: "3", Email: "op@example.com"}) })
	r.GET("/archives", h.List)
	r.GET("/archives/:request_id", h.Get)
	r.GET("/archives/:request_id/payload", h.GetPayloadURL)
	return r, log
}

func get(r *gin.Engine, path string) int {
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec.Code
}

func TestEveryArchiveReadIsAudited(t *testing.T) {
	r, log := archiveRouter()
	for path, action := range map[string]string{
		"/archives": "list_archives", "/archives/req_1": "read_archive", "/archives/req_1/payload": "read_archive_payload",
	} {
		log.rows = nil
		require.Equal(t, http.StatusOK, get(r, path+"?reason=Ticket+4711"))
		require.Len(t, log.rows, 1, path)
		require.Equal(t, action, log.rows[0].Action)
		require.Equal(t, "3", log.rows[0].AdminUserID)
		payload, ok := log.rows[0].Payload.(gin.H)
		require.True(t, ok)
		require.Equal(t, "Ticket 4711", payload["reason"])
	}
}

func TestMalformedArchiveDatesAreRefused(t *testing.T) {
	r, _ := archiveRouter()
	require.Equal(t, http.StatusBadRequest, get(r, "/archives?reason=x&start_date=2026-01-01"))
	require.Equal(t, http.StatusBadRequest, get(r, "/archives?reason=x&end_date=soon"))
}

func TestAnArchiveReadNeedsAReason(t *testing.T) {
	r, log := archiveRouter()
	for _, path := range []string{"/archives", "/archives/req_1", "/archives/req_1/payload"} {
		for _, reason := range []string{"", "?reason=", "?reason=%20%20", "?reason=" + strings.Repeat("a", maxReason+1)} {
			require.Equal(t, http.StatusBadRequest, get(r, path+reason), path+reason)
		}
	}
	require.Empty(t, log.rows)
}
