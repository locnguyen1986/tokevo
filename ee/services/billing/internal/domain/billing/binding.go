package billing

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"tokevo/contract/billingcontract"
)

const DepositBindingVersion = "v1"

const BindingMetadataKey = "tokevo_binding"

const minBindingSecretLen = 32

type DepositBinding struct {
	DepositID    string
	SubjectID    string
	GrossMinor   int64
	QuoteVersion string
}

func (b DepositBinding) Message() string {
	var sb strings.Builder
	write := func(s string) {
		sb.WriteString(strconv.Itoa(len(s)))
		sb.WriteByte(':')
		sb.WriteString(s)
	}
	write(DepositBindingVersion)
	write(b.DepositID)
	write(b.SubjectID)
	write(strconv.FormatInt(b.GrossMinor, 10))
	write(b.QuoteVersion)
	return sb.String()
}

type DepositBinder struct {
	secrets [][]byte
}

func NewDepositBinder(secrets []string) (DepositBinder, error) {
	var out DepositBinder
	for _, raw := range secrets {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		if len(s) < minBindingSecretLen {
			return DepositBinder{}, errors.New(
				"billing: a deposit binding secret must be at least " +
					strconv.Itoa(minBindingSecretLen) + " characters")
		}
		out.secrets = append(out.secrets, []byte(s))
	}
	return out, nil
}

func (b DepositBinder) Enabled() bool { return len(b.secrets) > 0 }

func (b DepositBinder) Sign(binding DepositBinding) string {
	if !b.Enabled() {
		return ""
	}
	mac := hmac.New(sha256.New, b.secrets[0])
	mac.Write([]byte(binding.Message()))
	return hex.EncodeToString(mac.Sum(nil))
}

func (b DepositBinder) Verify(binding DepositBinding, presented string) bool {
	if !b.Enabled() || presented == "" {
		return false
	}
	want, err := hex.DecodeString(presented)
	if err != nil || len(want) != sha256.Size {
		return false
	}
	msg := []byte(binding.Message())
	for _, secret := range b.secrets {
		mac := hmac.New(sha256.New, secret)
		mac.Write(msg)
		if hmac.Equal(mac.Sum(nil), want) {
			return true
		}
	}
	return false
}

func BindingOf(d Deposit) DepositBinding {
	return DepositBinding{
		DepositID:    d.DepositID,
		SubjectID:    d.SubjectID,
		GrossMinor:   d.Quote.GrossMinor,
		QuoteVersion: d.Quote.ScheduleID,
	}
}

func ErrUnboundProviderObject(depositID, detail string) *ProtocolError {
	return &ProtocolError{
		Code: CodeVerificationFailed, Status: http.StatusConflict,
		Message: "refusing to credit deposit " + depositID +
			" from provider metadata alone: " + detail,
		Rule: "B3-binding", Alert: billingcontract.AlertPage, Terminal: true,
	}
}
