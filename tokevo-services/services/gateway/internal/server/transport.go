package server

import (
	"context"
	"net"
	"net/http"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

type ctxKey int

const routeClassCtxKey ctxKey = iota

func withRouteClass(r *http.Request, class routeClass) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), routeClassCtxKey, class))
}

func routeClassFrom(ctx context.Context) routeClass {
	if v, ok := ctx.Value(routeClassCtxKey).(routeClass); ok {
		return v
	}
	return classControl
}

func newUpstreamTransport(cfg Config, headerTimeout time.Duration) http.RoundTripper {
	dialer := &net.Dialer{
		Timeout:   cfg.UpstreamConnectTimeout,
		KeepAlive: 30 * time.Second,
	}
	return otelhttp.NewTransport(&http.Transport{
		DialContext:           dialer.DialContext,
		MaxIdleConns:          400,
		MaxIdleConnsPerHost:   200,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   5 * time.Second,
		ExpectContinueTimeout: time.Second,
		ResponseHeaderTimeout: headerTimeout,
	})
}

type classAwareTransport struct {
	byClass  map[routeClass]http.RoundTripper
	fallback http.RoundTripper
}

func newClassAwareTransport(cfg Config) *classAwareTransport {
	inference := newUpstreamTransport(cfg, cfg.TimeoutInference)
	control := newUpstreamTransport(cfg, cfg.TimeoutControl)
	return &classAwareTransport{
		byClass: map[routeClass]http.RoundTripper{
			classInference: inference,
			classIngest:    inference,
			classUpload:    newUpstreamTransport(cfg, cfg.TimeoutInference),
			classBilling:   control,
			classControl:   control,
			classPublic:    control,
		},
		fallback: control,
	}
}

func (t *classAwareTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if rt, ok := t.byClass[routeClassFrom(req.Context())]; ok {
		return rt.RoundTrip(req)
	}
	return t.fallback.RoundTrip(req)
}
