// Package main is the cmd/core entry point for the eventual
// tokevo-core binary. The design — cluster-private service that owns
// the database schema, runs business-logic jobs, and answers requests
// authenticated by a gateway-minted delegation JWT.
//
// Defense in depth: core refuses to start if legacy
// user-JWT env vars (JWT_SIGNING_SECRET, KEYCLOAK_BASE_URL) are
// present, since those would imply the operator forgot that
// AcceptGatewayJWT — not the monolith auth chain — is the inbound
// boundary.
//
// @title Tokevo Core
// @version 2.0
// @description Cluster-private business-logic service. Owns Postgres schema and core background jobs.
package main

import (
	"fmt"
	"os"
	"tokevo/contract/configenv"

	"tokevo/core/internal/bootstrap/runtime"
)

func main() {
	if err := configenv.Configure("core"); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := refuseLegacyAuthEnv(); err != nil {
		fmt.Fprintln(os.Stderr, "tokevo-core:", err)
		os.Exit(1)
	}
	runtime.Run(runtime.ModeCore)
}

func refuseLegacyAuthEnv() error {
	violations := []string{}
	if v := os.Getenv("JWT_SIGNING_SECRET"); v != "" && v != "-" {
		violations = append(violations, "JWT_SIGNING_SECRET")
	}
	if v := os.Getenv("KEYCLOAK_BASE_URL"); v != "" {
		violations = append(violations, "KEYCLOAK_BASE_URL")
	}
	if len(violations) > 0 {
		return fmt.Errorf("core must not see legacy auth env; remove %v and use scoped core settings", violations)
	}
	return nil
}
