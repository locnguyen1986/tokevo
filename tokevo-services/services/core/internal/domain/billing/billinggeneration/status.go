package billinggeneration

import "tokevo/contract/billingcontract"

func DeriveStatus(hasAttempt bool, attemptState, admissionKind string, hasResolution bool) Status {
	if !hasAttempt {
		return StatusNotBilled
	}
	if attemptState == string(billingcontract.AttemptCancelled) {
		return StatusCancelled
	}
	if admissionKind != string(billingcontract.AdmissionCreditAuthorized) {
		return StatusNotBilled
	}
	if hasResolution {
		return StatusFinal
	}
	return StatusPending
}
