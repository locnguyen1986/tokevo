package contract

import "context"

type OrgInvite struct {
	ID                    string  `json:"id"`
	Email                 string  `json:"email"`
	Status                string  `json:"status"`
	Role                  string  `json:"role"`
	OrganizationID        int64   `json:"organization_id"`
	InviteToken           string  `json:"invite_token,omitempty"`
	InvitedBy             *int64  `json:"invited_by_user_id,omitempty"`
	ExpiresAt             string  `json:"expires_at,omitempty"`
	UsedAt                string  `json:"used_at,omitempty"`
	CreatedAt             string  `json:"created_at"`
	TeamIDs               []int64 `json:"team_ids"`
	DeliveryStatus        string  `json:"delivery_status"`
	DeliveryAttempts      int     `json:"delivery_attempts"`
	DeliveryError         string  `json:"delivery_error,omitempty"`
	DeliveredAt           string  `json:"delivered_at,omitempty"`
	AcceptedByUserID      *int64  `json:"accepted_by_user_id,omitempty"`
	AcceptanceCompletedAt string  `json:"acceptance_completed_at,omitempty"`
}

type OrgInviteCoded interface {
	error
	OrgInviteCode() string
}

type OrgInviteDirectory interface {
	Create(ctx context.Context, orgID int64, email, role string, invitedBy int64, options OrgInviteOptions) (OrgInvite, error)

	List(ctx context.Context, orgID int64) ([]OrgInvite, error)

	Revoke(ctx context.Context, orgID int64, id string) error

	Lookup(ctx context.Context, token string) (OrgInvite, error)

	Accept(ctx context.Context, token, email string, userID int64) (OrgInvite, error)
	Complete(ctx context.Context, token string, userID int64) error
	UpdateTeams(ctx context.Context, orgID int64, id string, teamIDs []int64) (OrgInvite, error)
	Deliver(ctx context.Context, orgID int64, id string) (OrgInvite, error)
}

type OrgInviteOptions struct {
	OrganizationName string
	TeamIDs          []int64
}
