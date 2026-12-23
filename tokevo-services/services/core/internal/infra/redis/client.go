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
