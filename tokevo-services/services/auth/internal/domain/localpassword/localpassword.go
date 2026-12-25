package localpassword

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/argon2"
)

const (
	Issuer   = "tokevo-local"
	Provider = "local"
)

const (
	MaxFailedAttempts = 10
	LockDuration      = 15 * time.Minute
)

const (
	argonMemoryKiB = 19 * 1024
	argonTime      = 2
	argonThreads   = 1
	argonKeyLen    = 32
	argonSaltLen   = 16
)

const (
	maxMemoryKiB = 256 * 1024
	maxTime      = 10
	maxThreads   = 16

	minSaltLen     = 8
	maxSaltLen     = 64
	minKeyLen      = 16
	maxKeyLen      = 64
	maxEncodedHash = 512
)

var ErrMalformedHash = errors.New("malformed password hash")

var (
	ErrAccountExists      = errors.New("this address already has an account")
	ErrInviterNotOperator = errors.New("only an invitation from a platform administrator creates an account")
)

var ErrAmbiguousEmail = errors.New("more than one account uses this email address")

type Credential struct {
	UserID         int64
	Hash           string
	FailedAttempts int
	LockedUntil    *time.Time
	Disabled       bool
}

func (c Credential) Locked(now time.Time) bool {
	return c.LockedUntil != nil && now.Before(*c.LockedUntil)
}

func Hash(password string) (string, error) {
	salt := make([]byte, argonSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("password salt: %w", err)
	}
	key := argon2.IDKey([]byte(password), salt, argonTime, argonMemoryKiB, argonThreads, argonKeyLen)
	return encode(argonMemoryKiB, argonTime, argonThreads, salt, key), nil
}

func encode(memory, iterations uint32, threads uint8, salt, key []byte) string {
	b64 := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, memory, iterations, threads, b64.EncodeToString(salt), b64.EncodeToString(key))
}

type PHC struct {
	Memory     uint32
	Iterations uint32
	Threads    uint8
	Salt       []byte
	Key        []byte
}

func ParseHash(stored string) (PHC, error) {
	if len(stored) > maxEncodedHash {
		return PHC{}, ErrMalformedHash
	}
	parts := strings.Split(stored, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" {
		return PHC{}, ErrMalformedHash
	}
	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return PHC{}, ErrMalformedHash
	}
	var h PHC
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &h.Memory, &h.Iterations, &h.Threads); err != nil {
		return PHC{}, ErrMalformedHash
	}
	if h.Memory == 0 || h.Memory > maxMemoryKiB || h.Iterations == 0 || h.Iterations > maxTime || h.Threads == 0 || h.Threads > maxThreads {
		return PHC{}, ErrMalformedHash
	}
	b64 := base64.RawStdEncoding
	var err error
	if len(parts[4]) > b64.EncodedLen(maxSaltLen) || len(parts[5]) > b64.EncodedLen(maxKeyLen) {
		return PHC{}, ErrMalformedHash
	}
	if h.Salt, err = b64.DecodeString(parts[4]); err != nil || len(h.Salt) < minSaltLen || len(h.Salt) > maxSaltLen {
		return PHC{}, ErrMalformedHash
	}
	if h.Key, err = b64.DecodeString(parts[5]); err != nil || len(h.Key) < minKeyLen || len(h.Key) > maxKeyLen {
		return PHC{}, ErrMalformedHash
	}
	if encode(h.Memory, h.Iterations, h.Threads, h.Salt, h.Key) != stored {
		return PHC{}, ErrMalformedHash
	}
	return h, nil
}

func Verify(stored, password string) (bool, error) {
	h, err := ParseHash(stored)
	if err != nil {
		return false, err
	}
	got := argon2.IDKey([]byte(password), h.Salt, h.Iterations, h.Memory, h.Threads, uint32(len(h.Key))) //nolint:gosec // G115: ParseHash bounds the key to 16..64 bytes
	return subtle.ConstantTimeCompare(got, h.Key) == 1, nil
}

var (
	dummyOnce sync.Once
	dummyHash string
)

func dummy() string {
	dummyOnce.Do(func() {
		h, err := Hash("tokevo-local-timing-equaliser")
		if err != nil {
			panic(err)
		}
		dummyHash = h
	})
	return dummyHash
}

func BurnTime(password string) {
	_, _ = Verify(dummy(), password)
}
