# tokevo-services/services/core/internal/domain/people/organizationinvite: tests

## service_test.go

### `TestAcceptanceResumesPartialGrantsPreservingRolesAndNeverReplaysCompleted`

- `o.member.Role = organization.RoleAdmin`: An administrator changes roles while the recipient retries.
