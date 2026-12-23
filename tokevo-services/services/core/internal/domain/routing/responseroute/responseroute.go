package responseroute

import (
	"context"
	"time"
)

type Route struct {
	ResponseID      string
	ProviderID      uint
	UserID          uint
	OrganizationID  *uint
	ModelPublicID   string
	OrgCredentialID *int64
	CreatedAt       time.Time
}

type Repository interface {
	Save(ctx context.Context, r Route) error
	Find(ctx context.Context, responseID string, userID uint) (*Route, error)
	Prune(ctx context.Context, before time.Time) (int64, error)
}
