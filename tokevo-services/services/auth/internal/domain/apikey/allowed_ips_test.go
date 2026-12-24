package apikey

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
)

func TestNormalizeAllowedIPs(t *testing.T) {
	got, err := NormalizeAllowedIPs([]string{" 203.0.113.9 ", "", "10.1.2.3/8", "203.0.113.9/32", "2001:DB8::1/32", "::ffff:192.0.2.1"})
	want := []string{"203.0.113.9", "10.0.0.0/8", "2001:db8::/32", "192.0.2.1"}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("got %v, %v; want %v", got, err, want)
	}
	many := make([]string, MaxAllowedIPs+1)
	for i := range many {
		many[i] = fmt.Sprintf("192.0.2.%d", i)
	}
	for _, bad := range [][]string{{"office"}, {"203.0.113.0/33"}, {"0.0.0.0/0"}, {"::/0"}, {"fe80::1%eth0"}, {"::ffff:10.0.0.0/104"}, {"203.0.113.9, 203.0.113.10"}, many} {
		if _, err := NormalizeAllowedIPs(bad); !errors.Is(err, ErrInvalidAllowedIPs) {
			t.Errorf("%v: err = %v", bad, err)
		}
	}
}

func TestCheckAllowedIP(t *testing.T) {
	allowed := []string{"203.0.113.9", "10.0.0.0/8", "2001:db8::/32"}
	for _, ok := range []string{"203.0.113.9", "10.200.0.1", "2001:db8:1::5", "::ffff:10.0.0.1"} {
		if err := CheckAllowedIP(allowed, ok); err != nil {
			t.Errorf("%s refused: %v", ok, err)
		}
	}
	for _, bad := range []string{"203.0.113.10", "11.0.0.1", "2001:db9::1", "", "unknown"} {
		if err := CheckAllowedIP(allowed, bad); !errors.Is(err, ErrIPNotAllowed) {
			t.Errorf("%q accepted: %v", bad, err)
		}
	}
	if err := CheckAllowedIP(nil, ""); err != nil {
		t.Errorf("a key without a list accepts any address: %v", err)
	}
	if err := CheckAllowedIP([]string{"broken"}, "203.0.113.9"); !errors.Is(err, ErrIPNotAllowed) {
		t.Errorf("an unreadable list must refuse: %v", err)
	}
}

func TestCallerIPTravelsInTheContext(t *testing.T) {
	if got := CallerIP(WithCallerIP(context.Background(), "203.0.113.9")); got != "203.0.113.9" {
		t.Fatalf("got %q", got)
	}
	if got := CallerIP(context.Background()); got != "" {
		t.Fatalf("got %q", got)
	}
}
