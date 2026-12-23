package claudepool

import (
	"strings"
	"testing"

	legacycrypto "tokevo/contract/utils/crypto"
	domain "tokevo/core/internal/domain/routing/claudepool"
)

func TestCipher_RoundTripAndAAD(t *testing.T) {
	c, err := NewCipher(KeyConfig{Current: "short-secret", CurrentID: "v1"})
	if err != nil {
		t.Fatal(err)
	}
	ct, kid, err := c.Encrypt("sk-ant-oat01-secret", domain.AAD(7))
	if err != nil || kid != "v1" {
		t.Fatalf("encrypt: %v kid=%q", err, kid)
	}
	if strings.Contains(ct, "sk-ant") {
		t.Fatal("ciphertext leaks plaintext")
	}
	plain, err := c.Decrypt("v1", ct, domain.AAD(7))
	if err != nil || plain != "sk-ant-oat01-secret" {
		t.Fatalf("decrypt: %q %v", plain, err)
	}
	if _, err := c.Decrypt("v1", ct, domain.AAD(8)); err == nil {
		t.Fatal("AAD mismatch must fail decryption")
	}
	if _, err := c.Decrypt("v9", ct, domain.AAD(7)); err == nil {
		t.Fatal("unknown key id must fail")
	}
	ct2, _, _ := c.Encrypt("sk-ant-oat01-secret", domain.AAD(7))
	if ct2 == ct {
		t.Fatal("nonce reuse")
	}
}

func TestCipher_PreviousKeyDecryptsAndRekeyPathUsesCurrent(t *testing.T) {
	old, _ := NewCipher(KeyConfig{Current: "old-secret", CurrentID: "v1"})
	ct, _, _ := old.Encrypt("tok", domain.AAD(1))

	rotated, err := NewCipher(KeyConfig{Current: "new-secret", CurrentID: "v2", Previous: "old-secret", PreviousID: "v1"})
	if err != nil {
		t.Fatal(err)
	}
	plain, err := rotated.Decrypt("v1", ct, domain.AAD(1))
	if err != nil || plain != "tok" {
		t.Fatalf("previous key must still decrypt: %q %v", plain, err)
	}
	_, kid, _ := rotated.Encrypt("tok", domain.AAD(1))
	if kid != "v2" {
		t.Fatalf("new ciphertexts must carry the current key id, got %q", kid)
	}
	a, _ := NewCipher(KeyConfig{Current: "same", CurrentID: "a"})
	b, _ := NewCipher(KeyConfig{Current: "same", CurrentID: "b"})
	ct, _, _ = a.Encrypt("x", "")
	if _, err := b.Decrypt("b", ct, ""); err == nil {
		t.Fatal("two key ids on one secret must not share an AES key")
	}
}

func TestCipher_LegacyRowsFromEarlierPoolScheme(t *testing.T) {
	legacy, err := legacycrypto.EncryptString("dev-only-model-provider-secret", "sk-ant-oat01-legacy")
	if err != nil {
		t.Fatal(err)
	}
	c, _ := NewCipher(KeyConfig{Current: "new", CurrentID: "v1", LegacySecret: "dev-only-model-provider-secret"})
	plain, err := c.Decrypt(domain.LegacyKeyID, legacy, domain.AAD(3))
	if err != nil || plain != "sk-ant-oat01-legacy" {
		t.Fatalf("legacy decrypt: %q %v", plain, err)
	}
	none, _ := NewCipher(KeyConfig{Current: "new", CurrentID: "v1"})
	if _, err := none.Decrypt(domain.LegacyKeyID, legacy, ""); err == nil {
		t.Fatal("legacy row without MODEL_PROVIDER_SECRET must error")
	}
}

func TestNewCipher_RefusesBadConfig(t *testing.T) {
	if _, err := NewCipher(KeyConfig{Current: "", CurrentID: "v1"}); err == nil {
		t.Fatal("empty key must be refused")
	}
	if _, err := NewCipher(KeyConfig{Current: "k", CurrentID: ""}); err == nil {
		t.Fatal("empty key id must be refused")
	}
	if _, err := NewCipher(KeyConfig{Current: "k", CurrentID: domain.LegacyKeyID}); err == nil {
		t.Fatal("the legacy key id is reserved")
	}
	if _, err := NewCipher(KeyConfig{Current: "k", CurrentID: "v2", Previous: "p"}); err == nil {
		t.Fatal("a previous key without an id must be refused")
	}
}

func TestNewCipher_RefusesAmbiguousRotation(t *testing.T) {
	if _, err := NewCipher(KeyConfig{Current: "new", CurrentID: "v1", Previous: "old", PreviousID: "v1"}); err == nil {
		t.Fatal("previous key id equal to the current id must be refused")
	}
	if _, err := NewCipher(KeyConfig{Current: "new", CurrentID: "v2", Previous: "old", PreviousID: domain.LegacyKeyID}); err == nil {
		t.Fatal("the legacy key id is reserved and cannot name a previous key")
	}
}

func TestNewValidator_RefusesOffAllowlistTargets(t *testing.T) {
	for _, bad := range []string{"http://api.anthropic.com/v1", "https://evil.example.com/v1", "", "not a url"} {
		if _, err := NewValidator(bad, []string{"api.anthropic.com"}); err == nil {
			t.Fatalf("validation target %q must be refused", bad)
		}
	}
	if _, err := NewValidator("https://api.anthropic.com/v1", []string{"api.anthropic.com"}); err != nil {
		t.Fatal(err)
	}
}
