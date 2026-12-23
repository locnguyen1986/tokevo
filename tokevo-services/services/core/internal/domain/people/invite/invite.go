package invite

import (
	"context"
	"errors"
	"strings"
	"time"
)

type Status string

const (
	StatusPending  Status = "pending"
	StatusApproved Status = "approved"
	StatusRejected Status = "rejected"
)

type UserRole string

const (
	RoleInternal    UserRole = "internal"
	RoleInvitedUser UserRole = "invited_users"
)

var InternalEmailDomains = []string{}

const DefaultInviteExpiryHours = 14 * 24

var (
	ErrInviteNotFound      = errors.New("invite not found")
	ErrInviteAlreadyExists = errors.New("invite request already exists for this email")
	ErrInvalidToken        = errors.New("invalid invite token")
	ErrInviteExpired       = errors.New("invite has expired")
	ErrInviteAlreadyUsed   = errors.New("invite has already been used")
)

type InviteRequest struct {
	ID             string
	OrganizationID *uint
	Email          string
	Status         Status
	InviteToken    string
	RequestedAt    time.Time
	ReviewedAt     *time.Time
	ReviewedBy     string
	ExpiresAt      *time.Time
	UsedAt         *time.Time
	Notes          string
	CreatedBy      *uint
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

func (i *InviteRequest) IsExpired() bool {
	if i.ExpiresAt == nil {
		return false
	}
	return time.Now().After(*i.ExpiresAt)
}

func (i *InviteRequest) IsUsed() bool {
	return i.UsedAt != nil
}

func (i *InviteRequest) IsValid() bool {
	return i.Status == StatusApproved && !i.IsExpired() && !i.IsUsed()
}

type InviteResponse struct {
	ID          string     `json:"id"`
	Email       string     `json:"email"`
	Status      string     `json:"status"`
	InviteURL   string     `json:"invite_url,omitempty"`
	RequestedAt time.Time  `json:"requested_at"`
	ReviewedAt  *time.Time `json:"reviewed_at,omitempty"`
	ReviewedBy  string     `json:"reviewed_by,omitempty"`
	ExpiresAt   *time.Time `json:"expires_at,omitempty"`
	UsedAt      *time.Time `json:"used_at,omitempty"`
	Notes       string     `json:"notes,omitempty"`
}

func (i *InviteRequest) ToResponse(baseURL string) InviteResponse {
	resp := InviteResponse{
		ID:          i.ID,
		Email:       i.Email,
		Status:      string(i.Status),
		RequestedAt: i.RequestedAt,
		ReviewedAt:  i.ReviewedAt,
		ReviewedBy:  i.ReviewedBy,
		ExpiresAt:   i.ExpiresAt,
		UsedAt:      i.UsedAt,
		Notes:       i.Notes,
	}
	if i.InviteToken != "" && i.Status == StatusApproved {
		resp.InviteURL = baseURL + "/auth/invite/" + i.InviteToken
	}
	return resp
}

type CreateInviteRequest struct {
	Email string `json:"email" binding:"required,email"`
}

type ApproveInviteRequest struct {
	Notes     string `json:"notes,omitempty"`
	ExpiresIn int    `json:"expires_in,omitempty"`
}

type RejectInviteRequest struct {
	Notes string `json:"notes,omitempty"`
}

type ListInvitesRequest struct {
	Status *Status `form:"status"`
	Search string  `form:"search"`
	Limit  int     `form:"limit"`
	Offset int     `form:"offset"`
}

type ListInvitesResponse struct {
	Invites []InviteResponse `json:"invites"`
	Total   int64            `json:"total"`
	Limit   int              `json:"limit"`
	Offset  int              `json:"offset"`
	HasMore bool             `json:"has_more"`
}

type Repository interface {
	Create(ctx context.Context, inv *InviteRequest) error
	GetByID(ctx context.Context, id string) (*InviteRequest, error)
	GetByEmail(ctx context.Context, email string) (*InviteRequest, error)
	GetByToken(ctx context.Context, token string) (*InviteRequest, error)
	Update(ctx context.Context, inv *InviteRequest) error
	Delete(ctx context.Context, id string) error
	List(ctx context.Context, req ListInvitesRequest) ([]InviteRequest, int64, error)
	CountPending(ctx context.Context) (int64, error)
}

func IsInternalEmail(email string) bool {
	email = strings.ToLower(email)
	parts := strings.Split(email, "@")
	if len(parts) != 2 {
		return false
	}
	domain := parts[1]

	for _, internalDomain := range InternalEmailDomains {
		if domain == internalDomain {
			return true
		}
	}
	return false
}
