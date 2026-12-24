package delegation

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"strings"
	"testing"
)

func genKeyB64(t *testing.T) (string, ed25519.PublicKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(priv), pub
}

func TestLoadKeyMaterial_EphemeralWhenUnset(t *testing.T) {
	t.Setenv("AUTHZ_DELEGATION_PRIVATE_KEY", "")
	t.Setenv("AUTHZ_DELEGATION_KEY_ID", "")

	_, _, km, err := NewMinterAndJWKSWithOptions(Options{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !km.Ephemeral {
		t.Fatal("a generated key must be reported as ephemeral")
	}
	if !strings.HasPrefix(km.KID, "ephemeral-") {
		t.Fatalf("kid %q should mark itself ephemeral", km.KID)
	}
}

func TestLoadKeyMaterial_RequirePersistentRefusesEphemeral(t *testing.T) {
	t.Setenv("AUTHZ_DELEGATION_PRIVATE_KEY", "")

	_, _, _, err := NewMinterAndJWKSWithOptions(Options{RequirePersistent: true})
	if err == nil {
		t.Fatal("expected boot to fail rather than generate an ephemeral key")
	}
	if !strings.Contains(err.Error(), "AUTHZ_DELEGATION_PRIVATE_KEY") {
		t.Fatalf("error should name the variable to set, got %v", err)
	}
}

func TestLoadKeyMaterial_PersistentKeyIsNotEphemeral(t *testing.T) {
	key, pub := genKeyB64(t)
	t.Setenv("AUTHZ_DELEGATION_PRIVATE_KEY", key)
	t.Setenv("AUTHZ_DELEGATION_KEY_ID", "primary-1")
	t.Setenv("AUTHZ_DELEGATION_NEXT_PRIVATE_KEY", "")

	minter, jwks, km, err := NewMinterAndJWKSWithOptions(Options{RequirePersistent: true})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if km.Ephemeral {
		t.Fatal("a supplied key must not be flagged ephemeral")
	}
	if km.KID != "primary-1" {
		t.Fatalf("kid %q", km.KID)
	}
	if minter == nil {
		t.Fatal("minter missing")
	}
	got, err := jwks.PublicKey("primary-1")
	if err != nil {
		t.Fatalf("primary kid must resolve: %v", err)
	}
	if !got.Equal(pub) {
		t.Fatal("published key does not match the private key")
	}
}

func TestLoadKeyMaterial_RejectsMalformedKey(t *testing.T) {
	t.Setenv("AUTHZ_DELEGATION_PRIVATE_KEY", "not-base64!!")
	if _, _, _, err := NewMinterAndJWKSWithOptions(Options{}); err == nil {
		t.Fatal("expected a base64 error")
	}
	t.Setenv("AUTHZ_DELEGATION_PRIVATE_KEY", base64.StdEncoding.EncodeToString([]byte("too short")))
	if _, _, _, err := NewMinterAndJWKSWithOptions(Options{}); err == nil {
		t.Fatal("expected a key-length error")
	}
}

func TestRotation_PublishesBothKids(t *testing.T) {
	primary, primaryPub := genKeyB64(t)
	next, nextPub := genKeyB64(t)
	t.Setenv("AUTHZ_DELEGATION_PRIVATE_KEY", primary)
	t.Setenv("AUTHZ_DELEGATION_KEY_ID", "kid-a")
	t.Setenv("AUTHZ_DELEGATION_NEXT_PRIVATE_KEY", next)
	t.Setenv("AUTHZ_DELEGATION_NEXT_KEY_ID", "kid-b")

	_, jwks, km, err := NewMinterAndJWKSWithOptions(Options{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if km.KID != "kid-a" {
		t.Fatalf("signing kid must stay the primary, got %q", km.KID)
	}

	a, err := jwks.PublicKey("kid-a")
	if err != nil {
		t.Fatalf("kid-a: %v", err)
	}
	b, err := jwks.PublicKey("kid-b")
	if err != nil {
		t.Fatalf("kid-b must be published during rotation: %v", err)
	}
	if !a.Equal(primaryPub) || !b.Equal(nextPub) {
		t.Fatal("published keys do not match their sources")
	}
	if len(jwks.Snapshot().Keys) != 2 {
		t.Fatalf("JWKS should advertise both kids, got %d", len(jwks.Snapshot().Keys))
	}
}

func TestRotation_SigningStaysOnPrimary(t *testing.T) {
	primary, _ := genKeyB64(t)
	next, _ := genKeyB64(t)
	t.Setenv("AUTHZ_DELEGATION_PRIVATE_KEY", primary)
	t.Setenv("AUTHZ_DELEGATION_KEY_ID", "kid-a")
	t.Setenv("AUTHZ_DELEGATION_NEXT_PRIVATE_KEY", next)
	t.Setenv("AUTHZ_DELEGATION_NEXT_KEY_ID", "kid-b")

	minter, _, _, err := NewMinterAndJWKSWithOptions(Options{})
	if err != nil {
		t.Fatal(err)
	}
	if minter.kid != "kid-a" {
		t.Fatalf("minter signs with %q; it must sign with the primary", minter.kid)
	}
}

func TestRotation_RejectsDuplicateKid(t *testing.T) {
	primary, _ := genKeyB64(t)
	next, _ := genKeyB64(t)
	t.Setenv("AUTHZ_DELEGATION_PRIVATE_KEY", primary)
	t.Setenv("AUTHZ_DELEGATION_KEY_ID", "same")
	t.Setenv("AUTHZ_DELEGATION_NEXT_PRIVATE_KEY", next)
	t.Setenv("AUTHZ_DELEGATION_NEXT_KEY_ID", "same")

	if _, _, _, err := NewMinterAndJWKSWithOptions(Options{}); err == nil {
		t.Fatal("two different keys sharing one kid makes the JWKS ambiguous; expected a refusal")
	}
}

func TestRotation_NextKeyMustBePersistent(t *testing.T) {
	primary, _ := genKeyB64(t)
	t.Setenv("AUTHZ_DELEGATION_PRIVATE_KEY", primary)
	t.Setenv("AUTHZ_DELEGATION_KEY_ID", "kid-a")
	t.Setenv("AUTHZ_DELEGATION_NEXT_PRIVATE_KEY", "garbage")
	t.Setenv("AUTHZ_DELEGATION_NEXT_KEY_ID", "kid-b")

	if _, _, _, err := NewMinterAndJWKSWithOptions(Options{}); err == nil {
		t.Fatal("a malformed rotation key must fail boot, not be ignored")
	}
}

func TestRotation_KidWithoutKeyFailsBoot(t *testing.T) {
	primary, _ := genKeyB64(t)
	t.Setenv("AUTHZ_DELEGATION_PRIVATE_KEY", primary)
	t.Setenv("AUTHZ_DELEGATION_KEY_ID", "kid-a")
	t.Setenv("AUTHZ_DELEGATION_NEXT_PRIVATE_KEY", "")
	t.Setenv("AUTHZ_DELEGATION_NEXT_KEY_ID", "kid-b")

	_, _, _, err := NewMinterAndJWKSWithOptions(Options{})
	if err == nil {
		t.Fatal("a rotation kid with no key must fail boot rather than publish only the primary")
	}
	if !strings.Contains(err.Error(), "AUTHZ_DELEGATION_NEXT_PRIVATE_KEY") {
		t.Fatalf("the error should name the missing variable, got %v", err)
	}
}

func TestRotation_NeitherSetIsFine(t *testing.T) {
	primary, _ := genKeyB64(t)
	t.Setenv("AUTHZ_DELEGATION_PRIVATE_KEY", primary)
	t.Setenv("AUTHZ_DELEGATION_KEY_ID", "kid-a")
	t.Setenv("AUTHZ_DELEGATION_NEXT_PRIVATE_KEY", "")
	t.Setenv("AUTHZ_DELEGATION_NEXT_KEY_ID", "")

	_, jwks, _, err := NewMinterAndJWKSWithOptions(Options{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(jwks.Snapshot().Keys) != 1 {
		t.Fatalf("expected a single published kid, got %d", len(jwks.Snapshot().Keys))
	}
}
