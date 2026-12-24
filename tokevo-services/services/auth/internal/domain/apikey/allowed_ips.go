package apikey

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
)

const MaxAllowedIPs = 20

var (
	ErrInvalidAllowedIPs = errors.New("the address list is not valid")
	ErrIPNotAllowed      = errors.New("this API key does not accept requests from this address")
)

func NormalizeAllowedIPs(raw []string) ([]string, error) {
	out := make([]string, 0, len(raw))
	for _, entry := range raw {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		prefix, err := parseAllowedIP(entry)
		if err != nil {
			return nil, err
		}
		text := prefix.String()
		if prefix.IsSingleIP() {
			text = prefix.Addr().String()
		}
		if !slices.Contains(out, text) {
			out = append(out, text)
		}
	}
	if len(out) > MaxAllowedIPs {
		return nil, fmt.Errorf("%w: at most %d addresses", ErrInvalidAllowedIPs, MaxAllowedIPs)
	}
	return out, nil
}

func parseAllowedIP(entry string) (netip.Prefix, error) {
	if !strings.Contains(entry, "/") {
		addr, err := netip.ParseAddr(entry)
		if err != nil || addr.Zone() != "" {
			return netip.Prefix{}, fmt.Errorf("%w: %q is not an address or a range such as 203.0.113.0/24", ErrInvalidAllowedIPs, entry)
		}
		addr = addr.Unmap()
		return netip.PrefixFrom(addr, addr.BitLen()), nil
	}
	prefix, err := netip.ParsePrefix(entry)
	if err != nil || prefix.Addr().Is4In6() {
		return netip.Prefix{}, fmt.Errorf("%w: %q is not an address or a range such as 203.0.113.0/24", ErrInvalidAllowedIPs, entry)
	}
	if prefix.Bits() == 0 {
		return netip.Prefix{}, fmt.Errorf("%w: %q is every address; leave the list empty to accept any address", ErrInvalidAllowedIPs, entry)
	}
	return prefix.Masked(), nil
}

func CheckAllowedIP(allowed []string, caller string) error {
	if len(allowed) == 0 {
		return nil
	}
	addr, err := netip.ParseAddr(strings.TrimSpace(caller))
	if err != nil {
		return ErrIPNotAllowed
	}
	addr = addr.Unmap().WithZone("")
	for _, entry := range allowed {
		if prefix, err := parseAllowedIP(entry); err == nil && prefix.Contains(addr) {
			return nil
		}
	}
	return fmt.Errorf("%w (%s)", ErrIPNotAllowed, addr)
}

type callerIPKey struct{}

func WithCallerIP(ctx context.Context, ip string) context.Context {
	return context.WithValue(ctx, callerIPKey{}, ip)
}

func CallerIP(ctx context.Context) string {
	ip, _ := ctx.Value(callerIPKey{}).(string)
	return ip
}
