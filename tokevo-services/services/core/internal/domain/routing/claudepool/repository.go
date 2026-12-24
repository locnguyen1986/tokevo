package claudepool

import (
	"context"
	"errors"
	"time"
)

type Repository interface {
	GetOrgSettings(ctx context.Context, orgID uint) (*OrgSettings, error)
	UpsertOrgSettings(ctx context.Context, s *OrgSettings) error

	ListCredentials(ctx context.Context, orgID uint) ([]Credential, error)
	ListSelectable(ctx context.Context, orgID uint, userID uint) ([]Credential, error)
	GetCredential(ctx context.Context, orgID uint, id int64) (*Credential, error)
	CreateCredential(ctx context.Context, c *Credential) error
	SetStatus(ctx context.Context, orgID uint, id int64, status string) error

	MarkRateLimited(ctx context.Context, id int64, until time.Time) error
	MarkInvalid(ctx context.Context, id int64) error
	RecordUse(ctx context.Context, id int64, obs Observation, at time.Time) error

	ListForRekey(ctx context.Context, currentKeyID string, decryptable []string, limit int) ([]Credential, error)
	UpdateCiphertext(ctx context.Context, previous Credential, ciphertext, keyID string) (bool, error)

	PooledUsageSince(ctx context.Context, orgID uint, since time.Time) (UsageSummary, map[int64]UsageSummary, error)
}

type Cipher interface {
	CurrentKeyID() string
	DecryptableKeyIDs() []string
	Encrypt(plaintext, aad string) (ciphertext string, keyID string, err error)
	Decrypt(keyID, ciphertext, aad string) (string, error)
}

const LegacyKeyID = "legacy-mps"

func AAD(orgID uint) string {
	return "claude_pool:org:" + itoa(uint64(orgID))
}

func itoa(v uint64) string {
	if v == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for v > 0 {
		i--
		b[i] = byte('0' + v%10)
		v /= 10
	}
	return string(b[i:])
}

type TokenValidator interface {
	Validate(ctx context.Context, token string) (ValidationResult, error)
}

type ValidationResult struct {
	AccountFingerprint string
}

var ErrCredentialGone = errors.New("claude pool credential not found or already revoked")
