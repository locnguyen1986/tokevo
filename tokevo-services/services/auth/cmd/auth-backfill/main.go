package main

import (
	"context"
	"fmt"
	"os"
	"time"

	authdatabase "tokevo/auth/internal/infrastructure/database"
	"tokevo/contract/serviceruntime"
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	cfg := authdatabase.BackfillConfig{
		DSN:          serviceruntime.Env("TOKEVO_AUTH_DB_DSN", serviceruntime.Env("DB_POSTGRESQL_WRITE_DSN", "")),
		SourceSchema: serviceruntime.Env("TOKEVO_AUTH_BACKFILL_SOURCE_SCHEMA", "llm_api"),
		TargetSchema: serviceruntime.Env("TOKEVO_AUTH_DB_SCHEMA", "tokevo_auth"),
	}
	if err := authdatabase.BackfillFromCore(ctx, cfg); err != nil {
		fmt.Fprintln(os.Stderr, "tokevo-auth backfill:", err)
		os.Exit(1)
	}
}
