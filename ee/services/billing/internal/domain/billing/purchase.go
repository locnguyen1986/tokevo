package billing

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"
	"time"

	"tokevo/contract/billingcontract"
)

type PurchaseOperation struct {
	ID                                string
	SubjectID                         string
	WalletID                          string
	ClientOpKey                       string
	RequestHash                       string
	DepositID                         string
	Provider                          ProviderName
	ProviderIdempotencyKey            string
	ProviderIdempotencyKeySent        string
	ProviderConfirmRequest            []byte
	ProviderConfirmIdempotencyKeySent string
	ProviderRequest                   []byte
	Response                          []byte
	CreatedAt                         time.Time
	UpdatedAt                         time.Time
	UpdatedAge                        time.Duration
}

func CheckoutIdempotencyKey(depositID string) string {
	return "deposit-checkout:" + depositID
}

func CustomerIdempotencyKey(walletID string) string {
	return "wallet:" + walletID + ":customer:v1"
}

func HashPurchaseRequest(currency string, principalMinor int64) string {
	var b strings.Builder
	write := func(s string) {
		b.WriteString(strconv.Itoa(len(s)))
		b.WriteByte(':')
		b.WriteString(s)
	}
	write("v1")
	write(strings.ToUpper(currency))
	write(strconv.FormatInt(principalMinor, 10))
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

type PurchaseRequestTerms struct {
	Currency          string
	PrincipalMinor    int64
	Kind              DepositKind
	PaymentMethodID   string
	SavePaymentMethod bool
	OffSession        bool
}

func HashPurchaseRequestTerms(t PurchaseRequestTerms) string {
	var b strings.Builder
	write := func(s string) {
		b.WriteString(strconv.Itoa(len(s)))
		b.WriteByte(':')
		b.WriteString(s)
	}
	write("v2")
	write(strings.ToUpper(t.Currency))
	write(strconv.FormatInt(t.PrincipalMinor, 10))
	write(string(t.Kind))
	write(strings.TrimSpace(t.PaymentMethodID))
	write(strconv.FormatBool(t.SavePaymentMethod))
	write(strconv.FormatBool(t.OffSession))
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

func ErrPurchaseKeyConflict(key string) *ProtocolError {
	return &ProtocolError{
		Code: CodePurchaseKeyConflict, Status: http.StatusConflict,
		Message: "client operation key " + key +
			" was already used for a purchase with different terms; use a new key",
		Rule: "B3-purchase-idempotency", Alert: billingcontract.AlertWarn, NoStore: true,
	}
}
