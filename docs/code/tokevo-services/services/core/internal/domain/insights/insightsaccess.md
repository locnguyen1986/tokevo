# tokevo-services/services/core/internal/domain/insights/insightsaccess

## access.go

### `Target.UserEmailGiven`

UserEmailGiven reports that the caller supplied UserEmail, even blank.

### `Resolver.Resolve`

- `if target.UserEmail != "" || target.Scope == "self" {`: An agent has no email and no "self": its reads are the organization or one member, within its token's scopes.
- `return tokenusage.AnalyticsScope{}, ErrEmail`: A person's OAuth grant: a supplied blank email is an assertion that names nobody, not an omission.
- `email = grantaccess.NormalizeEmail(actor.Email)`: A delegated token's caller vouched for the member in the request header, and a person's OAuth grant names its own account: the model need not repeat the email. One it does pass must still be the caller's.
