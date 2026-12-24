package billing

import (
	"errors"
	"regexp"

	"tokevo/contract/billingcontract"
)

var subjectIDPattern = regexp.MustCompile(`^org_[0-9a-f]{16}$`)

var ErrInvalidSubjectID = errors.New("billing: billing_subject_id must match ^org_[0-9a-f]{16}$ (BS-2)")

func ValidateSubjectID(id string) error {
	if !subjectIDPattern.MatchString(id) {
		return ErrInvalidSubjectID
	}
	return nil
}

type SubjectState string

const (
	SubjectActive        SubjectState = "ACTIVE"
	SubjectArchived      SubjectState = "ARCHIVED"
	SubjectPendingDelete SubjectState = "PENDING_DELETE"
	SubjectDeleted       SubjectState = "DELETED"
	SubjectMergedAway    SubjectState = "MERGED_AWAY"
	SubjectAbsent        SubjectState = ""
)

func (s SubjectState) IsTerminal() bool {
	return s == SubjectDeleted || s == SubjectMergedAway
}

func (s SubjectState) AdmitsPaid() bool { return s == SubjectActive }
func (s SubjectState) AdmitsFree() bool { return s == SubjectActive }

func (s SubjectState) AdmitsDeposits() bool {
	return s == SubjectActive || s == SubjectArchived
}

func AllSubjectStates() []SubjectState {
	return []SubjectState{SubjectActive, SubjectArchived, SubjectPendingDelete, SubjectDeleted, SubjectMergedAway}
}

type LifecycleEventKind string

const (
	EventOrgCreated         LifecycleEventKind = "org.created"
	EventOrgArchived        LifecycleEventKind = "org.archived"
	EventOrgUnarchived      LifecycleEventKind = "org.unarchived"
	EventOrgDeleteRequested LifecycleEventKind = "org.delete_requested"
	EventOrgDeleteCancelled LifecycleEventKind = "org.delete_cancelled"
	EventOrgDeleted         LifecycleEventKind = "org.deleted"
	EventOrgMerged          LifecycleEventKind = "org.merged"
	EventOrgRenamed         LifecycleEventKind = "org.renamed"
)

func AllLifecycleEventKinds() []LifecycleEventKind {
	return []LifecycleEventKind{
		EventOrgCreated, EventOrgArchived, EventOrgUnarchived,
		EventOrgDeleteRequested, EventOrgDeleteCancelled,
		EventOrgDeleted, EventOrgMerged, EventOrgRenamed,
	}
}

var lifecycleTargetState = map[LifecycleEventKind]SubjectState{
	EventOrgCreated:         SubjectActive,
	EventOrgArchived:        SubjectArchived,
	EventOrgUnarchived:      SubjectActive,
	EventOrgDeleteRequested: SubjectPendingDelete,
	EventOrgDeleteCancelled: SubjectActive,
	EventOrgDeleted:         SubjectDeleted,
	EventOrgMerged:          SubjectMergedAway,
}

func TargetStateFor(kind LifecycleEventKind) (state SubjectState, preserving bool, known bool) {
	if kind == EventOrgRenamed {
		return SubjectAbsent, true, true
	}
	s, ok := lifecycleTargetState[kind]
	return s, false, ok
}

var allowedEvents = map[SubjectState]map[LifecycleEventKind]bool{
	SubjectAbsent: {
		EventOrgCreated: true,
		EventOrgDeleted: true,
		EventOrgMerged:  true,
	},
	SubjectActive: {
		EventOrgCreated:         true,
		EventOrgUnarchived:      true,
		EventOrgDeleteCancelled: true,
		EventOrgArchived:        true,
		EventOrgDeleteRequested: true,
		EventOrgMerged:          true,
		EventOrgDeleted:         false,
	},
	SubjectArchived: {
		EventOrgUnarchived:      true,
		EventOrgDeleteRequested: true,
		EventOrgMerged:          true,
	},
	SubjectPendingDelete: {
		EventOrgDeleteCancelled: true,
		EventOrgUnarchived:      true,
		EventOrgDeleted:         true,
	},
	SubjectDeleted:    {},
	SubjectMergedAway: {},
}

type LifecycleOutcomeKind string

const (
	LifecycleApplied   LifecycleOutcomeKind = "applied"
	LifecycleDuplicate LifecycleOutcomeKind = "duplicate"
	LifecycleStale     LifecycleOutcomeKind = "stale"
	LifecycleRefused   LifecycleOutcomeKind = "refused"
)

type LifecycleDecision struct {
	Outcome          LifecycleOutcomeKind
	Reason           string
	NextState        SubjectState
	CreatesTombstone bool
}

func DecideLifecycle(current SubjectState, recordedVersion int64, kind LifecycleEventKind, eventVersion int64, alreadySeen bool) LifecycleDecision {
	if alreadySeen {
		return LifecycleDecision{Outcome: LifecycleDuplicate, NextState: current}
	}
	target, preserving, known := TargetStateFor(kind)
	if !known {
		return LifecycleDecision{
			Outcome: LifecycleRefused,
			Reason:  "unknown lifecycle event kind " + string(kind) + " (BS-16)",
		}
	}
	if current != SubjectAbsent && eventVersion <= recordedVersion {
		return LifecycleDecision{
			Outcome:   LifecycleStale,
			Reason:    "subject_version does not exceed the recorded version (BS-11a)",
			NextState: current,
		}
	}
	if preserving {
		if current == SubjectAbsent {
			return LifecycleDecision{
				Outcome: LifecycleRefused,
				Reason:  "org.renamed for an unknown subject has no state to preserve (BS-11d)",
			}
		}
		return LifecycleDecision{Outcome: LifecycleApplied, NextState: current}
	}
	if !allowedEvents[current][kind] {
		return LifecycleDecision{
			Outcome: LifecycleRefused,
			Reason: string(kind) + " is not admissible from " + string(orAbsent(current)) +
				" (BS-11); it would assert " + string(target),
		}
	}
	return LifecycleDecision{
		Outcome:          LifecycleApplied,
		NextState:        target,
		CreatesTombstone: current == SubjectAbsent && target.IsTerminal(),
	}
}

func orAbsent(s SubjectState) SubjectState {
	if s == SubjectAbsent {
		return "(absent)"
	}
	return s
}

type AliasKind string

const (
	AliasCoreOrgNumericID  AliasKind = "core_org_numeric_id"
	AliasAuthOrgNumericID  AliasKind = "auth_org_numeric_id"
	AliasLegacyOrgPublicID AliasKind = "legacy_org_public_id"
	AliasMergedFromSubject AliasKind = "merged_from_subject"
	AliasExternalCustomer  AliasKind = "external_customer_ref"
	AliasStripeCustomerID  AliasKind = "stripe_customer_id"
)

type AliasResolution string

const (
	AliasResolved AliasResolution = "resolved"
	AliasGone     AliasResolution = "gone"
	AliasUnknown  AliasResolution = "unknown"
)

var (
	_ = billingcontract.AuthorizationActive
	_ = billingcontract.EffectSpendCapture
)
