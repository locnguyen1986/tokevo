package delegation

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
)

type KeyMaterial struct {
	KID        string
	PrivateKey ed25519.PrivateKey
	PublicKey  ed25519.PublicKey
	Ephemeral  bool
}

type Options struct {
	RequirePersistent bool
}

func loadKeyMaterial(rawKeyValue, rawKIDValue, keyVar, defaultKID string, opts Options) (KeyMaterial, error) {
	rawKey := strings.TrimSpace(rawKeyValue)
	rawKID := strings.TrimSpace(rawKIDValue)
	if rawKey == "" {
		if opts.RequirePersistent {
			return KeyMaterial{}, fmt.Errorf(
				"%s is required (GATEWAY_REQUIRE_PERSISTENT_KEY is set): an ephemeral key "+
					"publishes a different kid from every replica, so verification depends on "+
					"which replica answered the JWKS fetch", keyVar)
		}
		log.Warn().Str("var", keyVar).Msg("[delegation] signing key not set; generating ephemeral gateway key (single-replica only)")
		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return KeyMaterial{}, err
		}
		kid := rawKID
		if kid == "" {
			kid = "ephemeral-" + uuid.NewString()
		}
		return KeyMaterial{KID: kid, PrivateKey: priv, PublicKey: pub, Ephemeral: true}, nil
	}

	privBytes, err := base64.StdEncoding.DecodeString(rawKey)
	if err != nil {
		return KeyMaterial{}, errors.New(keyVar + ": not valid base64")
	}
	if len(privBytes) != ed25519.PrivateKeySize {
		return KeyMaterial{}, errors.New(keyVar + ": must decode to 64 bytes")
	}
	priv := ed25519.PrivateKey(privBytes)
	pub := priv.Public().(ed25519.PublicKey)
	kid := rawKID
	if kid == "" {
		kid = defaultKID
	}
	return KeyMaterial{KID: kid, PrivateKey: priv, PublicKey: pub}, nil
}

func loadNextKeyMaterial() (KeyMaterial, bool, error) {
	rawKey := os.Getenv("AUTHZ_DELEGATION_NEXT_PRIVATE_KEY")
	rawKID := os.Getenv("AUTHZ_DELEGATION_NEXT_KEY_ID")
	if strings.TrimSpace(rawKey) == "" {
		if strings.TrimSpace(rawKID) != "" {
			return KeyMaterial{}, false, errors.New(
				"AUTHZ_DELEGATION_NEXT_KEY_ID is set without AUTHZ_DELEGATION_NEXT_PRIVATE_KEY: " +
					"a rotation must publish the incoming key before it is promoted")
		}
		return KeyMaterial{}, false, nil
	}
	km, err := loadKeyMaterial(rawKey, rawKID, "AUTHZ_DELEGATION_NEXT_PRIVATE_KEY", "next", Options{RequirePersistent: true})
	if err != nil {
		return KeyMaterial{}, false, err
	}
	return km, true, nil
}

func NewMinterAndJWKSWithOptions(opts Options) (*Minter, *JWKS, KeyMaterial, error) {
	keys, err := loadKeyMaterial(
		os.Getenv("AUTHZ_DELEGATION_PRIVATE_KEY"),
		os.Getenv("AUTHZ_DELEGATION_KEY_ID"),
		"AUTHZ_DELEGATION_PRIVATE_KEY", "primary", opts)
	if err != nil {
		return nil, nil, KeyMaterial{}, err
	}
	minter, err := NewMinter(keys.KID, keys.PrivateKey)
	if err != nil {
		return nil, nil, KeyMaterial{}, err
	}
	jwks := NewJWKS(map[string]ed25519.PublicKey{keys.KID: keys.PublicKey})

	next, ok, err := loadNextKeyMaterial()
	if err != nil {
		return nil, nil, KeyMaterial{}, err
	}
	if ok {
		if next.KID == keys.KID {
			return nil, nil, KeyMaterial{}, errors.New("AUTHZ_DELEGATION_NEXT_KEY_ID must differ from AUTHZ_DELEGATION_KEY_ID")
		}
		jwks.Add(next.KID, next.PublicKey)
		log.Info().Str("primary_kid", keys.KID).Str("next_kid", next.KID).
			Msg("[delegation] rotation key published alongside the primary; signing still uses the primary")
	}
	return minter, jwks, keys, nil
}
