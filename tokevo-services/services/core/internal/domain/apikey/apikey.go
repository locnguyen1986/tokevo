// Package apikey is core's view of an API key. The auth service owns the keys;
// core asks about one only for telemetry exporters, whose key the gateway
// passes through.
package apikey

import "context"

// Identity is what auth vouches for about a valid key.
type Identity struct {
	OrganizationID int64
	TeamID         int64
	UserID         string
	Email          string
	KeyID          string
}

// Validator asks auth about one key. It reports false for a key auth refuses
// and an error when auth cannot answer.
type Validator interface {
	ValidateAPIKey(ctx context.Context, rawKey string) (*Identity, bool, error)
}
