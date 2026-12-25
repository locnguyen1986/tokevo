package capture

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	SourceTokevo   = "tokevo"
	SourceLangfuse = "langfuse"
)

const (
	ImportRunning     = "running"
	ImportDone        = "done"
	ImportFailed      = "failed"
	ImportCancelled   = "cancelled"
	ImportInterrupted = "interrupted"
)

const (
	MaxImportRecords    = 100_000
	MaxImportsAtOnce    = 4
	previewPages        = 10
	previewPageRows     = 1000
	previewBudget       = 25 * time.Second
	importListLimit     = 20
	importStaleAfter    = 2 * time.Minute
	importHeartbeat     = 15 * time.Second
	maxLangfuseKeyBytes = 512
)

var (
	ErrImportInProgress = errors.New("capture: an import is already running for this organization")
	ErrImportsBusy      = errors.New("capture: too many imports are running on this server; try again later")
)

type LangfuseAccess struct {
	BaseURL   string `json:"base_url"`
	PublicKey string `json:"-"`
	ProjectID string `json:"-"`
	SecretKey string `json:"-"`
}

func (a LangfuseAccess) String() string   { return "langfuse at " + a.BaseURL }
func (a LangfuseAccess) GoString() string { return a.String() }

type LangfuseQuery struct {
	From, To time.Time
	Cursor   string
	Limit    int
	Fields   string
}

type LangfusePage struct {
	Rows       []LangfuseObservation
	Unreadable int
	Cursor     string
}

type LangfuseReader interface {
	Observations(ctx context.Context, access LangfuseAccess, q LangfuseQuery) (LangfusePage, error)
}

const (
	LangfuseBlocked     = "blocked_address"
	LangfuseRedirected  = "redirected"
	LangfuseRefused     = "bad_credentials"
	LangfuseUnsupported = "unsupported_version"
	LangfuseLimited     = "rate_limited"
	LangfuseTooLarge    = "too_large"
	LangfuseUnavailable = "unavailable"
	LangfuseBadAnswer   = "bad_answer"

	importCaptureOff  = "capture_off"
	importStorage     = "storage_unavailable"
	importStalled     = "storage_stalled"
	importInternal    = "internal"
	importTooLong     = "too_long"
	importInterrupted = "interrupted"
)

var importMessages = map[string]string{
	LangfuseBlocked:     "Tokevo may not connect to this address. Use a public https address, or ask the platform operator to allow private addresses.",
	LangfuseRedirected:  "The address answered with a redirect, and Tokevo does not send the key on. Enter the final address.",
	LangfuseRefused:     "Langfuse refused the key. Check the key, and that it belongs to this address.",
	LangfuseUnsupported: "This address has no Langfuse observations API version 2. The import needs Langfuse Cloud or self-hosted Langfuse 4 or later. Enter the address without a project path.",
	LangfuseLimited:     "Langfuse is limiting requests. Try again later.",
	LangfuseTooLarge:    "Langfuse's answer is too large to read.",
	LangfuseUnavailable: "Langfuse did not answer. Check the address and try again.",
	LangfuseBadAnswer:   "The address did not answer like Langfuse. Check the address.",
	importCaptureOff:    "Data capture was turned off while the import was running.",
	importStorage:       "The capture storage is not available.",
	importStalled:       "The capture storage stopped accepting records. Check the destination and start the import again.",
	importInternal:      "The import failed inside Tokevo. Start it again; stored calls are skipped.",
	importTooLong:       "The import ran for too long. Choose a shorter range.",
	importInterrupted:   "Tokevo restarted while the import was running, and the key was only in memory. Start the import again; stored calls are skipped.",
}

type LangfuseError struct {
	Code       string
	RetryAfter time.Duration
}

func (e *LangfuseError) Error() string { return importMessages[e.Code] }

func langfuseCode(err error) string {
	var le *LangfuseError
	if errors.As(err, &le) {
		return le.Code
	}
	return importInternal
}

type ImportCounts struct {
	Imported          int  `json:"imported"`
	AlreadyStored     int  `json:"already_stored"`
	ContentTooLarge   int  `json:"content_too_large"`
	SkippedRetention  int  `json:"skipped_retention"`
	SkippedUnreadable int  `json:"skipped_unreadable"`
	LimitReached      bool `json:"limit_reached"`
}

type Import struct {
	ID             string    `json:"id"`
	OrganizationID uint      `json:"organization_id"`
	Source         string    `json:"source"`
	BaseURL        string    `json:"base_url"`
	From           time.Time `json:"from"`
	To             time.Time `json:"to"`
	ReadFrom       time.Time `json:"read_from"`
	State          string    `json:"state"`
	ImportCounts
	ErrorCode      string     `json:"error_code,omitempty"`
	Error          string     `json:"error,omitempty"`
	CreatedBy      *uint      `json:"created_by,omitempty"`
	CreatedByEmail string     `json:"created_by_email,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	WaitingUntil   *time.Time `json:"waiting_until,omitempty"`
	FinishedAt     *time.Time `json:"finished_at,omitempty"`
}

func (i Import) described() Import {
	i.Error = importMessages[i.ErrorCode]
	return i
}

type ImportRequest struct {
	Access   LangfuseAccess
	From, To time.Time
}

type ImportPreview struct {
	From            time.Time `json:"from"`
	To              time.Time `json:"to"`
	ReadFrom        time.Time `json:"read_from"`
	Count           int       `json:"count"`
	CountComplete   bool      `json:"count_complete"`
	Expired         int       `json:"expired"`
	ExpiredComplete bool      `json:"expired_complete"`
	RetentionDays   int       `json:"retention_days"`
	Mode            Mode      `json:"mode"`
	Redact          bool      `json:"redact"`
	MaxRecords      int       `json:"max_records"`
}

type ImportRepository interface {
	CreateImport(ctx context.Context, i Import) (bool, error)
	Imports(ctx context.Context, orgID uint, limit int) ([]Import, error)
	Import(ctx context.Context, orgID uint, id string) (Import, error)
	InterruptStaleImports(ctx context.Context, orgID uint, silentFor time.Duration) error
	TouchImport(ctx context.Context, id string) (bool, error)
	SaveImportProgress(ctx context.Context, id string, c ImportCounts, waitingUntil *time.Time) error
	FinishImport(ctx context.Context, id, state, errorCode string) (bool, error)
	StoredExecutions(ctx context.Context, orgID uint, ids []string) (map[string]bool, error)
	StagedCount(ctx context.Context, orgID uint) (int64, error)
}

var langfusePath = regexp.MustCompile(`^(/[A-Za-z0-9_~-][A-Za-z0-9._~-]*)*$`)

func NormalizeLangfuseURL(raw string, allowPrivate bool) (string, error) {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	u, err := url.Parse(raw)
	if raw == "" || err != nil || u.Host == "" {
		return "", invalid("the Langfuse address must be a URL such as https://cloud.langfuse.com")
	}
	path := strings.TrimRight(strings.TrimSuffix(u.Path, "/api/public"), "/")
	if !langfusePath.MatchString(path) || u.RawPath != "" {
		return "", invalid("the Langfuse address has a path that cannot be used")
	}
	u.Path = ""
	if err := ValidateEndpoint(u.String(), allowPrivate); err != nil {
		return "", invalid(strings.Replace(err.Error(), "endpoint", "the Langfuse address", 1))
	}
	u.Path = path
	return u.String(), nil
}

func validLangfuseKey(v string) bool {
	if v == "" || len(v) > maxLangfuseKeyBytes {
		return false
	}
	for _, c := range []byte(v) {
		if c <= ' ' || c > '~' {
			return false
		}
	}
	return true
}

func (r ImportRequest) normalize(now time.Time, allowPrivate bool) (ImportRequest, error) {
	base, err := NormalizeLangfuseURL(r.Access.BaseURL, allowPrivate)
	if err != nil {
		return r, err
	}
	a := LangfuseAccess{BaseURL: base, PublicKey: strings.TrimSpace(r.Access.PublicKey),
		ProjectID: strings.TrimSpace(r.Access.ProjectID), SecretKey: strings.TrimSpace(r.Access.SecretKey)}
	if (a.PublicKey == "") == (a.ProjectID == "") {
		return r, invalid("send either public_key or project_id")
	}
	if !validLangfuseKey(a.PublicKey+a.ProjectID) || strings.Contains(a.PublicKey, ":") || !validLangfuseKey(a.SecretKey) {
		return r, invalid("the Langfuse key is missing or has characters a key cannot have")
	}
	r.Access = a
	r.From, r.To = r.From.UTC(), r.To.UTC()
	if r.To.After(now) {
		r.To = now
	}
	if r.From.IsZero() || !r.To.After(r.From) {
		return r, invalid("from and to are required, and to must be after from")
	}
	return r, nil
}

func (r ImportRequest) readFrom(now time.Time, retentionDays int) time.Time {
	oldest := now.AddDate(0, 0, -retentionDays)
	switch {
	case oldest.Before(r.From):
		return r.From
	case oldest.After(r.To):
		return r.To
	}
	return oldest
}

var importNamespace = uuid.MustParse("8e1c6c0e-6d1b-4f0a-9d7e-2f1f4f0c7a14")

func langfuseExecutionID(orgID uint, o LangfuseObservation) string {
	return uuid.NewSHA1(importNamespace, []byte(fmt.Sprintf("%d\x00%s\x00%s\x00%s", orgID, SourceLangfuse, o.ProjectID, o.ID))).String()
}
