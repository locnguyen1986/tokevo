// Package main is the entrypoint for tokevo-billing.
//
// The fourth Tokevo service binary (plan §4.1). It owns the
// `tokevo_billing` schema, prepaid credit grants, credit authorizations
// and Stripe effects. Cluster-private: it never listens publicly.
//
// Callers: the gateway is the only PUBLIC/user-facing one, forwarding
// /v1/billing/* under a delegation JWT with audience tokevo-billing /
// purpose billing-access. Core will additionally call the scoped
// /internal/v1/* surface directly on the inference admission path
// (plan §4.3/§4.4) — that surface does not exist yet.
package main

import (
	"fmt"
	"os"
	"tokevo/contract/configenv"
)
import httpapi "tokevo/billing/internal/http"

func main() {
	if err := configenv.Configure("billing"); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	httpapi.Run()
}
