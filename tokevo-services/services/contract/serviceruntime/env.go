package serviceruntime

import (
	"net"
	"os"
	"strconv"
	"strings"
)

func Env(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func IntEnv(key string, fallback int) int {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	return v
}

// ListenAddr is the address a service listens on for a port. HTTP_HOST empty
// (the default) means every interface, which containers need; Tokevo Lite
// sets 127.0.0.1 so its internal services are never reachable from outside.
func ListenAddr(port int) string {
	return net.JoinHostPort(Env("HTTP_HOST", ""), strconv.Itoa(port))
}

func BoolEnv(key string) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(key))) {
	case "1", "t", "true", "yes", "y", "on":
		return true
	default:
		return false
	}
}
