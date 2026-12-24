# tokevo-services/services/core/internal/gateway/auth: tests

## app_user_service_account_test.go

### `TestEnsureAppUser_AdmitsAgentPrincipalWithoutPersonBootstrap`

An agent key reaches core as its agent's backing principal, which has no email. The gateway-signed service account id admits it, and it is mirrored WITHOUT the person bootstrap hooks.

### `TestEnsureAppUser_ServiceAccountClaimNeedsAPIKeyPrincipal`

The service account id only admits an api_key principal: a session delegation claiming one is still refused without an email.

### `TestEnsureAppUser_NamesAgentPrincipalAfterTheAgent`

A newly mirrored agent row is named after the agent the gateway signed, so analytics label its usage "invoice-reader" rather than its sa_… id.

### `TestEnsureAppUser_RenamesExistingAgentPrincipal`

A row mirrored before the name claim existed (named sa_…), or an agent renamed since, is renamed on the agent's next request, and only when the name differs.

- `run("")`: an older gateway signs no name: keep the current one

### `TestEnsureAppUser_NeverRenamesAPerson`

A person's row is never renamed, whatever the claims say.

## app_user_test.go

### `fakeProvisionRepo`

fakeProvisionRepo is a user.Repository that only exercises the FindByID / ProvisionByID pair the self-heal path touches; every other method panics so an accidental dependency surfaces loudly.

### `TestEnsureAppUser_SelfHealsDelegatedUser`

A gateway delegation (auth_method=gateway_delegation) for an account that has no Core row yet must be self-healed: provisioned under the delegation's subject (the auth user id) and allowed through.

### `TestEnsureAppUser_DoesNotSelfHealWithoutEmail`

A delegation with no email (e.g. a service principal) must not be provisioned — email is the meaningful field for a human account.
