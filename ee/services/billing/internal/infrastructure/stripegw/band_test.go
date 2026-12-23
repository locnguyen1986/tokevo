package stripegw

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func durationSeconds(s int) time.Duration { return time.Duration(s) * time.Second }

func TestBandMismatchRefusesBoot(t *testing.T) {
	cases := []struct {
		name        string
		band        Band
		key         string
		wantErr     bool
		wantMention string
	}{
		{"test band, test key", BandTest, "sk_test_abc123", false, ""},
		{"live band, live key", BandLive, "sk_live_abc123", false, ""},
		{"test band, restricted test key", BandTest, "rk_test_abc123", false, ""},
		{"live band, restricted live key", BandLive, "rk_live_abc123", false, ""},
		{
			"live band, TEST key: revenue that does not exist",
			BandLive, "sk_test_abc123", true, "does not exist",
		},
		{
			"test band, LIVE key: real customers charged",
			BandTest, "sk_live_abc123", true, "real customers",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := VerifyBandAgainstKey(tc.band, tc.key)
			if tc.wantErr && err == nil {
				t.Fatal("expected a boot refusal")
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("unexpected refusal: %v", err)
			}
			if err == nil {
				return
			}
			if !errors.Is(err, ErrBandMismatch) {
				t.Errorf("error does not wrap ErrBandMismatch: %v", err)
			}
			if !strings.Contains(err.Error(), tc.wantMention) {
				t.Errorf("message should explain the consequence (%q): %v", tc.wantMention, err)
			}
		})
	}
}

func TestUnreadableKeyRefusesBoot(t *testing.T) {
	for _, key := range []string{"", "not-a-key", "pk_live_abc", "AQIDBAUGBwgJ=="} {
		if err := VerifyBandAgainstKey(BandLive, key); err == nil {
			t.Errorf("key %q has no readable band and must be refused", key)
		}
	}
	if BandOfKey("pk_test_abc") != "" {
		t.Error("a publishable key is not a secret key and must not read as a band")
	}
}

func TestUndeclaredBandRefusesBoot(t *testing.T) {
	if _, err := ParseBand(""); err == nil {
		t.Fatal("an undeclared band must be an error, never a default")
	}
	if _, err := ParseBand("staging"); err == nil {
		t.Fatal("an unknown band must be refused rather than mapped")
	}
	for raw, want := range map[string]Band{
		"test": BandTest, "TEST": BandTest, " live ": BandLive, "Live": BandLive,
	} {
		got, err := ParseBand(raw)
		if err != nil || got != want {
			t.Errorf("ParseBand(%q) = (%q, %v), want %q", raw, got, err, want)
		}
	}
	if err := VerifyBandAgainstKey("", "sk_live_abc"); err == nil {
		t.Fatal("VerifyBandAgainstKey must refuse an undeclared band")
	}
}

func TestNewRefusesAMismatchedGateway(t *testing.T) {
	if _, err := New(Config{SecretKey: "sk_test_abc", Band: BandLive}); err == nil {
		t.Fatal("New must refuse a band/key mismatch")
	}
	if _, err := New(Config{SecretKey: "", Band: BandTest}); err == nil {
		t.Fatal("New must refuse an empty secret key")
	}
	gw, err := New(Config{SecretKey: "sk_test_abc", Band: BandTest})
	if err != nil {
		t.Fatalf("a matching band and key must build: %v", err)
	}
	if gw.Livemode() {
		t.Error("a test-band gateway must report livemode=false")
	}
	live, err := New(Config{SecretKey: "sk_live_abc", Band: BandLive})
	if err != nil {
		t.Fatal(err)
	}
	if !live.Livemode() {
		t.Error("a live-band gateway must report livemode=true")
	}
}

func TestSessionTTLIsBoundedByStripesWindow(t *testing.T) {
	for _, ttl := range []int{1, 60, 29 * 60, 25 * 3600} {
		_, err := New(Config{
			SecretKey:  "sk_test_abc",
			Band:       BandTest,
			SessionTTL: durationSeconds(ttl),
		})
		if err == nil {
			t.Errorf("a %ds session TTL is outside Stripe's window and must be refused", ttl)
		}
	}
	for _, ttl := range []int{30 * 60, 3600, 24 * 3600} {
		if _, err := New(Config{
			SecretKey:  "sk_test_abc",
			Band:       BandTest,
			SessionTTL: durationSeconds(ttl),
		}); err != nil {
			t.Errorf("a %ds session TTL is inside Stripe's window: %v", ttl, err)
		}
	}
}
