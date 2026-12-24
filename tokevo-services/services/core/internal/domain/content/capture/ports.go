package capture

import (
	"context"
	"errors"
	"io"
	"time"
)

var ErrNotFound = errors.New("capture: not found")

var ErrBlockGone = errors.New("capture: a stored block was deleted during the upload")

type OutboxRow struct {
	ID             int64
	ExecutionID    string
	OrganizationID uint
	Destination    string
	ObjectKey      string
	Payload        []byte
	Sidecar        []byte
	Index          IndexRow
	Attempts       int
}

type Stats struct {
	Records24h      int64      `json:"records_24h"`
	Records7d       int64      `json:"records_7d"`
	StoredBytes7d   int64      `json:"stored_bytes_7d"`
	Staged          int64      `json:"staged"`
	OldestStagedSec int64      `json:"oldest_staged_seconds"`
	DeadLetters     int64      `json:"dead_letters"`
	LastDeadError   *string    `json:"last_dead_letter_error,omitempty"`
	Dropped         int64      `json:"dropped"`
	LastUploadAt    *time.Time `json:"last_upload_at,omitempty"`
	TotalRecords    int64      `json:"total_records"`
}

type Repository interface {
	GetSettings(ctx context.Context, orgID uint) (Settings, error)
	UpsertSettings(ctx context.Context, s Settings) (Settings, error)
	AddDropped(ctx context.Context, counts map[uint]int64) error

	GetDestination(ctx context.Context, orgID uint) (Destination, error)
	UpsertDestination(ctx context.Context, d Destination) error
	DeleteDestination(ctx context.Context, orgID uint) error
	MarkDestinationVerified(ctx context.Context, orgID uint, verifiedAt time.Time, lastError *string) error

	InsertOutbox(ctx context.Context, rows []Built) error
	ClaimOutbox(ctx context.Context, limit int, lease time.Duration) ([]OutboxRow, error)
	CompleteOutbox(ctx context.Context, row OutboxRow, blockSHAs []string, blockBytes map[string]int, known map[string]bool) error
	FailOutbox(ctx context.Context, id int64, attempts int, nextAttempt time.Time, lastError string, deadLetter bool) error
	RetryDeadLetters(ctx context.Context, orgID uint) (int64, error)
	OutboxBytes(ctx context.Context) (int64, error)

	KnownBlocks(ctx context.Context, orgID uint, provider string, shas []string) (map[string]bool, error)

	Stats(ctx context.Context, orgID uint) (Stats, error)

	Expired(ctx context.Context, now time.Time, after RecordCursor, limit int) ([]IndexRow, error)
	DeleteRecords(ctx context.Context, executionIDs []string) error
	StaleBlocks(ctx context.Context, now time.Time, after StoredBlock, limit int) ([]StoredBlock, error)
	StoredBlocks(ctx context.Context, orgID uint, provider string, shas []string) ([]StoredBlock, error)
	RemoveBlock(ctx context.Context, b StoredBlock, deleteObjects func() error) (bool, error)
	EmptySessions(ctx context.Context, orgID uint, after EmptySession, limit int) ([]EmptySession, error)
	DeleteEmptySession(ctx context.Context, orgID uint, sessionKey string) error
	DeleteStaged(ctx context.Context, scope PurgeScope) (int64, error)
	RecordsOutside(ctx context.Context, scope PurgeScope, provider string, from, to time.Time, after RecordCursor, limit int) ([]IndexRow, error)
	RecordsInRange(ctx context.Context, orgID uint, userID string, from, to time.Time, after RecordCursor, limit int) ([]IndexRow, error)
}

type RecordCursor struct {
	At time.Time
	ID string
}

type StoredBlock struct {
	OrganizationID  uint
	StorageProvider string
	SHA256          string
	FirstSeen       time.Time
	LastSeen        time.Time
}

type EmptySession struct {
	OrganizationID  uint
	SessionKey      string
	StorageProvider string
	ManifestKey     string
}

type ObjectStore interface {
	Put(ctx context.Context, key string, body []byte, contentType, contentEncoding string) error
	Get(ctx context.Context, key string) ([]byte, error)
	Delete(ctx context.Context, key string) error
	Presign(ctx context.Context, key string, ttl time.Duration) (string, error)
	Bucket() string
	Prefix() string
}

type ObjectOpener interface {
	Open(ctx context.Context, key string) (body io.ReadCloser, size int64, err error)
}

type StoreFactory interface {
	Platform() ObjectStore
	ForDestination(ctx context.Context, d Destination) (ObjectStore, error)
}

type Cipher interface {
	Encrypt(plaintext, aad string) (ciphertext, keyID string, err error)
	Decrypt(keyID, ciphertext, aad string) (string, error)
}

type FeatureChecker interface {
	FeatureEnabled(ctx context.Context, orgID uint, key string) (bool, error)
}

const FeatureKey = "data_capture"
