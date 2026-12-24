# tokevo-services/services/core/internal/domain/content/promptregistry

Versioned prompts of an organization ([ADR-0023](../../../../../../../adr/0023-prompt-registry.md)).

## promptregistry.go

### `nameShape`

48 characters, because the tag `prompt:<name>@<version>` must stay within the 64 characters of a request tag. A test beside the handler checks the longest one against the tag rules, because a domain package may not import them.
