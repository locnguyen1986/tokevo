package invite

import (
	"context"
	"errors"
	"net/mail"
	"strings"
	"time"
)

type Status string

const (
	StatusPending  Status = "pending"
	StatusApproved Status = "approved"
	StatusRejected Status = "rejected"
	StatusUsed     Status = "used"
)

func (s Status) IsValid() bool {
	switch s {
	case StatusPending, StatusApproved, StatusRejected, StatusUsed:
		return true
	}
	return false
}

const DefaultExpiry = 14 * 24 * time.Hour

var (
	ErrInvalidEmail    = errors.New("invite: email is invalid")
	ErrInvalidStatus   = errors.New("invite: status is invalid")
	ErrNotFound        = errors.New("invite: not found")
	ErrAlreadyExists   = errors.New("invite: a pending request already exists for this email")
	ErrAlreadyReviewed = errors.New("invite: request has already been reviewed")
	ErrAlreadyUsed     = errors.New("invite: token has already been used")
	ErrExpired         = errors.New("invite: token has expired")
	ErrInvalidToken    = errors.New("invite: token is invalid")
)

type Role string

const (
	RoleAdmin        Role = "admin"
	RoleBillingAdmin Role = "billing_admin"
	RoleMember       Role = "member"
)

func (r Role) IsValid() bool {
	switch r {
	case RoleAdmin, RoleBillingAdmin, RoleMember:
		return true
	}
	return false
}

type Invite struct {
	ID          string     `json:"id"`
	Email       string     `json:"email"`
	Status      Status     `json:"status"`
	InviteToken string     `json:"invite_token,omitempty"`
	RequestedAt time.Time  `json:"requested_at"`
	ReviewedAt  *time.Time `json:"reviewed_at,omitempty"`
	ReviewedBy  *int64     `json:"reviewed_by,omitempty"`
	ExpiresAt   *time.Time `json:"expires_at,omitempty"`
	UsedAt      *time.Time `json:"used_at,omitempty"`
	Notes       string     `json:"notes,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`

	OrganizationID        *int64     `json:"organization_id,omitempty"`
	RoleName              Role       `json:"role_name,omitempty"`
	InvitedByUserID       *int64     `json:"invited_by_user_id,omitempty"`
	OrganizationName      string     `json:"organization_name,omitempty"`
	TeamIDs               []int64    `json:"team_ids"`
	DeliveryStatus        string     `json:"delivery_status"`
	DeliveryAttempts      int        `json:"delivery_attempts"`
	DeliveryError         string     `json:"delivery_error,omitempty"`
	DeliveredAt           *time.Time `json:"delivered_at,omitempty"`
	AcceptedByUserID      *int64     `json:"accepted_by_user_id,omitempty"`
	AcceptanceCompletedAt *time.Time `json:"acceptance_completed_at,omitempty"`
}

type EmailSender interface {
	SendInvitation(ctx context.Context, invitation Invite) error
}

func (i Invite) IsOrganizationInvite() bool {
	return i.OrganizationID != nil && *i.OrganizationID > 0
}

type CreateRequestInput struct {
	Email string
	Notes string
}

type ApproveInput struct {
	ExpiresAt *time.Time
	Notes     string
}

type RejectInput struct {
	Notes string
}

type CreateOrgInviteInput struct {
	Email            string
	OrganizationID   int64
	Role             Role
	InvitedBy        int64
	ExpiresAt        *time.Time
	OrganizationName string
	TeamIDs          []int64
}

var (
	ErrInvalidRole    = errors.New("invite: role must be admin, billing_admin or member")
	ErrInvalidOrg     = errors.New("invite: organization_id is required")
	ErrWrongRecipient = errors.New("invite: this invitation was issued to a different address")
	ErrNotOrgInvite   = errors.New("invite: not an organization invitation")
	ErrInvalidTeams   = errors.New("invite: choose at most 100 distinct positive team IDs")
)

func (in *CreateOrgInviteInput) Validate() error {
	email, err := NormalizeEmail(in.Email)
	if err != nil {
		return err
	}
	in.Email = email
	if in.OrganizationID <= 0 {
		return ErrInvalidOrg
	}
	if in.Role == "" {
		in.Role = RoleMember
	}
	if !in.Role.IsValid() {
		return ErrInvalidRole
	}
	if err := ValidateTeamIDs(in.TeamIDs); err != nil {
		return err
	}
	in.OrganizationName = strings.TrimSpace(in.OrganizationName)
	if len(in.OrganizationName) > 255 {
		return ErrInvalidOrg
	}
	return nil
}

func ValidateTeamIDs(ids []int64) error {
	if len(ids) > 100 {
		return ErrInvalidTeams
	}
	seen := make(map[int64]bool, len(ids))
	for _, id := range ids {
		if id <= 0 || seen[id] {
			return ErrInvalidTeams
		}
		seen[id] = true
	}
	return nil
}

func NormalizeEmail(raw string) (string, error) {
	value := strings.ToLower(strings.TrimSpace(raw))
	if value == "" {
		return "", ErrInvalidEmail
	}
	if parsed, err := mail.ParseAddress(value); err != nil || parsed.Address != value {
		return "", ErrInvalidEmail
	}
	return value, nil
}

func (in *CreateRequestInput) Validate() error {
	email, err := NormalizeEmail(in.Email)
	if err != nil {
		return err
	}
	in.Email = email
	in.Notes = strings.TrimSpace(in.Notes)
	return nil
}
