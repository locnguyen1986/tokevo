# configloader (frozen)

An older structured-configuration package (Go package `config`). No service imports it: only its own `codegen` package does. Services read their configuration as described in the [configuration contract](../../../docs/reference/configuration-contract.md); do not add settings here.

## What is here

| File | Contents |
|---|---|
| `types.go` | The configuration structs, with `yaml`, `json`, `env`, `envDefault` and `jsonschema` tags |
| `loader.go`, `sources.go` | A loader that merges sources by precedence and records where each value came from |
| `codegen/` | Generators for JSON Schema and YAML defaults |

The files these generators produced, `tokevo-services/config/schema/` and `config/defaults.yaml`, are legacy and are not a source of runtime values. No command or CI job runs the generators.

Check for users outside this repository before removing the package: it is exported.
