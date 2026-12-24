# tokevo-services/services/core/internal/domain/insights/insightsaccess: tests

## access_test.go

### `TestPersonGrantEmailIsOptional`

A person's OAuth grant names its account, so a standard MCP client that sends no user_email reads as that account; one it does send must match.

- `for _, blank := range []string{"", "   "} {`: Supplied but blank is an assertion that names nobody, not omission.

### `TestDelegatedGrantScope`

A service token acting for a member resolves as that member: "self" is theirs without the model repeating their email, and the organization or another member only through their own (already token-capped) permissions.
