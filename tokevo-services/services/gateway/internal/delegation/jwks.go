package delegation

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"net/http"
	"sync"

	"github.com/gin-gonic/gin"

	pkgdelegation "tokevo/contract/authz/delegation"
)

type JWKS struct {
	mu   sync.RWMutex
	keys map[string]ed25519.PublicKey
}

func NewJWKS(starter map[string]ed25519.PublicKey) *JWKS {
	out := &JWKS{keys: map[string]ed25519.PublicKey{}}
	for k, v := range starter {
		out.keys[k] = v
	}
	return out
}

func (j *JWKS) Add(kid string, key ed25519.PublicKey) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.keys[kid] = key
}

func (j *JWKS) PublicKey(kid string) (ed25519.PublicKey, error) {
	j.mu.RLock()
	defer j.mu.RUnlock()
	if k, ok := j.keys[kid]; ok {
		return k, nil
	}
	return nil, errors.New("delegation.JWKS: unknown kid")
}

var _ pkgdelegation.KeyResolver = (*JWKS)(nil)

type jwksDocument struct {
	Keys []jwksKey `json:"keys"`
}

type jwksKey struct {
	Kid string `json:"kid"`
	Kty string `json:"kty"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Use string `json:"use"`
	Alg string `json:"alg"`
}

func (j *JWKS) Snapshot() jwksDocument {
	j.mu.RLock()
	defer j.mu.RUnlock()

	doc := jwksDocument{Keys: make([]jwksKey, 0, len(j.keys))}
	for kid, key := range j.keys {
		doc.Keys = append(doc.Keys, jwksKey{
			Kid: kid,
			Kty: "OKP",
			Crv: "Ed25519",
			X:   base64.RawURLEncoding.EncodeToString(key),
			Use: "sig",
			Alg: "EdDSA",
		})
	}
	return doc
}

func (j *JWKS) Handler() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "public, max-age=300")
		c.JSON(http.StatusOK, j.Snapshot())
	}
}
