package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"tokevo/auth/internal/domain/mcpgrant"
)

func (s *Store) CreateMCPClient(ctx context.Context, client mcpgrant.RegisteredClient) error {
	uris, err := json.Marshal(client.RedirectURIs)
	if err != nil {
		return fmt.Errorf("encode MCP client redirect URIs: %w", err)
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO mcp_clients (id, name, redirect_uris, created_at)
 VALUES ($1, $2, $3::jsonb, $4)`, client.ID, client.Name, string(uris), client.CreatedAt); err != nil {
		return fmt.Errorf("register MCP client: %w", err)
	}
	return nil
}

func (s *Store) MCPClient(ctx context.Context, id string) (mcpgrant.RegisteredClient, error) {
	client := mcpgrant.RegisteredClient{}
	var uris []byte
	err := s.db.QueryRowContext(ctx, `SELECT id, name, redirect_uris, created_at, last_used_at FROM mcp_clients WHERE id = $1`, id).
		Scan(&client.ID, &client.Name, &uris, &client.CreatedAt, &client.LastUsedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return client, mcpgrant.ErrNotFound
	}
	if err != nil {
		return client, fmt.Errorf("read MCP client: %w", err)
	}
	if err := json.Unmarshal(uris, &client.RedirectURIs); err != nil {
		return client, fmt.Errorf("decode MCP client redirect URIs: %w", err)
	}
	return client, nil
}

func (s *Store) TouchMCPClient(ctx context.Context, id string, now time.Time) (bool, error) {
	result, err := s.db.ExecContext(ctx, `UPDATE mcp_clients SET last_used_at = GREATEST(COALESCE(last_used_at, $2), $2) WHERE id = $1`, id, now)
	if err != nil {
		return false, fmt.Errorf("record MCP client use: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("count MCP client use: %w", err)
	}
	return count == 1, nil
}

const (
	mcpClientCleanupBatch  = 500
	mcpClientCleanupBudget = 20 * mcpClientCleanupBatch
)

func cleanupMCPClients(ctx context.Context, db *sql.DB, now time.Time) error {
	for _, expire := range []struct {
		what, query string
		before      time.Time
	}{
		{"unused", `DELETE FROM mcp_clients WHERE id IN (
 SELECT id FROM mcp_clients WHERE last_used_at IS NULL AND created_at < $1
 ORDER BY created_at LIMIT $2 FOR UPDATE SKIP LOCKED)`, now.Add(-24 * time.Hour)},
		{"stale", `DELETE FROM mcp_clients WHERE id IN (
 SELECT id FROM mcp_clients WHERE last_used_at < $1
 ORDER BY last_used_at LIMIT $2 FOR UPDATE SKIP LOCKED)`, now.Add(-90 * 24 * time.Hour)},
	} {
		for deleted := 0; deleted < mcpClientCleanupBudget; {
			result, err := db.ExecContext(ctx, expire.query, expire.before, mcpClientCleanupBatch)
			if err != nil {
				return fmt.Errorf("expire %s MCP clients: %w", expire.what, err)
			}
			count, err := result.RowsAffected()
			if err != nil {
				return fmt.Errorf("count expired MCP clients: %w", err)
			}
			deleted += int(count)
			if count < mcpClientCleanupBatch {
				break
			}
		}
	}
	return nil
}
