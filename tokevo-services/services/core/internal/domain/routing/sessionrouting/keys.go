package sessionrouting

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"hash"
	"strconv"
	"strings"
	"sync/atomic"
)

type Key [sha256.Size]byte

func (k Key) IsZero() bool { return k == Key{} }

func (k Key) Hex() string { return hex.EncodeToString(k[:]) }

func (k Key) Short() string { return hex.EncodeToString(k[:6]) }

type Keyer struct {
	secret []byte
}

func NewKeyer(secret []byte) *Keyer {
	return &Keyer{secret: append([]byte(nil), secret...)}
}

const secretLabel = "tokevo/session-routing/v1" //nolint:gosec // G101: a public derivation label, not a credential

func SecretFrom(modelProviderSecret string) []byte {
	mac := hmac.New(sha256.New, []byte(modelProviderSecret))
	mac.Write([]byte(secretLabel))
	return mac.Sum(nil)
}

func writeField(h hash.Hash, field string) {
	var n [8]byte
	binary.BigEndian.PutUint64(n[:], uint64(len(field)))
	h.Write(n[:])
	h.Write([]byte(field))
}

func (k *Keyer) derive(purpose string, fields ...string) Key {
	mac := hmac.New(sha256.New, k.secret)
	writeField(mac, purpose)
	for _, f := range fields {
		writeField(mac, f)
	}
	var out Key
	copy(out[:], mac.Sum(nil))
	return out
}

func (k *Keyer) Endpoint(orgID int64, session string) Key {
	if k == nil || session == "" {
		return Key{}
	}
	return k.derive("endpoint/v1", strconv.FormatInt(orgID, 10), session)
}

func (k *Keyer) Affinity(orgID int64, userID uint, model, session string) Key {
	if k == nil {
		return Key{}
	}
	return k.derive("affinity/v1", strconv.FormatInt(orgID, 10), strconv.FormatUint(uint64(userID), 10),
		strings.ToLower(strings.TrimSpace(model)), session)
}

func (k *Keyer) Conversation(digest []byte) Key {
	if k == nil || len(digest) == 0 {
		return Key{}
	}
	return k.derive("conversation/v1", string(digest))
}

var defaultKeyer atomic.Pointer[Keyer]

func init() {
	secret := make([]byte, 32)
	_, _ = rand.Read(secret)
	defaultKeyer.Store(NewKeyer(secret))
}

func SetDefault(k *Keyer) {
	if k != nil {
		defaultKeyer.Store(k)
	}
}

func Default() *Keyer { return defaultKeyer.Load() }
