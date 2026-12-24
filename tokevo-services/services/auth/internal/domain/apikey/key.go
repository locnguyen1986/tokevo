package apikey

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"tokevo/contract/billingcontract"
)

const (
	SourceCLI      = "cli"
	SourceManual   = "manual"
	SourceSystem   = "system"
	SourceKeycloak = "keycloak"
)

type Kind string

const (
	KindInference  Kind = "inference"
	KindManagement Kind = "management"
)

const (
	StatusActive   = "active"
	StatusRevoked  = "revoked"
	StatusExpired  = "expired"
	StatusDisabled = "disabled"
)

const (
	DisabledReasonOrgMembershipDisabled = "org_membership_disabled"
	DisabledReasonOrgMembershipRemoved  = "org_membership_removed"
)

func (k Key) DisabledByOrganization() bool {
	return k.DisabledReason == DisabledReasonOrgMembershipDisabled || k.DisabledReason == DisabledReasonOrgMembershipRemoved
}

var (
	ErrDisabledByOrganization = errors.New("this api key was disabled because your membership in its organization was disabled or removed; an organization owner or admin must re-enable the membership")
	ErrDefaultTeamUnavailable = errors.New("the key owner is not an active member of the selected team in this organization; choose an available team or create a new key")
	ErrNotFound               = errors.New("api key not found")
	ErrNotRevoked             = errors.New("api key must be revoked before deletion")
	ErrInvalidKind            = errors.New("api key kind must be 'inference' or 'management'")
	ErrRevoked                = errors.New("api key is revoked")
	ErrConflict               = errors.New("api key was modified concurrently; retry")
	ErrAgentRevisionStale     = errors.New("api key agent assignment changed since it was read; reload and retry")
	ErrAgentNotApplicable     = errors.New("agent assignment applies to inference keys only")

	ErrOrganizationRequired = errors.New("organization_id is required: the caller belongs to more than one organization")

	ErrNotOrgMember = errors.New("caller is not an active member of the requested organization")

	ErrBindingImmutable = errors.New("api key organization binding is immutable; revoke the key and create a new one in the target organization")

	ErrBindingRequired = errors.New("api key must be bound to an organization before its other properties can be changed")

	ErrOrgProvisioningPending = errors.New("organization provisioning is still in progress for this api key")

	ErrOrgProvisioningFailed = errors.New("organization provisioning failed for this api key")

	ErrInvalidRequest = errors.New("invalid api key request")
)

type Key struct {
	InstallationID   string
	ClientName       string
	ReplaceKeyID     string
	IssuanceLimits   IssuanceLimits
	DefaultTeamID    int64
	AttributedTeamID int64
	ServiceAccountID int64
	TeamID           int64
	PrincipalUserID  int64
	ActorUserID      int64
	ID               string
	UserID           int64
	OrganizationID   int64
	Name             string
	Prefix           string
	Suffix           string
	Hash             string
	Source           string
	Kind             Kind
	IsSystem         bool
	ExpiresAt        time.Time
	RevokedAt        *time.Time
	DisabledAt       *time.Time
	DisabledReason   string
	LastUsedAt       *time.Time
	CreatedAt        time.Time
	UpdatedAt        time.Time

	BillingSubjectID string

	ProvisioningIntentID string

	ProvisioningState string

	AgentType       string
	AgentLabel      string
	AgentID         string
	AgentRevision   int64
	AgentAssignedAt *time.Time

	AllowedIPs []string
}

func (k Key) AgentAssigned() bool {
	return k.AgentType != ""
}

func (k Key) Unbound() bool {
	return strings.TrimSpace(k.BillingSubjectID) == ""
}

func (k Key) BindingState() billingcontract.BindingState {
	pending := k.ProvisioningIntentID != "" &&
		!billingcontract.ProvisioningUsableForInference(billingcontract.ProvisioningState(k.ProvisioningState))
	return billingcontract.DeriveBindingState(!k.Unbound(), pending)
}

func (k Key) ProvisioningRefusal() billingcontract.ProvisioningRefusal {
	if k.BindingState() != billingcontract.BindingPendingOrg {
		return billingcontract.ProvisioningRefusal{}
	}
	return billingcontract.ProvisioningRefusalFor(billingcontract.ProvisioningState(k.ProvisioningState))
}

func RequireBoundForMutation(key Key) error {
	if key.Unbound() {
		return ErrBindingRequired
	}
	return nil
}

func RequireBoundForEnable(key Key) error {
	return RequireBoundForMutation(key)
}

func Hash(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func NormalizeKind(raw string) (Kind, error) {
	switch Kind(strings.ToLower(strings.TrimSpace(raw))) {
	case "":
		return KindInference, nil
	case KindInference:
		return KindInference, nil
	case KindManagement:
		return KindManagement, nil
	default:
		return "", ErrInvalidKind
	}
}

func Status(key Key, now time.Time) string {
	switch {
	case key.RevokedAt != nil:
		return StatusRevoked
	case now.After(key.ExpiresAt):
		return StatusExpired
	case key.DisabledAt != nil:
		return StatusDisabled
	default:
		return StatusActive
	}
}

type ProviderAPIKey struct {
	ID             int64
	OrganizationID int64
	ProviderID     string
	EncryptedKey   string
	CreatedAt      time.Time
	UpdatedAt      time.Time
	DeletedAt      *time.Time
}
