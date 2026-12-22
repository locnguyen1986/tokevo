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
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	cfg := authdatabase.Config{
		DSN:    serviceruntime.Env("TOKEVO_AUTH_DB_DSN", serviceruntime.Env("DB_POSTGRESQL_WRITE_DSN", "")),
		Schema: serviceruntime.Env("TOKEVO_AUTH_DB_SCHEMA", "tokevo_auth"),
	}
	if err := authdatabase.RunMigrations(ctx, cfg); err != nil {
		fmt.Fprintln(os.Stderr, "tokevo-auth migrate:", err)
		os.Exit(1)
	}
}
