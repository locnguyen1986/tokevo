package apikey

import "context"

type Identity struct {
	OrganizationID int64
	TeamID         int64
	UserID         string
	Email          string
	KeyID          string
}

type Validator interface {
	ValidateAPIKey(ctx context.Context, rawKey, callerIP string) (*Identity, bool, error)
}
