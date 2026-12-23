// Package main is the entrypoint for tokevo-billing.
//
// The fourth Tokevo service binary. It owns the
// `tokevo_billing` schema, prepaid credit grants, credit authorizations
// and Stripe effects. Cluster-private: it never listens publicly.
//
// Callers: the gateway is the only PUBLIC/user-facing one, forwarding
// /v1/billing/* under a delegation JWT with audience tokevo-billing /
// purpose billing-access. Core calls the scoped /internal/v1/* surface
// directly on the inference admission path, under a service token.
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
