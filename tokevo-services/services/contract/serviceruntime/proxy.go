package serviceruntime

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httputil"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

type ProxyOptions struct {
	TargetURL      string
	TargetName     string
	StripPrefix    string
	UpstreamPrefix string
	ModifyResponse func(*http.Response) error
	ErrorHandler   func(http.ResponseWriter, *http.Request, error)
	Transport      http.RoundTripper
}

func NewReverseProxy(opts ProxyOptions) (gin.HandlerFunc, error) {
	if strings.TrimSpace(opts.TargetURL) == "" {
		return nil, errors.New("target URL is required")
	}
	upstream, err := url.Parse(opts.TargetURL)
	if err != nil || upstream.Scheme == "" || upstream.Host == "" {
		return nil, fmt.Errorf("invalid target URL %q", opts.TargetURL)
	}
	targetName := opts.TargetName
	if targetName == "" {
		targetName = upstream.Host
	}
	transport := opts.Transport
	if transport == nil {
		transport = otelhttp.NewTransport(&http.Transport{
			MaxIdleConns:          400,
			MaxIdleConnsPerHost:   200,
			IdleConnTimeout:       90 * time.Second,
			ResponseHeaderTimeout: 30 * time.Second,
		})
	}
	proxy := &httputil.ReverseProxy{
		Transport:      transport,
		FlushInterval:  -1,
		ModifyResponse: opts.ModifyResponse,
		Director: func(r *http.Request) { //nolint:staticcheck // SA1019: Rewrite alters hop-by-hop and X-Forwarded-* handling; the raw-forwarding contract keeps Director
			r.URL.Scheme = upstream.Scheme
			r.URL.Host = upstream.Host
			r.Host = upstream.Host
			r.URL.Path = RewritePath(r.URL.Path, opts.StripPrefix, opts.UpstreamPrefix)
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			if opts.ErrorHandler != nil {
				opts.ErrorHandler(w, r, err)
				return
			}
			log.Error().
				Err(err).
				Str("method", r.Method).
				Str("path", r.URL.Path).
				Str("target", targetName).
				Str("upstream_url", upstream.String()).
				Msg("proxy error")
			http.Error(w, "bad gateway", http.StatusBadGateway)
		},
	}
	return func(c *gin.Context) {
		proxy.ServeHTTP(c.Writer, c.Request)
	}, nil
}

func MountProxy(router gin.IRoutes, prefix string, handler gin.HandlerFunc) {
	for _, method := range []string{
		http.MethodGet,
		http.MethodPost,
		http.MethodPut,
		http.MethodPatch,
		http.MethodDelete,
		http.MethodHead,
		http.MethodOptions,
	} {
		router.Handle(method, prefix, handler)
		router.Handle(method, prefix+"/*path", handler)
	}
}

func RewritePath(in, stripPrefix, upstreamPrefix string) string {
	out := in
	if stripPrefix != "" && strings.HasPrefix(out, stripPrefix) {
		out = strings.TrimPrefix(out, stripPrefix)
	}
	if out == "" {
		out = "/"
	}
	if upstreamPrefix == "" {
		return out
	}
	return "/" + strings.TrimPrefix(path.Join(upstreamPrefix, out), "/")
}

func PeerReady(ctx context.Context, baseURL string) error {
	if strings.TrimSpace(baseURL) == "" {
		return errors.New("peer URL not configured")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(baseURL, "/")+"/healthz", nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("peer returned status %d", resp.StatusCode)
	}
	return nil
}
