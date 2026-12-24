package billingoutbox

import (
	"encoding/json"
	"fmt"
	"regexp"
	"time"

	"github.com/google/uuid"
)

type EventKind string

const (
	KindOrgCreated EventKind = "org.created"

	KindOrgRenamed EventKind = "org.renamed"

	KindOrgArchived EventKind = "org.archived"

	KindOrgUnarchived EventKind = "org.unarchived"

	KindOrgDeleteRequested EventKind = "org.delete_requested"

	KindOrgDeleteCancelled EventKind = "org.delete_cancelled"

	KindOrgDeleted EventKind = "org.deleted"

	KindOrgMerged EventKind = "org.merged"
)

func AllEventKinds() []EventKind {
	return []EventKind{
		KindOrgCreated,
		KindOrgRenamed,
		KindOrgArchived,
		KindOrgUnarchived,
		KindOrgDeleteRequested,
		KindOrgDeleteCancelled,
		KindOrgDeleted,
		KindOrgMerged,
	}
}

func (k EventKind) Valid() bool {
	for _, c := range AllEventKinds() {
		if c == k {
			return true
		}
	}
	return false
}

var subjectShape = regexp.MustCompile(`^org_[0-9a-f]{16}$`)

func ValidateSubject(id string) error {
	if !subjectShape.MatchString(id) {
		return fmt.Errorf("billingoutbox: %q is not a billing subject id; A0 BS-1 requires the "+
			"core organizations.public_id form org_<16 lowercase hex>, and BS-3 forbids a numeric "+
			"org id from appearing in a financial row", id)
	}
	return nil
}

const SubjectVersionField = "subject_version"

type Event struct {
	EventID uuid.UUID

	Kind EventKind

	BillingSubjectID string

	SubjectVersion uint64

	Payload json.RawMessage

	Attempts      int
	NextAttemptAt time.Time
	LastError     string
	CreatedAt     time.Time
	DispatchedAt  *time.Time
}

func (e Event) Delivered() bool { return e.DispatchedAt != nil }

type EmitRequest struct {
	Kind             EventKind
	BillingSubjectID string
	Fields           map[string]any
}

func (r EmitRequest) Validate() error {
	if !r.Kind.Valid() {
		return fmt.Errorf("billingoutbox: unknown event kind %q; the set is closed (BS-16) "+
			"because BS-18 forbids a financial consumer from inferring a lifecycle fact", r.Kind)
	}
	if err := ValidateSubject(r.BillingSubjectID); err != nil {
		return err
	}
	if _, taken := r.Fields[SubjectVersionField]; taken {
		return fmt.Errorf("billingoutbox: %s is assigned by the allocator, not by the caller "+
			"(BS-11a); a caller-supplied version is not monotone", SubjectVersionField)
	}
	return nil
}

func OrgCreated(subject, name, slug string, createdAt time.Time, createdBy string, isPersonal bool) EmitRequest {
	return EmitRequest{
		Kind:             KindOrgCreated,
		BillingSubjectID: subject,
		Fields: map[string]any{
			"billing_subject_id": subject,
			"created_at":         createdAt.UTC(),
			"created_by":         createdBy,
			"name":               name,
			"slug":               slug,
			"is_personal":        isPersonal,
		},
	}
}

func OrgRenamed(subject, name, slug string) EmitRequest {
	return EmitRequest{
		Kind:             KindOrgRenamed,
		BillingSubjectID: subject,
		Fields: map[string]any{
			"billing_subject_id": subject,
			"name":               name,
			"slug":               slug,
		},
	}
}

func OrgArchived(subject string, archivedAt time.Time, actor string) EmitRequest {
	return EmitRequest{
		Kind:             KindOrgArchived,
		BillingSubjectID: subject,
		Fields: map[string]any{
			"billing_subject_id": subject,
			"archived_at":        archivedAt.UTC(),
			"actor":              actor,
		},
	}
}

func OrgUnarchived(subject, actor string) EmitRequest {
	return EmitRequest{
		Kind:             KindOrgUnarchived,
		BillingSubjectID: subject,
		Fields: map[string]any{
			"billing_subject_id": subject,
			"actor":              actor,
		},
	}
}

func OrgDeleteRequested(subject string, requestedAt time.Time, actor string, graceUntil time.Time) EmitRequest {
	return EmitRequest{
		Kind:             KindOrgDeleteRequested,
		BillingSubjectID: subject,
		Fields: map[string]any{
			"billing_subject_id": subject,
			"requested_at":       requestedAt.UTC(),
			"actor":              actor,
			"grace_until":        graceUntil.UTC(),
		},
	}
}

func OrgDeleteCancelled(subject, actor string) EmitRequest {
	return EmitRequest{
		Kind:             KindOrgDeleteCancelled,
		BillingSubjectID: subject,
		Fields: map[string]any{
			"billing_subject_id": subject,
			"actor":              actor,
		},
	}
}

func OrgDeleted(subject string, deletedAt time.Time, actor string) EmitRequest {
	return EmitRequest{
		Kind:             KindOrgDeleted,
		BillingSubjectID: subject,
		Fields: map[string]any{
			"billing_subject_id": subject,
			"deleted_at":         deletedAt.UTC(),
			"actor":              actor,
		},
	}
}

func OrgMerged(fromSubject, intoSubject string, mergedAt time.Time, actor string) EmitRequest {
	return EmitRequest{
		Kind:             KindOrgMerged,
		BillingSubjectID: fromSubject,
		Fields: map[string]any{
			"from_subject_id": fromSubject,
			"into_subject_id": intoSubject,
			"merged_at":       mergedAt.UTC(),
			"actor":           actor,
		},
	}
}
