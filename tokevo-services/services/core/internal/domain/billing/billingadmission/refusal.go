package billingadmission

import (
	"fmt"

	"tokevo/contract/billingcontract"
)

type Refusal struct {
	HTTPStatus int
	Code       string
	RetryAfter bool
	Detail     string
}

func (r *Refusal) Error() string {
	if r == nil {
		return "<nil refusal>"
	}
	return fmt.Sprintf("admission refused: %d %s (%s)", r.HTTPStatus, r.Code, r.Detail)
}

func refusalFor(code, detail string) *Refusal {
	for _, r := range billingcontract.AdmissionRefusals() {
		if r.Code == code {
			return &Refusal{
				HTTPStatus: r.HTTPStatus,
				Code:       r.Code,
				RetryAfter: r.RetryAfter,
				Detail:     detail,
			}
		}
	}
	return &Refusal{
		HTTPStatus: 503,
		Code:       "billing_unavailable",
		RetryAfter: true,
		Detail:     fmt.Sprintf("unclassified refusal code %q: %s", code, detail),
	}
}

const (
	CodeInsufficientCredit = "insufficient_credit"

	CodeBillingFrozen = "billing_frozen"

	CodeBillingUnavailable = "billing_unavailable"

	CodeNotSafelyBillable = billingcontract.CodeNotSafelyBillable
)
