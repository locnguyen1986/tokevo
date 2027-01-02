package captureadmin

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"tokevo/core/internal/domain/content/capture"
)

type importRepo struct {
	handlerRepo
	capture.ImportRepository
	running bool
	created capture.Import
}

func (r *importRepo) GetSettings(_ context.Context, orgID uint) (capture.Settings, error) {
	s := capture.DefaultSettings(orgID)
	s.Mode, s.RetentionDays = capture.ModeFull, 90
	return s, nil
}
func (r *importRepo) CreateImport(_ context.Context, i capture.Import) (bool, error) {
	r.created = i
	return !r.running, nil
}
func (r *importRepo) InterruptStaleImports(context.Context, uint, time.Duration) error { return nil }
func (r *importRepo) Import(context.Context, uint, string) (capture.Import, error) {
	return capture.Import{}, capture.ErrNotFound
}

type refusingLangfuse struct{ err error }

func (l refusingLangfuse) Observations(context.Context, capture.LangfuseAccess, capture.LangfuseQuery) (capture.LangfusePage, error) {
	return capture.LangfusePage{}, l.err
}

type captureOn struct{}

func (captureOn) FeatureEnabled(context.Context, uint, string) (bool, error) { return true, nil }

func importHandler(repo *importRepo, answer error) (*Handler, *auditLog) {
	svc := capture.NewService(capture.Config{Enabled: true}, repo, captureOn{}, handlerFactory{&handlerStore{}}, handlerCipher{}, zerolog.Nop())
	h := NewHandler(svc, capture.NewImporter(svc, refusingLangfuse{answer}, zerolog.Nop()), nil, nil, nil)
	log := &auditLog{}
	h.observe = log.add
	return h, log
}

const importBody = `{"base_url":"https://cloud.langfuse.com","public_key":"pk-lf-1","secret_key":"sk-lf-secret","from":"2026-01-01T00:00:00Z","to":"2026-01-02T00:00:00Z"}`

func TestImportAnswersAndAuditCarryNoKey(t *testing.T) {
	h, log := importHandler(&importRepo{}, &capture.LangfuseError{Code: capture.LangfuseLimited, RetryAfter: 30 * time.Second})
	for name, handle := range map[string]gin.HandlerFunc{"preview": h.PreviewImport, "create": h.CreateImport} {
		w := call(t, handle, 5, importBody)
		if name == "preview" {
			require.Equal(t, http.StatusOK, w.Code, "the range is past retention, so only the calls left out are counted")
			continue
		}
		require.Equal(t, http.StatusUnprocessableEntity, w.Code)
		require.Equal(t, "30", w.Header().Get("Retry-After"))
		require.Contains(t, w.Body.String(), `"code":"rate_limited"`)
	}
	entries := log.take()
	require.Len(t, entries, 2)
	raw, err := json.Marshal(entries)
	require.NoError(t, err)
	require.Contains(t, string(raw), "https://cloud.langfuse.com")
	for _, secret := range []string{"sk-lf-secret", "pk-lf-1"} {
		require.NotContains(t, string(raw), secret)
	}
}

func TestImportRefusals(t *testing.T) {
	repo := &importRepo{running: true}
	h, _ := importHandler(repo, nil)
	require.Equal(t, http.StatusForbidden, call(t, h.CreateImport, 0, importBody).Code)
	require.Equal(t, http.StatusBadRequest, call(t, h.CreateImport, 5, `{`).Code)
	require.Equal(t, http.StatusNotFound, call(t, h.CancelImport, 5, "").Code)
	w := call(t, h.CreateImport, 5, importBody)
	require.Equal(t, http.StatusConflict, w.Code)
	require.Contains(t, w.Body.String(), "import_in_progress")

	private := `{"base_url":"https://127.0.0.1","public_key":"pk-lf-1","secret_key":"sk-lf-secret","from":"2026-01-01T00:00:00Z","to":"2026-01-02T00:00:00Z"}`
	repo.created = capture.Import{}
	w = call(t, h.CreateImport, 5, private)
	require.Equal(t, http.StatusBadRequest, w.Code)
	require.NotContains(t, w.Body.String(), "sk-lf-secret")
	require.Empty(t, repo.created.ID)
}
