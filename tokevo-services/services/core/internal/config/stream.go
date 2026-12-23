package config

import "time"

const (
	MinStreamKeepAliveInterval = time.Second
	MaxStreamKeepAliveInterval = 5 * time.Minute
	MinStreamIdleTimeout       = 30 * time.Second
	MaxStreamIdleTimeout       = time.Hour
	MinStreamEarlyCommitAfter  = 10 * time.Second
	MaxStreamEarlyCommitAfter  = 90 * time.Second
)

func ClampStreamSetting(d, lo, hi time.Duration) time.Duration {
	switch {
	case d <= 0:
		return 0
	case d < lo:
		return lo
	case d > hi:
		return hi
	default:
		return d
	}
}
