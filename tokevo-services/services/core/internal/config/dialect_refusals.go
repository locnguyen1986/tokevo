package config

import (
	"fmt"
	"strings"
)

var DialectRefusalRouteNames = []string{"chat", "messages", "responses", "all"}

func validateDialectRefusalRoutes(names []string) error {
	for _, name := range names {
		n := strings.ToLower(strings.TrimSpace(name))
		if n == "" {
			continue
		}
		known := false
		for _, allowed := range DialectRefusalRouteNames {
			if n == allowed {
				known = true
				break
			}
		}
		if !known {
			return fmt.Errorf("TOKEVO_CORE_INFERENCE_DIALECT_REFUSALS: unknown route %q (want a comma-separated list of %s)",
				name, strings.Join(DialectRefusalRouteNames, ", "))
		}
	}
	return nil
}
