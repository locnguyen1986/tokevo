package inference

import (
	"context"
	"errors"
	"net/http/httptrace"

	"tokevo/core/internal/domain/routing/inferencemetrics"
)

func streamEndReason(clientGone, upstreamFailed, idleFired bool, upstreamErr error) string {
	switch {
	case clientGone:
		return inferencemetrics.StreamEndClientGone
	case idleFired:
		return inferencemetrics.StreamEndIdleTimeout
	case errors.Is(upstreamErr, context.DeadlineExceeded):
		return inferencemetrics.StreamEndMaxLifetime
	case upstreamFailed:
		return inferencemetrics.StreamEndUpstreamError
	default:
		return inferencemetrics.StreamEndComplete
	}
}

var upstreamConnTrace = &httptrace.ClientTrace{
	GotConn: func(info httptrace.GotConnInfo) {
		inferencemetrics.ObserveUpstreamConn(info.Reused)
	},
}
