package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

type clientIPResolver struct {
	trusted []*net.IPNet
}

func newClientIPResolver(cidrs []string, setting string) (*clientIPResolver, error) {
	r := &clientIPResolver{}
	for _, raw := range cidrs {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		if !strings.Contains(raw, "/") {
			if ip := net.ParseIP(raw); ip != nil {
				bits := 32
				if ip.To4() == nil {
					bits = 128
				}
				raw = raw + "/" + strconv.Itoa(bits)
			}
		}
		_, network, err := net.ParseCIDR(raw)
		if err != nil {
			return nil, fmt.Errorf("%s: %q is not a valid address or CIDR", setting, raw)
		}
		r.trusted = append(r.trusted, network)
	}
	return r, nil
}

func mustResolver(r *clientIPResolver, err error) *clientIPResolver {
	if err != nil {
		panic(err)
	}
	return r
}

func (r *clientIPResolver) trusts(ip net.IP) bool {
	for _, n := range r.trusted {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

func (r *clientIPResolver) resolve(req *http.Request) string {
	peer := peerIP(req)
	if len(r.trusted) == 0 || peer == nil || !r.trusts(peer) {
		if peer == nil {
			return ""
		}
		return peer.String()
	}
	forwarded := req.Header.Values("X-Forwarded-For")
	if len(forwarded) == 0 {
		return peer.String()
	}
	var chain []string
	for _, v := range forwarded {
		for _, part := range strings.Split(v, ",") {
			if p := strings.TrimSpace(part); p != "" {
				chain = append(chain, p)
			}
		}
	}
	for i := len(chain) - 1; i >= 0; i-- {
		ip := net.ParseIP(chain[i])
		if ip == nil {
			continue
		}
		if !r.trusts(ip) {
			return ip.String()
		}
	}
	if len(chain) > 0 {
		if ip := net.ParseIP(chain[0]); ip != nil {
			return ip.String()
		}
	}
	return peer.String()
}

func peerIP(req *http.Request) net.IP {
	host, _, err := net.SplitHostPort(strings.TrimSpace(req.RemoteAddr))
	if err != nil {
		host = strings.TrimSpace(req.RemoteAddr)
	}
	return net.ParseIP(host)
}

const callerIPKey = "tokevo.caller_ip"

type callerIPContextKey struct{}

func forwardCallerIP(ctx context.Context, dst http.Header) {
	if ip, ok := ctx.Value(callerIPContextKey{}).(string); ok && ip != "" {
		dst.Set("X-Forwarded-For", ip)
	}
}

func resolveClientIP(resolver *clientIPResolver) gin.HandlerFunc {
	return func(c *gin.Context) {
		ip := resolver.resolve(c.Request)
		c.Set(callerIPKey, ip)
		c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), callerIPContextKey{}, ip))
		c.Next()
	}
}

func callerIP(c *gin.Context) string {
	if v, ok := c.Get(callerIPKey); ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return c.ClientIP()
}

func hashCredential(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:16])
}

func ipAccessControl(allow, deny []string) (gin.HandlerFunc, error) {
	allowNets, err := newClientIPResolver(allow, "GATEWAY_IP_ALLOW")
	if err != nil {
		return nil, err
	}
	denyNets, err := newClientIPResolver(deny, "GATEWAY_IP_DENY")
	if err != nil {
		return nil, err
	}
	if len(allowNets.trusted) == 0 && len(denyNets.trusted) == 0 {
		return func(c *gin.Context) { c.Next() }, nil
	}
	return func(c *gin.Context) {
		if isSelfServedInfra(c.Request.Method, c.Request.URL.Path) {
			c.Next()
			return
		}
		ip := net.ParseIP(callerIP(c))
		if ip == nil {
			c.Next()
			return
		}
		if len(allowNets.trusted) > 0 && !allowNets.trusts(ip) {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "forbidden", "code": "ip_not_allowed"})
			return
		}
		if denyNets.trusts(ip) {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "forbidden", "code": "ip_denied"})
			return
		}
		c.Next()
	}, nil
}

func securityHeaders(cfg Config) gin.HandlerFunc {
	trusted := mustResolver(newClientIPResolver(cfg.TrustedProxies, "GATEWAY_TRUSTED_PROXIES"))
	hsts := ""
	if cfg.HSTSMaxAge > 0 {
		hsts = "max-age=" + strconv.Itoa(cfg.HSTSMaxAge) + "; includeSubDomains"
	}
	return func(c *gin.Context) {
		if cfg.DisableSecurityHeaders {
			c.Next()
			return
		}
		h := c.Writer.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		if hsts != "" && isTLSRequest(c.Request, trusted) {
			h.Set("Strict-Transport-Security", hsts)
		}
		c.Next()
	}
}

func isTLSRequest(r *http.Request, trusted *clientIPResolver) bool {
	if r.TLS != nil {
		return true
	}
	peer := peerIP(r)
	if trusted == nil || peer == nil || !trusted.trusts(peer) {
		return false
	}
	values := r.Header.Values("X-Forwarded-Proto")
	return len(values) == 1 && values[0] == "https"
}
