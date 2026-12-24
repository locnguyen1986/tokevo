package shedlock

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type Lock struct {
	pool  *pgxpool.Pool
	owner string
}

func New(pool *pgxpool.Pool, owner string) (*Lock, error) {
	if pool == nil {
		return nil, errors.New("shedlock: a connection pool is required")
	}
	if strings.TrimSpace(owner) == "" {
		host, err := os.Hostname()
		if err != nil || host == "" {
			host = "unknown"
		}
		owner = host
	}
	return &Lock{pool: pool, owner: owner}, nil
}

func (l *Lock) Owner() string { return l.owner }

func (l *Lock) Acquire(ctx context.Context, name string, atMostFor time.Duration, now time.Time) (bool, error) {
	if strings.TrimSpace(name) == "" {
		return false, errors.New("shedlock: a lock name is required")
	}
	if atMostFor <= 0 {
		return false, errors.New("shedlock: atMostFor must be positive")
	}
	tag, err := l.pool.Exec(ctx, `
INSERT INTO shedlock (name, lock_until, locked_at, locked_by)
VALUES ($1, $2, $3, $4)
ON CONFLICT (name) DO UPDATE
  SET lock_until = EXCLUDED.lock_until,
      locked_at  = EXCLUDED.locked_at,
      locked_by  = EXCLUDED.locked_by
  WHERE shedlock.lock_until <= $3`,
		name, now.Add(atMostFor), now, l.owner)
	if err != nil {
		return false, fmt.Errorf("shedlock: acquire %s: %w", name, err)
	}
	return tag.RowsAffected() > 0, nil
}

func (l *Lock) Release(ctx context.Context, name string, atLeastFor time.Duration, acquiredAt, now time.Time) error {
	until := acquiredAt.Add(atLeastFor)
	if now.After(until) {
		until = now
	}
	if _, err := l.pool.Exec(ctx, `
UPDATE shedlock SET lock_until = $2
WHERE name = $1 AND locked_by = $3 AND locked_at = $4`,
		name, until, l.owner, acquiredAt); err != nil {
		return fmt.Errorf("shedlock: release %s: %w", name, err)
	}
	return nil
}

func (l *Lock) Guarded(
	ctx context.Context, name string,
	atMostFor, atLeastFor time.Duration,
	now func() time.Time,
	fn func(context.Context) error,
) (bool, error) {
	acquiredAt := now()
	ok, err := l.Acquire(ctx, name, atMostFor, acquiredAt)
	if err != nil || !ok {
		return false, err
	}
	defer func() {
		rctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = l.Release(rctx, name, atLeastFor, acquiredAt, now())
	}()
	return true, fn(ctx)
}
