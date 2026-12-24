package creditgate

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"tokevo/contract/billingcontract"
	"tokevo/core/internal/domain/billing/billingadmission"
	"tokevo/core/internal/domain/limits/usagelimits"
	"tokevo/core/internal/domain/routing/inferencemetrics"
	"tokevo/core/internal/handlers/inference/refusaldialect"
	"tokevo/core/internal/handlers/inference/usagelimitguard"
)

type RefusalError struct {
	Refusal *billingadmission.Refusal
}

func (e *RefusalError) Error() string {
	if e == nil || e.Refusal == nil {
		return "billing admission refused"
	}
	return e.Refusal.Error()
}

func Refused(err error) (*billingadmission.Refusal, bool) {
	var re *RefusalError
	if errors.As(err, &re) && re != nil && re.Refusal != nil {
		return re.Refusal, true
	}
	return nil, false
}

func IsAdmissionRefusal(err error) bool {
	if _, ok := Refused(err); ok {
		return true
	}
	var exceeded *usagelimits.LimitExceededError
	return errors.As(err, &exceeded) && exceeded != nil && exceeded.Result != nil
}

const retryAfterSeconds = 5

type billingDetail struct {
	Code string `json:"code"`

	Retryable bool `json:"retryable"`

	RetryAfterSeconds int `json:"retry_after_seconds,omitempty"`

	BalanceURL string `json:"balance_url,omitempty"`
	TopUpURL   string `json:"top_up_url,omitempty"`
}

const (
	balancePath = "/v1/billing/credits"
	topUpPath   = "/v1/billing/deposits"
)

func WriteAdmissionRefusal(c *gin.Context, err error) bool {
	if err == nil {
		return false
	}
	if refusal, ok := Refused(err); ok {
		inferencemetrics.ObserveReject(inferencemetrics.StageCredit, refusal.Code)
		WriteRefusal(c, refusal)
		return true
	}
	if usagelimitguard.WriteLimitExceeded(c, err) {
		inferencemetrics.ObserveReject(inferencemetrics.StageCredit, inferencemetrics.CodeUsageLimitExceeded)
		return true
	}
	return false
}

func WriteRefusal(c *gin.Context, refusal *billingadmission.Refusal) {
	if c == nil || refusal == nil {
		return
	}
	status := refusal.HTTPStatus
	if status < 400 {
		status = http.StatusServiceUnavailable
	}

	detail := billingDetail{Code: refusal.Code, Retryable: refusal.RetryAfter}
	if refusal.RetryAfter {
		detail.RetryAfterSeconds = retryAfterSeconds
		c.Header("Retry-After", strconv.Itoa(retryAfterSeconds))
	}
	if refusal.Code == billingadmission.CodeInsufficientCredit {
		detail.BalanceURL = balancePath
		detail.TopUpURL = topUpPath
	}

	c.JSON(status, refusaldialect.Envelope(refusaldialect.Of(c), status,
		refusal.Code, ClientMessage(refusal), gin.H{"billing": detail}))
}

func ClientMessage(refusal *billingadmission.Refusal) string {
	if refusal == nil {
		return "billing admission refused"
	}
	switch refusal.Code {
	case billingadmission.CodeInsufficientCredit:
		return "Insufficient credit for this request. Add funds and retry; see " + balancePath +
			" for the current balance."
	case billingadmission.CodeBillingFrozen:
		return "This organization's billing is frozen pending review of a payment dispute. " +
			"Balances remain visible and deposits are accepted; inference is refused until the " +
			"freeze is lifted."
	case billingcontract.CodeNotSafelyBillable:
		if refusal.Detail != "" {
			return "This request cannot be safely priced: " + refusal.Detail
		}
		return "This request cannot be safely priced, so it was refused rather than served at an " +
			"unbounded cost."
	case "principal_provisioning":
		return "This credential's organization is still being provisioned for billing. Retry " +
			"shortly."
	default:
		return "Billing is temporarily unable to authorize this request. This is not a statement " +
			"about your balance; retry shortly."
	}
}
