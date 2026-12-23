package billing

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"time"

	"tokevo/contract/billingcontract"
)

const CapabilityTokenBytes = 32

func NewCapabilityToken() (token, hash string, err error) {
	b := make([]byte, CapabilityTokenBytes)
	if _, err := rand.Read(b); err != nil {
		return "", "", ErrInternal("mint capability token", err)
	}
	token = base64.RawURLEncoding.EncodeToString(b)
	return token, HashCapabilityToken(token), nil
}

func HashCapabilityToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func VerifyCapabilityToken(storedHash string, expiresAt *time.Time, presented string, now time.Time) error {
	if storedHash == "" || presented == "" || expiresAt == nil {
		return errInvalidCapability()
	}
	if now.After(*expiresAt) {
		return errInvalidCapability()
	}
	got := HashCapabilityToken(presented)
	if subtle.ConstantTimeCompare([]byte(got), []byte(storedHash)) != 1 {
		return errInvalidCapability()
	}
	return nil
}

func errInvalidCapability() *ProtocolError {
	return &ProtocolError{
		Code: CodeInvalidCapability, Status: http.StatusNotFound,
		Message: "this checkout link is not valid",
		Alert:   billingcontract.AlertNone, NoStore: true,
	}
}
