package orgprovisioning

import (
	"errors"
	"strings"
	"time"

	"tokevo/contract/billingcontract"
)

var (
	ErrNotFound = errors.New("org provisioning intent not found")

	ErrVersionConflict = errors.New("org provisioning intent was modified concurrently")

	ErrSubjectRequired = errors.New("activation requires both organization_id and billing_subject_id")

	ErrSubjectMismatch = errors.New("billing subject disagrees with the one already recorded for this intent")

	ErrSubjectMalformed = errors.New("billing subject is not a canonical org_<16 hex> identifier")

	ErrDeadlineExpired = errors.New("provisioning deadline must be extended before an expired intent is retried")

	ErrReasonMismatch = errors.New("failure reason disagrees with the one already recorded for this intent")

	ErrReadBackIncomplete = errors.New("auth-side provisioning read-back is incomplete; retry once the mirror, membership and owner grant have all arrived")

	ErrKeyBindingInconsistent = errors.New("keys of this intent do not all carry the activated organization and billing subject")
)

type Intent struct {
	ID               string
	OwnerUserID      int64
	State            billingcontract.ProvisioningState
	FailureReason    billingcontract.ProvisioningFailureReason
	OrganizationID   int64
	BillingSubjectID string
	DeadlineAt       time.Time
	StateVersion     int64
	ActivatedAt      *time.Time
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

func (i Intent) Live() bool {
	switch i.State {
	case billingcontract.ProvisioningRequested,
		billingcontract.ProvisioningCore,
		billingcontract.ProvisioningBoth:
		return true
	default:
		return false
	}
}

func (i Intent) Expired(now time.Time) bool {
	return i.Live() && now.After(i.DeadlineAt)
}

type Transition struct {
	ExpectedVersion  int64
	State            billingcontract.ProvisioningState
	Reason           billingcontract.ProvisioningFailureReason
	OrganizationID   int64
	BillingSubjectID string
}

func Validate(current Intent, req Transition) error {
	req.BillingSubjectID = strings.TrimSpace(req.BillingSubjectID)
	if err := billingcontract.CheckProvisioningTransition(current.State, req.State, req.Reason); err != nil {
		return err
	}
	if req.ExpectedVersion > 0 && req.ExpectedVersion != current.StateVersion {
		return ErrVersionConflict
	}
	if req.BillingSubjectID != "" && current.BillingSubjectID != "" &&
		req.BillingSubjectID != current.BillingSubjectID {
		return ErrSubjectMismatch
	}
	if req.OrganizationID != 0 && current.OrganizationID != 0 &&
		req.OrganizationID != current.OrganizationID {
		return ErrSubjectMismatch
	}
	if req.BillingSubjectID != "" && !billingcontract.ValidBillingSubjectID(req.BillingSubjectID) {
		return ErrSubjectMalformed
	}

	orgID, subject := effective(current, req)
	switch req.State {
	case billingcontract.ProvisioningCore:
		if subject == "" {
			return ErrSubjectRequired
		}
	case billingcontract.ProvisioningBoth:
		if orgID == 0 || subject == "" {
			return ErrSubjectRequired
		}
	case billingcontract.ProvisioningActive:
		if orgID == 0 || subject == "" {
			return ErrSubjectRequired
		}
	case billingcontract.ProvisioningUnset, billingcontract.ProvisioningRequested,
		billingcontract.ProvisioningBlocked, billingcontract.ProvisioningFailed,
		billingcontract.ProvisioningAbandoned:
	}
	return nil
}

func effective(current Intent, req Transition) (int64, string) {
	orgID := req.OrganizationID
	if orgID == 0 {
		orgID = current.OrganizationID
	}
	subject := strings.TrimSpace(req.BillingSubjectID)
	if subject == "" {
		subject = current.BillingSubjectID
	}
	return orgID, subject
}

func Merge(current Intent, req Transition, now time.Time, retryDeadline time.Time) Intent {
	next := current
	next.State = req.State
	next.FailureReason = req.Reason
	if req.OrganizationID != 0 {
		next.OrganizationID = req.OrganizationID
	}
	if subject := strings.TrimSpace(req.BillingSubjectID); subject != "" {
		next.BillingSubjectID = subject
	}
	if req.State == billingcontract.ProvisioningRequested && !retryDeadline.IsZero() {
		next.DeadlineAt = retryDeadline
	}
	next.StateVersion = current.StateVersion + 1
	next.UpdatedAt = now
	if req.State == billingcontract.ProvisioningActive && next.ActivatedAt == nil {
		stamp := now
		next.ActivatedAt = &stamp
	}
	return next
}
