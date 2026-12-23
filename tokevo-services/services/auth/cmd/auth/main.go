// Package main is the entrypoint for tokevo-auth.
//
//	@title			Tokevo Auth API
//	@version		1.0
//	@description	Identity, sessions, tokens, API keys, service tokens, RBAC.
//	@termsOfService	https://example.com/terms
//	@contact.name	Tokevo
//	@contact.url	https://example.com
//	@host			localhost:8080
//	@BasePath		/
//	@schemes		http https
//	@securityDefinitions.apikey	BearerAuth
//	@in				header
//	@name			Authorization
//	@description	Caller credential (JWT, API key, or self-signed). Validation runs in this service.
package main

import (
	"fmt"
	"os"

	httpapi "tokevo/auth/internal/http"
	"tokevo/auth/internal/localuser"
	"tokevo/contract/configenv"
)

func main() {
	// `auth local-user …` manages the accounts of an install without an
	// identity provider; Tokevo Lite runs it at every start.
	if len(os.Args) > 1 && os.Args[1] == "local-user" {
		os.Exit(localuser.Main(os.Args[2:]))
	}
	if err := configenv.Configure("auth"); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	httpapi.Run()
}
