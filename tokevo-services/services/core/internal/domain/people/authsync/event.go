package authsync

import (
	"encoding/json"
	"fmt"
	"time"
)

type EventKind string

const (
	KindOrgUpsert       EventKind = "org.upsert"
	KindOrgMemberUpsert EventKind = "org.member.upsert"
	KindOrgMemberRemove EventKind = "org.member.remove"

	KindOrgArchived      EventKind = "org.archived"
	KindOrgUnarchived    EventKind = "org.unarchived"
	KindOrgDeleted       EventKind = "org.deleted"
	KindOrgMerged        EventKind = "org.merged"
	KindTeamOwnerUpsert  EventKind = "team.owner.upsert"
	KindTeamMemberUpsert EventKind = "team.member.upsert"
	KindTeamMemberRemove EventKind = "team.member.remove"
	KindScopePurge       EventKind = "scope.purge"
)

func AllEventKinds() []EventKind {
	return []EventKind{
		KindOrgUpsert,
		KindOrgMemberUpsert,
		KindOrgMemberRemove,
		KindTeamOwnerUpsert,
		KindTeamMemberUpsert,
		KindTeamMemberRemove,
		KindScopePurge,
		KindOrgArchived,
		KindOrgUnarchived,
		KindOrgDeleted,
		KindOrgMerged,
	}
}

func IsOrgLifecycle(kind EventKind) bool {
	switch kind {
	case KindOrgArchived, KindOrgUnarchived, KindOrgDeleted, KindOrgMerged:
		return true
	default:
		return false
	}
}

type Event struct {
	ID            uint
	Kind          EventKind
	Payload       json.RawMessage
	Attempts      int
	NextAttemptAt time.Time
	LastError     string
	CreatedAt     time.Time
	DispatchedAt  *time.Time
}

type OrgUpsertPayload struct {
	ID         uint       `json:"id"`
	PublicID   string     `json:"public_id"`
	Slug       string     `json:"slug"`
	Name       string     `json:"name"`
	ArchivedAt *time.Time `json:"archived_at,omitempty"`
	IsPersonal bool       `json:"is_personal"`
}

type OrgMemberUpsertPayload struct {
	OrgID    uint   `json:"org_id"`
	UserID   uint   `json:"user_id"`
	Role     string `json:"role,omitempty"`
	Disabled *bool  `json:"disabled,omitempty"`
	TeamIDs  []uint `json:"team_ids,omitempty"`
}

type OrgMemberRemovePayload struct {
	OrgID  uint `json:"org_id"`
	UserID uint `json:"user_id"`
}

type TeamOwnerUpsertPayload struct {
	TeamID uint `json:"team_id"`
	UserID uint `json:"user_id"`
	OrgID  uint `json:"organization_id"`
}

type TeamMemberUpsertPayload struct {
	TeamID uint   `json:"team_id"`
	UserID uint   `json:"user_id"`
	OrgID  uint   `json:"organization_id"`
	Role   string `json:"role"`
}

type TeamMemberRemovePayload struct {
	TeamID uint `json:"team_id"`
	UserID uint `json:"user_id"`
}

type ScopePurgePayload struct {
	ScopeKind string `json:"scope_kind"`
	ScopeID   uint   `json:"scope_id"`
}

const SubjectVersionField = "subject_version"

type OrgLifecyclePayload struct {
	OrgID            uint      `json:"org_id"`
	BillingSubjectID string    `json:"billing_subject_id"`
	SubjectVersion   uint64    `json:"subject_version,omitempty"`
	OccurredAt       time.Time `json:"occurred_at"`
	Actor            string    `json:"actor"`
}

type OrgMergedPayload struct {
	FromOrgID            uint      `json:"from_org_id"`
	FromBillingSubjectID string    `json:"from_billing_subject_id"`
	IntoOrgID            uint      `json:"into_org_id"`
	IntoBillingSubjectID string    `json:"into_billing_subject_id"`
	SubjectVersion       uint64    `json:"subject_version,omitempty"`
	OccurredAt           time.Time `json:"occurred_at"`
	Actor                string    `json:"actor"`
}

func StampSubjectVersion(event Event) (json.RawMessage, error) {
	if !IsOrgLifecycle(event.Kind) {
		return event.Payload, nil
	}
	fields := map[string]json.RawMessage{}
	if len(event.Payload) > 0 {
		if err := json.Unmarshal(event.Payload, &fields); err != nil {
			return nil, fmt.Errorf("authsync: decode %s payload for version stamping: %w", event.Kind, err)
		}
	}
	version, err := json.Marshal(uint64(event.ID))
	if err != nil {
		return nil, fmt.Errorf("authsync: encode subject_version: %w", err)
	}
	fields[SubjectVersionField] = version
	stamped, err := json.Marshal(fields)
	if err != nil {
		return nil, fmt.Errorf("authsync: encode %s payload: %w", event.Kind, err)
	}
	return stamped, nil
}
