package capture

import (
	"context"
	"errors"
	"io"
	"time"
)

// ErrNotFound is returned for a missing settings, destination or record.
var ErrNotFound = errors.New("capture: not found")

// ErrBlockGone is returned when a block an upload relied on was deleted before
// the upload completed; the retry uploads it again.
var ErrBlockGone = errors.New("capture: a stored block was deleted during the upload")

// OutboxRow is one staged record claimed by the uploader.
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

// Stats are an organization's capture counters.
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

// Repository is the capture store (infra/database/repository/content/capturerepo).
type Repository interface {
	GetSettings(ctx context.Context, orgID uint) (Settings, error)
	UpsertSettings(ctx context.Context, s Settings) (Settings, error)
	AddDropped(ctx context.Context, counts map[uint]int64) error

	GetDestination(ctx context.Context, orgID uint) (Destination, error)
	UpsertDestination(ctx context.Context, d Destination) error
	DeleteDestination(ctx context.Context, orgID uint) error
	MarkDestinationVerified(ctx context.Context, orgID uint, verifiedAt time.Time, lastError *string) error

	InsertOutbox(ctx context.Context, rows []Built) error
	// ClaimOutbox leases up to limit due rows (FOR UPDATE SKIP LOCKED) by
	// pushing next_attempt_at past lease, so concurrent uploaders take
	// disjoint rows.
	ClaimOutbox(ctx context.Context, limit int, lease time.Duration) ([]OutboxRow, error)
	// CompleteOutbox writes the index row, records the blocks now present and
	// deletes the outbox row, in one transaction. known are the blocks the
	// caller did not upload because KnownBlocks had them; when one was deleted
	// since, nothing is written and the error wraps ErrBlockGone.
	CompleteOutbox(ctx context.Context, row OutboxRow, blockSHAs []string, blockBytes map[string]int, known map[string]bool) error
	FailOutbox(ctx context.Context, id int64, attempts int, nextAttempt time.Time, lastError string, deadLetter bool) error
	RetryDeadLetters(ctx context.Context, orgID uint) (int64, error)
	OutboxBytes(ctx context.Context) (int64, error)

	// KnownBlocks returns which of shas the organization's destination already has.
	KnownBlocks(ctx context.Context, orgID uint, provider string, shas []string) (map[string]bool, error)

	Stats(ctx context.Context, orgID uint) (Stats, error)

	// Expired returns records past expires_at after the cursor, ordered by
	// (expires_at, execution_id). It deletes nothing: DeleteRecords removes
	// the index rows whose objects are gone.
	Expired(ctx context.Context, now time.Time, after RecordCursor, limit int) ([]IndexRow, error)
	// DeleteRecords removes index rows and folds the sessions they belonged to
	// again from the records that remain.
	DeleteRecords(ctx context.Context, executionIDs []string) error
	// StaleBlocks returns blocks whose last_seen is older than their
	// organization's retention, after the given block in key order.
	StaleBlocks(ctx context.Context, now time.Time, after StoredBlock, limit int) ([]StoredBlock, error)
	// StoredBlocks returns the rows of the given blocks that exist.
	StoredBlocks(ctx context.Context, orgID uint, provider string, shas []string) ([]StoredBlock, error)
	// RemoveBlock runs deleteObjects and then deletes the block's row, holding
	// the row so that no upload can start to rely on the block in between. It
	// does nothing and returns false when last_seen is no longer b.LastSeen.
	RemoveBlock(ctx context.Context, b StoredBlock, deleteObjects func() error) (bool, error)
	// EmptySessions returns sessions with no record left after the given one in
	// key order, one organization's or (orgID 0) every organization's.
	// DeleteEmptySession removes the row unless a record arrived meanwhile.
	EmptySessions(ctx context.Context, orgID uint, after EmptySession, limit int) ([]EmptySession, error)
	DeleteEmptySession(ctx context.Context, orgID uint, sessionKey string) error
	// DeleteStaged deletes the scope's records that wait for upload, dead
	// letters included, and returns how many.
	DeleteStaged(ctx context.Context, scope PurgeScope) (int64, error)
	// RecordsOutside returns the records of the scope's organization that the
	// scope does not cover, stored at provider and uploaded in [from, to],
	// newest upload first, after the cursor.
	RecordsOutside(ctx context.Context, scope PurgeScope, provider string, from, to time.Time, after RecordCursor, limit int) ([]IndexRow, error)
	// RecordsInRange returns (without deleting) one org's records created in
	// [from, to) after the cursor, ordered by (created_at, execution_id). A
	// non-empty userID narrows it to that principal's records (one person, or
	// one agent's backing principal).
	RecordsInRange(ctx context.Context, orgID uint, userID string, from, to time.Time, after RecordCursor, limit int) ([]IndexRow, error)
}

// RecordCursor is a keyset position over capture_records: At is expires_at
// (Expired), created_at (RecordsInRange) or uploaded_at (RecordsOutside). The zero value starts at the
// beginning.
type RecordCursor struct {
	At time.Time
	ID string
}

// StoredBlock is one block an organization's destination holds. Each upload
// that uses the block moves LastSeen.
type StoredBlock struct {
	OrganizationID  uint
	StorageProvider string
	SHA256          string
	FirstSeen       time.Time
	LastSeen        time.Time
}

// EmptySession is a session none of whose records remain.
type EmptySession struct {
	OrganizationID  uint
	SessionKey      string
	StorageProvider string
	// ManifestKey is empty when no manifest write was recorded.
	ManifestKey string
}

// ObjectStore is one bucket (+ key prefix). Delete of an absent key returns
// nil or an error wrapping ErrNotFound.
type ObjectStore interface {
	Put(ctx context.Context, key string, body []byte, contentType, contentEncoding string) error
	Get(ctx context.Context, key string) ([]byte, error)
	Delete(ctx context.Context, key string) error
	Presign(ctx context.Context, key string, ttl time.Duration) (string, error)
	Bucket() string
	Prefix() string
}

// ObjectOpener is an ObjectStore that can stream an object instead of
// buffering it whole (Get). The served download routes use it when the store
// implements it. size is the object's length, or -1 when unknown; the caller
// closes the reader.
type ObjectOpener interface {
	Open(ctx context.Context, key string) (body io.ReadCloser, size int64, err error)
}

// StoreFactory builds object stores: the platform bucket, and a bucket from
// an organization's (decrypted) destination.
type StoreFactory interface {
	Platform() ObjectStore
	ForDestination(ctx context.Context, d Destination) (ObjectStore, error)
}

// Cipher is the at-rest cipher (infra/claudepool.Cipher satisfies it).
type Cipher interface {
	Encrypt(plaintext, aad string) (ciphertext, keyID string, err error)
	Decrypt(keyID, ciphertext, aad string) (string, error)
}

// FeatureChecker answers whether an organization has a feature on
// (organization.Service satisfies it).
type FeatureChecker interface {
	FeatureEnabled(ctx context.Context, orgID uint, key string) (bool, error)
}

// FeatureKey is the organization feature that switches capture on.
const FeatureKey = "data_capture"
