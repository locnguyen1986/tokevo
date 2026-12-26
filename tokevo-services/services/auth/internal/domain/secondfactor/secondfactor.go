package secondfactor

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1" //nolint:gosec // G505: RFC 6238 authenticators default to HMAC-SHA-1
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
)

const (
	Digits            = 6
	Period            = 30
	SkewSteps         = 1
	SecretBytes       = 20
	RecoveryCodeCount = 10
	recoveryBytes     = 10
	recoveryLength    = 16
	issuerName        = "Tokevo"
)

var (
	ErrInvalidCode     = errors.New("the code is not valid")
	ErrLocked          = errors.New("too many failed attempts; the account is locked")
	ErrExpired         = errors.New("the sign-in has expired")
	ErrAlreadyEnabled  = errors.New("an authenticator is already set up")
	ErrNotEnabled      = errors.New("no authenticator is set up")
	ErrNotStarted      = errors.New("authenticator set-up has not been started")
	ErrRequired        = errors.New("an authenticator is required for platform administrators")
	ErrNotAvailable    = errors.New("this account has no password to protect")
	ErrNotSupported    = errors.New("authenticators are not available on this deployment")
	ErrStateSuperseded = errors.New("the authenticator changed meanwhile")
)

type Factor struct {
	Secret        string
	Sealed        string
	ConfirmedAt   *time.Time
	RecoveryCodes int
}

func (f Factor) Confirmed() bool { return f.ConfirmedAt != nil }

type Pending struct {
	Setup     bool
	Token     string
	ExpiresIn time.Duration
}

func (p *Pending) Error() string {
	if p.Setup {
		return "an authenticator must be set up before signing in"
	}
	return "an authenticator code is required to finish signing in"
}

var encoding = base32.StdEncoding.WithPadding(base32.NoPadding)

func NewSecret() (string, error) {
	raw := make([]byte, SecretBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("authenticator secret: %w", err)
	}
	return encoding.EncodeToString(raw), nil
}

func URI(secret, account string) string {
	label := url.PathEscape(issuerName + ":" + account)
	return fmt.Sprintf("otpauth://totp/%s?secret=%s&issuer=%s&algorithm=SHA1&digits=%d&period=%d", label, secret, issuerName, Digits, Period)
}

func Step(at time.Time) int64 { return at.Unix() / Period }

func CodeAt(secret string, step int64) (string, error) {
	key, err := encoding.DecodeString(secret)
	if err != nil || len(key) == 0 {
		return "", errors.New("authenticator secret is malformed")
	}
	var counter [8]byte
	binary.BigEndian.PutUint64(counter[:], uint64(step)) //nolint:gosec // G115: steps count from 1970 and are positive
	mac := hmac.New(sha1.New, key)
	mac.Write(counter[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	value := binary.BigEndian.Uint32(sum[offset:offset+4]) & 0x7fffffff
	return fmt.Sprintf("%0*d", Digits, value%1_000_000), nil
}

func MatchStep(secret, code string, now time.Time) (int64, bool, error) {
	current := Step(now)
	matched, found := int64(0), 0
	for step := current - SkewSteps; step <= current+SkewSteps; step++ {
		want, err := CodeAt(secret, step)
		if err != nil {
			return 0, false, err
		}
		if equal := subtle.ConstantTimeCompare([]byte(want), []byte(code)); equal == 1 {
			matched, found = step, 1
		}
	}
	return matched, found == 1, nil
}

func NormalizeCode(raw string) (code string, recovery, ok bool) {
	if len(raw) > 64 {
		return "", false, false
	}
	compact := strings.ToUpper(strings.NewReplacer(" ", "", "-", "").Replace(raw))
	switch len(compact) {
	case Digits:
		for _, r := range compact {
			if r < '0' || r > '9' {
				return "", false, false
			}
		}
		return compact, false, true
	case recoveryLength:
		if _, err := encoding.DecodeString(compact); err != nil {
			return "", false, false
		}
		return compact, true, true
	}
	return "", false, false
}

func NewRecoveryCodes() ([]string, error) {
	codes := make([]string, 0, RecoveryCodeCount)
	for range RecoveryCodeCount {
		raw := make([]byte, recoveryBytes)
		if _, err := rand.Read(raw); err != nil {
			return nil, fmt.Errorf("recovery codes: %w", err)
		}
		text := encoding.EncodeToString(raw)
		codes = append(codes, strings.Join([]string{text[:4], text[4:8], text[8:12], text[12:]}, "-"))
	}
	return codes, nil
}
