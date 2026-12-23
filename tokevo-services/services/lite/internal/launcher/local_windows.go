//go:build windows

package launcher

import (
	"errors"
	"os/exec"
)

type pgAccount struct{}

func postgresAccount() (*pgAccount, error) {
	return nil, errors.New("`tokevo-lite local` runs on Linux and macOS; on Windows use WSL or Docker")
}

func runs(int, string) bool { return false }

func (a *pgAccount) own(string, string) error { return nil }
func (a *pgAccount) apply(*exec.Cmd)          {}
