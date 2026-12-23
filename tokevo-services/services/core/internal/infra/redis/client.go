// Package redis builds a shared redis.UniversalClient from the
// REDIS_* environment variables.
//
// REDIS_MODE selects the topology:
//
//   - "single"   (default): connects to the first address in REDIS_URL.
//   - "sentinel": REDIS_SENTINEL_MASTER_NAME identifies the master; all
//     addresses in REDIS_URL are treated as sentinels.
//   - "cluster":  every address in REDIS_URL is a cluster node, and one
//     address (a managed cluster's configuration endpoint) is enough; DB is
//     forced to 0 because Redis Cluster does not support multiple DBs.
//
// REDIS_URL is a comma-separated list of host:port pairs, or one redis:// or
// rediss:// URL. The URL form works in single and cluster mode.
package redis

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/redis/go-redis/extra/redisotel/v9"
	goredis "github.com/redis/go-redis/v9"

	"tokevo/core/internal/config"
)

// Instrument attaches OpenTelemetry tracing hooks to a redis client so
// each command becomes a CLIENT span (db.system=redis). Gated on
// OTEL_ENABLED to keep the hot path untouched when tracing is off.
// Best-effort: a hook failure never breaks the client. Safe on nil.
//
// Exported so the per-cache backends that build their own client from a
// legacy *_REDIS_URL (trustplanecache) can instrument it too.
func Instrument(c goredis.UniversalClient) {
	if c == nil || !otelEnabled() {
		return
	}
	_ = redisotel.InstrumentTracing(c)
}

func otelEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("OTEL_ENABLED"))) {
	case "1", "t", "true", "yes", "y", "on":
		return true
	default:
		return false
	}
}

// NewUniversalClient builds the client from cfg. It returns (nil, nil) when
// REDIS_URL is unset, and an error when a configured Redis does not answer, so
// the caller can choose another backend.
func NewUniversalClient(cfg *config.Config) (goredis.UniversalClient, error) {
	if cfg == nil {
		return nil, nil
	}
	url := strings.TrimSpace(cfg.RedisURL)
	if url == "" {
		return nil, nil
	}
	opts, err := buildOptions(cfg, url)
	if err != nil {
		return nil, err
	}
	c := goredis.NewUniversalClient(opts)
	Instrument(c)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.Ping(ctx).Err(); err != nil {
		_ = c.Close()
		return nil, fmt.Errorf("redis ping: %w", err)
	}
	return c, nil
}

func buildOptions(cfg *config.Config, url string) (*goredis.UniversalOptions, error) {
	// A single redis:// or rediss:// URL (the form .env.shared.example and
	// the per-cache *_REDIS_URL variables use) is parsed as a URL rather than
	// dialled as a literal "host:port": its address, password, DB and TLS
	// come from the URL, and the REDIS_* pool settings still apply.
	if lower := strings.ToLower(strings.TrimSpace(url)); strings.HasPrefix(lower, "redis://") || strings.HasPrefix(lower, "rediss://") {
		parsed, err := goredis.ParseURL(strings.TrimSpace(url))
		if err != nil {
			return nil, fmt.Errorf("invalid REDIS_URL: %w", err)
		}
		cluster := false
		switch strings.ToLower(strings.TrimSpace(cfg.RedisMode)) {
		case "single", "":
		case "cluster":
			cluster, parsed.DB = true, 0
		case "sentinel":
			return nil, errors.New("REDIS_MODE=sentinel needs REDIS_URL as host:port addresses, not a redis:// URL")
		default:
			return nil, fmt.Errorf("invalid REDIS_MODE %q: expected single, sentinel or cluster", cfg.RedisMode)
		}
		password := parsed.Password
		if password == "" {
			password = cfg.RedisPassword
		}
		return &goredis.UniversalOptions{
			Addrs:           []string{parsed.Addr},
			Username:        parsed.Username,
			Password:        password,
			DB:              parsed.DB,
			IsClusterMode:   cluster,
			TLSConfig:       parsed.TLSConfig,
			PoolSize:        cfg.RedisPoolSize,
			MinIdleConns:    cfg.RedisMinIdleConns,
			MaxRetries:      3,
			MinRetryBackoff: 8 * time.Millisecond,
			MaxRetryBackoff: 512 * time.Millisecond,
			DialTimeout:     5 * time.Second,
			ReadTimeout:     3 * time.Second,
			WriteTimeout:    3 * time.Second,
			PoolTimeout:     4 * time.Second,
		}, nil
	}
	addrs := splitAddrs(url)
	db := cfg.RedisDB
	masterName, cluster := "", false

	switch strings.ToLower(strings.TrimSpace(cfg.RedisMode)) {
	case "cluster":
		// Redis Cluster requires DB 0; silently coerce so a stale env
		// var doesn't sink the boot.
		db, cluster = 0, true
	case "sentinel":
		masterName = strings.TrimSpace(cfg.RedisSentinelMasterName)
		if masterName == "" {
			return nil, errors.New("REDIS_SENTINEL_MASTER_NAME is required when REDIS_MODE=sentinel")
		}
	case "single", "":
		if len(addrs) > 1 {
			addrs = addrs[:1]
		}
	default:
		return nil, fmt.Errorf("invalid REDIS_MODE %q: expected single, sentinel or cluster", cfg.RedisMode)
	}

	return &goredis.UniversalOptions{
		Addrs:            addrs,
		Password:         cfg.RedisPassword,
		DB:               db,
		IsClusterMode:    cluster,
		MasterName:       masterName,
		SentinelPassword: cfg.RedisSentinelPassword,
		PoolSize:         cfg.RedisPoolSize,
		MinIdleConns:     cfg.RedisMinIdleConns,
		MaxRetries:       3,
		MinRetryBackoff:  8 * time.Millisecond,
		MaxRetryBackoff:  512 * time.Millisecond,
		DialTimeout:      5 * time.Second,
		ReadTimeout:      3 * time.Second,
		WriteTimeout:     3 * time.Second,
		PoolTimeout:      4 * time.Second,
	}, nil
}

func splitAddrs(url string) []string {
	parts := strings.Split(url, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
