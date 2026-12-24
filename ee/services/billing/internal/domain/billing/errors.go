package billing

import (
	"errors"
	"net/http"

	"tokevo/contract/billingcontract"
)

type ProtocolError struct {
	Code               string
	Status             int
	Message            string
	Rule               string
	Alert              billingcontract.AlertLevel
	NoStore            bool
	Retryable          bool
	Conditions         []string
	BlockedOnDepositID string
	Terminal           bool

	wrapped error
}

func (e *ProtocolError) Error() string {
	if e.Rule != "" {
		return e.Code + " (" + e.Rule + "): " + e.Message
	}
	return e.Code + ": " + e.Message
}

func (e *ProtocolError) Unwrap() error { return e.wrapped }

const (
	CodeInvalidRequest            = "invalid_request"
	CodeInsufficientCredit        = "insufficient_credit"
	CodeBillingFrozen             = "billing_frozen"
	CodeBillingUnavailable        = "billing_unavailable"
	CodeSubjectNotAdmissible      = "subject_not_admissible"
	CodePrincipalProvisioning     = "principal_provisioning"
	CodeWalletNotFound            = "wallet_not_found"
	CodeGrantNotLapsed            = "grant_not_lapsed"
	CodeGrantHasActiveHolds       = "grant_has_active_holds"
	CodeGrantHasRefundReservation = "grant_has_refund_reservation"
	CodeGrantWalletFrozen         = "grant_wallet_frozen"
	CodeInternal                  = "internal_error"
)

func ErrInvalidRequest(msg string) *ProtocolError {
	return &ProtocolError{
		Code: CodeInvalidRequest, Status: http.StatusUnprocessableEntity,
		Message: msg, Alert: billingcontract.AlertNone, NoStore: true,
	}
}

func ErrInsufficient(msg string) *ProtocolError {
	return &ProtocolError{
		Code: CodeInsufficientCredit, Status: http.StatusPaymentRequired,
		Message: msg, Rule: "AZ-30", Alert: billingcontract.AlertNone,
	}
}

func ErrFrozen(msg string) *ProtocolError {
	return &ProtocolError{
		Code: CodeBillingFrozen, Status: http.StatusForbidden,
		Message: msg, Rule: "AZ-30", Alert: billingcontract.AlertNone,
	}
}

func ErrUnavailable(msg string) *ProtocolError {
	return &ProtocolError{
		Code: CodeBillingUnavailable, Status: http.StatusServiceUnavailable,
		Message: msg, Rule: "AZ-31", Alert: billingcontract.AlertWarn, Retryable: true,
	}
}

func ErrSubjectNotAdmissible(state SubjectState) *ProtocolError {
	return &ProtocolError{
		Code: CodeSubjectNotAdmissible, Status: http.StatusForbidden,
		Message: "billing subject is in state " + string(state) + " and refuses new admissions",
		Rule:    "BS-11", Alert: billingcontract.AlertNone,
	}
}

func ErrInternal(msg string, err error) *ProtocolError {
	return &ProtocolError{
		Code: CodeInternal, Status: http.StatusInternalServerError,
		Message: msg, Alert: billingcontract.AlertPage, wrapped: err,
	}
}

func ErrInvariant(rule, msg string) *ProtocolError {
	return &ProtocolError{
		Code: CodeInternal, Status: http.StatusInternalServerError,
		Message: msg, Rule: rule, Alert: billingcontract.AlertPage,
		wrapped: ErrInvariantViolation,
	}
}

func ErrConflict(code, msg, rule string, alert billingcontract.AlertLevel) *ProtocolError {
	return &ProtocolError{
		Code: code, Status: http.StatusConflict,
		Message: msg, Rule: rule, Alert: alert,
	}
}

func AsProtocolError(err error) *ProtocolError {
	if err == nil {
		return nil
	}
	var pe *ProtocolError
	if errors.As(err, &pe) {
		return pe
	}
	switch {
	case errors.Is(err, ErrInsufficientCredit):
		return ErrInsufficient(err.Error())
	case errors.Is(err, ErrInvalidSubjectID):
		return ErrInvalidRequest(err.Error())
	case errors.Is(err, ErrGrantArithmetic), errors.Is(err, ErrInvariantViolation):
		return ErrInternal(err.Error(), err)
	default:
		return ErrInternal("unexpected billing error", err)
	}
}
