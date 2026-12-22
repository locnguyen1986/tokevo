// Package main starts the tokevo-gateway binary. Gateway owns the public
// listener, publishes delegation JWKS, mints short-lived Core delegation
// tokens, and routes canonical /api/* plus legacy compatibility paths to the
// backing Tokevo services.
//
// @title Tokevo Gateway
// @version 2.0
// @description Public-facing API surface for Tokevo. Terminates auth, applies RBAC, proxies to tokevo-core.
package main

import (
	"fmt"
	"os"
	"tokevo/contract/configenv"
	"tokevo/gateway/internal/server"
)

func main() {
	if err := configenv.Configure("gateway"); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	server.Run()
}
