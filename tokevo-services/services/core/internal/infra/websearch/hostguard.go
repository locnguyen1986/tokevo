package websearch

import (
	"context"
	"fmt"
	"net"
	"time"

	domain "tokevo/core/internal/domain/content/websearch"
)

type DNSHostGuard struct {
	Resolver *net.Resolver
}

func NewHostGuard() *DNSHostGuard { return &DNSHostGuard{Resolver: net.DefaultResolver} }

func (g *DNSHostGuard) CheckHost(ctx context.Context, host string) error {
	if ip := net.ParseIP(host); ip != nil {
		if !domain.IsPublicIP(ip) {
			return fmt.Errorf("url must name a public host")
		}
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	addrs, err := g.Resolver.LookupIPAddr(ctx, host)
	if err != nil || len(addrs) == 0 {
		return fmt.Errorf("the url's host could not be resolved")
	}
	for _, a := range addrs {
		if !domain.IsPublicIP(a.IP) {
			return fmt.Errorf("url must name a public host")
		}
	}
	return nil
}
