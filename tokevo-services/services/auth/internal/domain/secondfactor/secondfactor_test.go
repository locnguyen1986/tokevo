package secondfactor

import (
	"net/url"
	"strings"
	"testing"
	"time"
)

const rfcSecret = "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"

func TestCodesMatchRFC6238(t *testing.T) {
	for unix, want := range map[int64]string{
		59: "287082", 1111111109: "081804", 1111111111: "050471",
		1234567890: "005924", 2000000000: "279037", 20000000000: "353130",
	} {
		got, err := CodeAt(rfcSecret, Step(time.Unix(unix, 0)))
		if err != nil || got != want {
			t.Errorf("code at %d = %q %v, want %q", unix, got, err, want)
		}
	}
}

func TestMatchStepAllowsOneStepOfDrift(t *testing.T) {
	now := time.Unix(1111111111, 0)
	for drift := int64(-2); drift <= 2; drift++ {
		code, _ := CodeAt(rfcSecret, Step(now)+drift)
		step, ok, err := MatchStep(rfcSecret, code, now)
		if want := drift >= -1 && drift <= 1; err != nil || ok != want || (ok && step != Step(now)+drift) {
			t.Errorf("drift %d: step=%d ok=%v err=%v", drift, step, ok, err)
		}
	}
	if _, _, err := MatchStep("not base32!", "123456", now); err == nil {
		t.Error("a malformed secret must be an error, not a mismatch")
	}
}

func TestNormalizeCode(t *testing.T) {
	codes, err := NewRecoveryCodes()
	if err != nil || len(codes) != RecoveryCodeCount {
		t.Fatalf("%v %v", codes, err)
	}
	seen := map[string]bool{}
	for _, code := range codes {
		if seen[code] {
			t.Fatalf("repeated recovery code")
		}
		seen[code] = true
		plain, recovery, ok := NormalizeCode(" " + strings.ToLower(code) + " ")
		if !ok || !recovery || plain != strings.ReplaceAll(code, "-", "") {
			t.Fatalf("recovery code %q → %q %v %v", code, plain, recovery, ok)
		}
	}
	if code, recovery, ok := NormalizeCode("123 456"); code != "123456" || recovery || !ok {
		t.Fatalf("%q %v %v", code, recovery, ok)
	}
	for _, bad := range []string{"", "12345", "1234567", "12a456", "１２３４５６", "0000-0000-0000-0000", strings.Repeat("1", 100)} {
		if _, _, ok := NormalizeCode(bad); ok {
			t.Errorf("%q must be refused", bad)
		}
	}
}

func TestURI(t *testing.T) {
	secret, err := NewSecret()
	if err != nil || len(secret) != 32 {
		t.Fatalf("%q %v", secret, err)
	}
	u, err := url.Parse(URI(secret, "a+b@example.com"))
	if err != nil {
		t.Fatal(err)
	}
	if u.Scheme != "otpauth" || u.Host != "totp" || u.Path != "/Tokevo:a+b@example.com" || u.Query().Get("secret") != secret || u.Query().Get("issuer") != "Tokevo" {
		t.Fatalf("%s", u)
	}
}
