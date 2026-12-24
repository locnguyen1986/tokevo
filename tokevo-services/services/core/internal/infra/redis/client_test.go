package redis

import (
	"testing"

	"tokevo/core/internal/config"
)

func TestBuildOptionsAcceptsARedisURL(t *testing.T) {
	cfg := &config.Config{RedisPoolSize: 7, RedisMinIdleConns: 1, RedisPassword: "from-env"}
	opts, err := buildOptions(cfg, "redis://redis:6379/3")
	if err != nil {
		t.Fatal(err)
	}
	if len(opts.Addrs) != 1 || opts.Addrs[0] != "redis:6379" || opts.DB != 3 || opts.PoolSize != 7 {
		t.Fatalf("redis:// URL parsed as %+v", opts)
	}
	if opts.Password != "from-env" {
		t.Fatal("REDIS_PASSWORD applies when the URL carries none")
	}
	opts, err = buildOptions(cfg, "rediss://user:pw@cache.internal:6380/0")
	if err != nil {
		t.Fatal(err)
	}
	if opts.Addrs[0] != "cache.internal:6380" || opts.Password != "pw" || opts.Username != "user" || opts.TLSConfig == nil {
		t.Fatalf("rediss:// URL parsed as %+v", opts)
	}
	if _, err := buildOptions(cfg, "redis://host:6379/notadb"); err == nil {
		t.Fatal("a malformed URL must be refused")
	}
	opts, err = buildOptions(&config.Config{RedisMode: "single"}, "a:6379, b:6379")
	if err != nil || len(opts.Addrs) != 1 || opts.Addrs[0] != "a:6379" {
		t.Fatalf("host:port form: %+v %v", opts, err)
	}
}

func TestBuildOptionsHonoursTheMode(t *testing.T) {
	for _, url := range []string{"cfg.cache.internal:6379", "rediss://cfg.cache.internal:6379/4"} {
		opts, err := buildOptions(&config.Config{RedisMode: "cluster", RedisDB: 4}, url)
		if err != nil || !opts.IsClusterMode || opts.DB != 0 {
			t.Fatalf("cluster at %s: %+v %v", url, opts, err)
		}
		opts, err = buildOptions(&config.Config{}, url)
		if err != nil || opts.IsClusterMode {
			t.Fatalf("single at %s: %+v %v", url, opts, err)
		}
		if _, err := buildOptions(&config.Config{RedisMode: "clustre"}, url); err == nil {
			t.Fatalf("an unknown mode is accepted for %s", url)
		}
	}
	sentinel := &config.Config{RedisMode: "sentinel", RedisSentinelMasterName: "main"}
	if opts, err := buildOptions(sentinel, "a:26379,b:26379"); err != nil || opts.MasterName != "main" || len(opts.Addrs) != 2 {
		t.Fatalf("sentinel: %+v %v", opts, err)
	}
	if _, err := buildOptions(sentinel, "redis://a:26379/0"); err == nil {
		t.Fatal("a sentinel address given as a URL would be used as the server itself")
	}
}
