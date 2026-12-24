package main

import (
	"fmt"
	"os"

	"tokevo/core/internal/domain/catalog/pricesource"
)

func priceSourceFromEnv() string {
	if v := os.Getenv("PRICE_SOURCE"); v != "" {
		return v
	}
	return os.Getenv("TOKEVO_CORE_PRICE_SOURCE")
}

func refuseUnlessLegacy(value string) error {
	mode, _ := pricesource.ParseMode(value)
	if mode == pricesource.Offerings {
		return fmt.Errorf("backfill_token_usage_cost is legacy-only: PRICE_SOURCE=offerings prices from the offering " +
			"versions, which this tool does not read; it would overwrite estimates with provider_models.pricing")
	}
	return nil
}
