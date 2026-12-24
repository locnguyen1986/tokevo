package inference

import (
	"net"
	"net/http"
	"net/url"
	"time"

	"tokevo/core/internal/domain/routing/computer"
)

var upstreamTransport = &http.Transport{
	Proxy: http.ProxyFromEnvironment,
	DialContext: (&net.Dialer{
		Timeout: 10 * time.Second, KeepAlive: 30 * time.Second,
	}).DialContext,
	ForceAttemptHTTP2:     true,
	MaxIdleConns:          1024,
	MaxIdleConnsPerHost:   64,
	IdleConnTimeout:       90 * time.Second,
	TLSHandshakeTimeout:   10 * time.Second,
	ExpectContinueTimeout: time.Second,
}

type computerTransport struct {
	computers *computer.Relay
}

func (t computerTransport) serves(rawURL string) bool {
	u, err := url.Parse(rawURL)
	return err == nil && t.computers.Serves(u.Host)
}

func (t computerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if t.computers.Serves(req.URL.Host) {
		return t.computers.RoundTrip(req)
	}
	return upstreamTransport.RoundTrip(req)
}

func newUpstreamClient(computers *computer.Relay) *http.Client {
	var transport http.RoundTripper = upstreamTransport
	if computers != nil {
		transport = computerTransport{computers: computers}
	}
	return &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }, Transport: transport}
}
