# tokevo-services/services/tools/cichecks: tests

## scripts_test.go

Package cichecks tests the shell checks in tokevo-services/scripts/ci.

### `run`

- `cmd.Env = append([]string{`: Nothing of the surrounding repository or CI run may reach the script.

### `TestFrozenAPIPinNeedsAWorkingGateway`

- `if out, err := run(t, t.TempDir(), []string{"GATEWAY_URL=" + gateway.URL}, "bash", script(t, "frozen-api-pi...`: The same address with nothing listening.
