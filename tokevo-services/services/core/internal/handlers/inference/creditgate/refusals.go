package creditgate

import (
	"errors"

	"tokevo/contract/billingcontract"
	"tokevo/core/internal/domain/billing/billingadmission"
)

var errCatalogUnavailable = errors.New(
	"creditgate: the price catalog could not be read for this request")

func principalProvisioning(detail string) *billingadmission.Refusal {
	return lookup("principal_provisioning", detail)
}

func lookup(code, detail string) *billingadmission.Refusal {
	for _, r := range billingcontract.AdmissionRefusals() {
		if r.Code == code {
			return &billingadmission.Refusal{
				HTTPStatus: r.HTTPStatus,
				Code:       r.Code,
				RetryAfter: r.RetryAfter,
				Detail:     detail,
			}
		}
	}
	return &billingadmission.Refusal{
		HTTPStatus: 503,
		Code:       billingadmission.CodeBillingUnavailable,
		RetryAfter: true,
		Detail:     detail,
	}
}
