package main

import (
	"context"
	"fmt"
	"os"
	"time"

	billingdatabase "tokevo/billing/internal/infrastructure/database"
	"tokevo/contract/serviceruntime"
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	cfg := billingdatabase.Config{
		DSN:    serviceruntime.Env("TOKEVO_BILLING_DB_DSN", serviceruntime.Env("DB_POSTGRESQL_WRITE_DSN", "")),
		Schema: serviceruntime.Env("TOKEVO_BILLING_DB_SCHEMA", billingdatabase.DefaultSchema),
	}
	if err := billingdatabase.RunMigrations(ctx, cfg); err != nil {
		fmt.Fprintln(os.Stderr, "tokevo-billing migrate:", err)
		os.Exit(1)
	}
}
