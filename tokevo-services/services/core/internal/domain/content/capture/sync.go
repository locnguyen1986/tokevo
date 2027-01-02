package capture

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	SyncOn     = "on"
	SyncPaused = "paused"

	SyncFull    = "full"
	SyncFigures = "figures"

	SyncNames = "names"
	SyncCodes = "codes"
)

const (
	syncUnreadable = "record_unreadable"
	syncSecret     = "secret_unavailable"
	syncStorage    = "storage_unavailable"
)

var syncMessages = map[string]string{
	LangfuseBlocked:     "Tokevo may not connect to this address. Use a public https address, or ask the platform operator to allow private addresses.",
	LangfuseRedirected:  "The address answered with a redirect, and Tokevo does not send the key on. Enter the final address.",
	LangfuseRefused:     "Langfuse refused the key. Check the key, and that it belongs to this address.",
	LangfuseUnsupported: "This address does not accept traces over OpenTelemetry. The sync needs Langfuse Cloud or self-hosted Langfuse 3.22 or later. Enter the address without a project path.",
	LangfuseLimited:     "Langfuse is limiting requests. Tokevo waits and tries again.",
	LangfuseTooLarge:    "The call is larger than Langfuse accepts.",
	LangfuseUnavailable: "Langfuse did not answer. Tokevo tries again.",
	LangfuseBadAnswer:   "Langfuse did not accept the data.",
	syncUnreadable:      "The captured record could not be read.",
	syncSecret:          "The Langfuse key could not be decrypted. Enter it again.",
	syncStorage:         "The capture storage is not available. Tokevo tries again.",
}

type SyncError struct{ Code string }

func (e *SyncError) Error() string { return syncMessages[e.Code] }

func syncCode(err error) string {
	var le *LangfuseError
	if errors.As(err, &le) {
		return le.Code
	}
	return LangfuseUnavailable
}

type Sync struct {
	OrganizationID   uint       `json:"-"`
	BaseURL          string     `json:"base_url"`
	PublicKey        string     `json:"public_key,omitempty"`
	ProjectID        string     `json:"project_id,omitempty"`
	LangfuseProject  string     `json:"-"`
	ProjectName      string     `json:"project_name"`
	SecretCiphertext string     `json:"-"`
	KeyID            string     `json:"-"`
	Content          string     `json:"content"`
	People           string     `json:"people"`
	Tags             []string   `json:"tags"`
	State            string     `json:"state"`
	ErrorCode        string     `json:"error_code,omitempty"`
	Error            string     `json:"error,omitempty"`
	Failures         int        `json:"-"`
	RetryAt          *time.Time `json:"retry_at,omitempty"`
	CreatedBy        *uint      `json:"-"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
}

type SyncCounts struct {
	SentToday     int64      `json:"sent_today"`
	Sent          int64      `json:"sent"`
	Waiting       int64      `json:"waiting"`
	Failed        int64      `json:"failed"`
	FailedError   string     `json:"failed_error,omitempty"`
	LastSentAt    *time.Time `json:"last_sent_at,omitempty"`
	OldestWaiting *time.Time `json:"oldest_waiting_at,omitempty"`
}

type SyncStatus struct {
	Sync
	SyncCounts
}

type SyncRequest struct {
	Access   LangfuseAccess
	Content  string
	People   string
	Tags     []string
	PastDays int
}

type LangfuseProject struct {
	ID   string
	Name string
}

type LangfuseWriter interface {
	Project(ctx context.Context, access LangfuseAccess) (LangfuseProject, error)
	Send(ctx context.Context, access LangfuseAccess, spans []LangfuseSpan) error
}

type SyncRepository interface {
	GetSync(ctx context.Context, orgID uint) (Sync, error)
	SaveSync(ctx context.Context, s Sync, forget bool) error
	SetSyncState(ctx context.Context, orgID uint, state string) (bool, error)
	DeleteSync(ctx context.Context, orgID uint) (bool, error)
	QueuePast(ctx context.Context, orgID uint, since time.Time) (int64, error)
	SyncCounts(ctx context.Context, orgID uint) (SyncCounts, error)
	DueSyncs(ctx context.Context, limit int) ([]Sync, error)
	ClaimSync(ctx context.Context, orgID uint, limit int, lease time.Duration) ([]SyncItem, error)
	MarkSent(ctx context.Context, orgID uint, ids []string) error
	PostponeSync(ctx context.Context, ids []string, until time.Time) error
	FailSync(ctx context.Context, id, code string, next time.Time, final bool) error
	HoldSync(ctx context.Context, orgID uint, code string, until time.Time) error
	RetrySync(ctx context.Context, orgID uint) (int64, error)
}

type SyncItem struct {
	ExecutionID string
	Attempts    int
	QueuedAt    time.Time
}

func (s *Service) syncs() (SyncRepository, error) {
	r, ok := s.repo.(SyncRepository)
	if !ok || r == nil || !s.Available() {
		return nil, ErrNotFound
	}
	return r, nil
}

func syncAAD(orgID uint) string { return fmt.Sprintf("org:%d:langfuse-sync", orgID) }

func (s *Service) SyncStatus(ctx context.Context, orgID uint) (SyncStatus, error) {
	r, err := s.syncs()
	if err != nil {
		return SyncStatus{}, err
	}
	st, err := r.GetSync(ctx, orgID)
	if err != nil {
		return SyncStatus{}, err
	}
	st.Error = syncMessages[st.ErrorCode]
	counts, err := r.SyncCounts(ctx, orgID)
	counts.FailedError = syncMessages[counts.FailedError]
	return SyncStatus{Sync: st, SyncCounts: counts}, err
}

func (r SyncRequest) normalize(before Sync, known, allowPrivate bool) (SyncRequest, error) {
	base, err := NormalizeLangfuseURL(r.Access.BaseURL, allowPrivate)
	if err != nil {
		return r, err
	}
	a := LangfuseAccess{BaseURL: base, PublicKey: strings.TrimSpace(r.Access.PublicKey),
		ProjectID: strings.TrimSpace(r.Access.ProjectID), SecretKey: strings.TrimSpace(r.Access.SecretKey)}
	if (a.PublicKey == "") == (a.ProjectID == "") {
		return r, invalid("send either public_key or project_id")
	}
	sameKey := known && a.BaseURL == before.BaseURL && a.PublicKey == before.PublicKey && a.ProjectID == before.ProjectID
	if a.SecretKey == "" && !sameKey {
		return r, invalid("secret_key is required for a new address or key")
	}
	if !validLangfuseKey(a.PublicKey+a.ProjectID) || strings.Contains(a.PublicKey, ":") || (a.SecretKey != "" && !validLangfuseKey(a.SecretKey)) {
		return r, invalid("the Langfuse key has characters a key cannot have")
	}
	r.Access = a
	if r.Content == "" {
		r.Content = SyncFull
	}
	if r.People == "" {
		r.People = SyncNames
	}
	if r.Content != SyncFull && r.Content != SyncFigures {
		return r, invalid("content must be full or figures")
	}
	if r.People != SyncNames && r.People != SyncCodes {
		return r, invalid("people must be names or codes")
	}
	if r.PastDays < 0 || r.PastDays > MaxRetentionDays {
		return r, invalid("past_days must be between 0 and 730")
	}
	if r.Tags == nil {
		r.Tags = []string{}
	}
	return r, nil
}

func (m *Syncer) Connect(ctx context.Context, orgID uint, by *uint, req SyncRequest) (SyncStatus, error) {
	s := m.svc
	r, err := s.syncs()
	if err != nil {
		return SyncStatus{}, err
	}
	if s.cipher == nil {
		return SyncStatus{}, invalid("this server has no key to encrypt the Langfuse key with (TOKEVO_CLAUDE_POOL_TOKEN_ENCRYPTION_KEY)")
	}
	before, err := r.GetSync(ctx, orgID)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return SyncStatus{}, err
	}
	known := err == nil
	if req, err = req.normalize(before, known, s.cfg.AllowPrivateEndpoints); err != nil {
		return SyncStatus{}, err
	}
	next := Sync{OrganizationID: orgID, BaseURL: req.Access.BaseURL, PublicKey: req.Access.PublicKey, ProjectID: req.Access.ProjectID,
		Content: req.Content, People: req.People, Tags: req.Tags, State: SyncOn, CreatedBy: by,
		SecretCiphertext: before.SecretCiphertext, KeyID: before.KeyID}
	if req.Access.SecretKey == "" {
		if req.Access, err = s.syncAccess(before); err != nil {
			return SyncStatus{}, err
		}
	} else if next.SecretCiphertext, next.KeyID, err = s.cipher.Encrypt(req.Access.SecretKey, syncAAD(orgID)); err != nil {
		return SyncStatus{}, err
	}
	project, err := m.writer.Project(ctx, req.Access)
	if err != nil {
		return SyncStatus{}, &SyncError{Code: syncCode(err)}
	}
	next.ProjectName = clip(cleanText(project.Name), maxLabelBytes)
	next.LangfuseProject = project.ID
	elsewhere := known && (before.BaseURL != next.BaseURL || before.LangfuseProject != next.LangfuseProject)
	if err := r.SaveSync(ctx, next, elsewhere); err != nil {
		return SyncStatus{}, err
	}
	if req.PastDays > 0 {
		if _, err := r.QueuePast(ctx, orgID, m.now().AddDate(0, 0, -req.PastDays)); err != nil {
			return SyncStatus{}, err
		}
	}
	return s.SyncStatus(ctx, orgID)
}

func (s *Service) syncAccess(y Sync) (LangfuseAccess, error) {
	if s.cipher == nil {
		return LangfuseAccess{}, &SyncError{Code: syncSecret}
	}
	secret, err := s.cipher.Decrypt(y.KeyID, y.SecretCiphertext, syncAAD(y.OrganizationID))
	if err != nil {
		return LangfuseAccess{}, &SyncError{Code: syncSecret}
	}
	return LangfuseAccess{BaseURL: y.BaseURL, PublicKey: y.PublicKey, ProjectID: y.ProjectID, SecretKey: secret}, nil
}

func (s *Service) SetSyncState(ctx context.Context, orgID uint, state string) (SyncStatus, error) {
	if state != SyncOn && state != SyncPaused {
		return SyncStatus{}, invalid("state must be on or paused")
	}
	r, err := s.syncs()
	if err != nil {
		return SyncStatus{}, err
	}
	if ok, err := r.SetSyncState(ctx, orgID, state); err != nil {
		return SyncStatus{}, err
	} else if !ok {
		return SyncStatus{}, ErrNotFound
	}
	return s.SyncStatus(ctx, orgID)
}

func (s *Service) RetrySync(ctx context.Context, orgID uint) (int64, error) {
	r, err := s.syncs()
	if err != nil {
		return 0, err
	}
	return r.RetrySync(ctx, orgID)
}

func (s *Service) Disconnect(ctx context.Context, orgID uint) error {
	r, err := s.syncs()
	if err != nil {
		return err
	}
	if ok, err := r.DeleteSync(ctx, orgID); err != nil {
		return err
	} else if !ok {
		return ErrNotFound
	}
	return nil
}
