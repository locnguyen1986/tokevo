package mcpgrant

import (
	"context"
	"errors"
	"time"
)

var (
	ErrInvalidRedirectURI    = errors.New("invalid_redirect_uri")
	ErrInvalidClientMetadata = errors.New("invalid_client_metadata")
	ErrInvalidClient         = errors.New("invalid_client")
)

type RegisteredClient struct {
	ID           string
	Name         string
	RedirectURIs []string
	CreatedAt    time.Time
	LastUsedAt   *time.Time
}

type ClientStore interface {
	CreateMCPClient(context.Context, RegisteredClient) error
	MCPClient(ctx context.Context, id string) (RegisteredClient, error)
	TouchMCPClient(ctx context.Context, id string, now time.Time) (bool, error)
}
