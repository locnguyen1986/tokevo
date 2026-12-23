package config

import (
	"testing"
)

func TestCatalogSyncModeInboxLoads(t *testing.T) {
	for _, tc := range []struct {
		value, want string
	}{
		{value: "legacy", want: "legacy"},
		{value: "", want: "legacy"},
		{value: "bogus", want: "bogus"},
		{value: "inbox", want: "inbox"},
		{value: " Inbox ", want: " Inbox "},
	} {
		t.Run(tc.value, func(t *testing.T) {
			t.Setenv("CATALOG_SYNC_MODE", tc.value)
			cfg, err := loadWithBilling(t, nil)
			if err != nil {
				t.Fatalf("Load() error = %v; want none", err)
			}
			if cfg.CatalogSyncMode != tc.want {
				t.Fatalf("CatalogSyncMode = %q; want %q", cfg.CatalogSyncMode, tc.want)
			}
		})
	}
}

func TestPriceSourceLoads(t *testing.T) {
	for _, tc := range []struct{ value, want string }{
		{value: "", want: "legacy"}, {value: "shadow", want: "shadow"}, {value: "offerings", want: "offerings"},
	} {
		t.Run(tc.value, func(t *testing.T) {
			if tc.value != "" {
				t.Setenv("PRICE_SOURCE", tc.value)
			}
			cfg, err := loadWithBilling(t, nil)
			if err != nil {
				t.Fatalf("Load() error = %v; want none", err)
			}
			if cfg.PriceSource != tc.want {
				t.Fatalf("PriceSource = %q; want %q", cfg.PriceSource, tc.want)
			}
		})
	}
}
