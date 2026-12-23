package delegation

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/google/wire"
	"github.com/rs/zerolog/log"

	pkgdelegation "tokevo/contract/authz/delegation"
	"tokevo/core/internal/config"
)

// ProviderSet wires the JWKS document served at
// /.well-known/tokevo-authz-jwks.json, and binds it as the key resolver of the
// inbound verifier so the auth package needs no import of this one.
//
// The revocation checker is NOT here: it needs a database handle, and
// internal/gateway/ is fenced against database imports (verify-no-db-from-gateway).
// It is infrastructure.ProvideRevocationChecker, on core's side of that line.
var ProviderSet = wire.NewSet(
	ProvideKeyMaterial,
	ProvideJWKS,
	wire.Bind(new(pkgdelegation.KeyResolver), new(*JWKS)),
)

// KeyMaterial holds the gateway's currently-active Ed25519 key pair
// plus its kid. Constructed at startup from config.AuthzDelegationKey
// (a base64-encoded 64-byte private key seed). When the env var is
// empty an ephemeral key is generated; the gateway logs a warning so
// operators know the JWKS will rotate on restart.
type KeyMaterial struct {
	KID        string
	PrivateKey ed25519.PrivateKey
	PublicKey  ed25519.PublicKey
}

// ProvideKeyMaterial loads or generates the gateway delegation key.
//
// Env: AUTHZ_DELEGATION_PRIVATE_KEY (base64 std-encoded ed25519 private
// key, 64 bytes after decode) and AUTHZ_DELEGATION_KEY_ID (string).
//
// When either is missing the function generates an ephemeral key and
// logs at WARN. Production deployments MUST set both.
func ProvideKeyMaterial(cfg *config.Config) (KeyMaterial, error) {
	rawKey := envOrConfig(cfg, "AUTHZ_DELEGATION_PRIVATE_KEY", configAuthzDelegationKey)
	rawKID := envOrConfig(cfg, "AUTHZ_DELEGATION_KEY_ID", configAuthzDelegationKeyID)

	if rawKey == "" {
		log.Warn().Msg("[delegation] initializing process-local compatibility signer; inbound delegation uses gateway JWKS")
		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return KeyMaterial{}, err
		}
		kid := rawKID
		if kid == "" {
			kid = "ephemeral-" + uuid.NewString()
		}
		return KeyMaterial{KID: kid, PrivateKey: priv, PublicKey: pub}, nil
	}

	privBytes, err := base64.StdEncoding.DecodeString(strings.TrimSpace(rawKey))
	if err != nil {
		return KeyMaterial{}, errors.New("AUTHZ_DELEGATION_PRIVATE_KEY: not valid base64")
	}
	if len(privBytes) != ed25519.PrivateKeySize {
		return KeyMaterial{}, errors.New("AUTHZ_DELEGATION_PRIVATE_KEY: must decode to 64 bytes")
	}
	priv := ed25519.PrivateKey(privBytes)
	pub := priv.Public().(ed25519.PublicKey)
	kid := rawKID
	if kid == "" {
		kid = "primary"
	}
	return KeyMaterial{KID: kid, PrivateKey: priv, PublicKey: pub}, nil
}

// ProvideJWKS publishes the corresponding public key.
func ProvideJWKS(km KeyMaterial) *JWKS {
	return NewJWKS(map[string]ed25519.PublicKey{km.KID: km.PublicKey})
}

// envOrConfig is a small helper that reads from a config struct first
// and falls back to OS env. Implementations can override
// configAuthzDelegationKey / -KeyID; today they default to empty so
// the env path drives behaviour.
func envOrConfig(cfg *config.Config, envName string, lookup func(*config.Config) string) string {
	if cfg != nil {
		if v := lookup(cfg); v != "" {
			return v
		}
	}
	return strings.TrimSpace(envOf(envName))
}

// configAuthzDelegationKey + configAuthzDelegationKeyID read the
// fields when they exist; today the config struct doesn't define
// them yet, so these helpers return "". When config gains the
// fields, just plug them in.
func configAuthzDelegationKey(_ *config.Config) string   { return "" }
func configAuthzDelegationKeyID(_ *config.Config) string { return "" }
