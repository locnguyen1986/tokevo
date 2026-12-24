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
