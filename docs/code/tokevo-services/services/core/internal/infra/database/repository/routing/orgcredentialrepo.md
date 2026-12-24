# tokevo-services/services/core/internal/infra/database/repository/routing/orgcredentialrepo

## repo.go

Package orgcredentialrepo persists domain/routing/orgcredential on PostgreSQL. The tables and the two token_usage columns it reads are created by migration the schema; nothing here is auto-migrated.

### `PostgresRepository`

PostgresRepository implements orgcredential.Repository.

### `NewPostgresRepository`

NewPostgresRepository wires the repository.

### `headersToJSON`

headersToJSON is the upstream_headers column for a header set: NULL for none.

### `headersFromJSON`

headersFromJSON reads the column back. A value that does not parse is no headers: the key still serves, and an administrator sees an empty set.

### `PostgresRepository.UpdateSettings`

- `set["status"] = gorm.Expr("CASE WHEN status = ? THEN status ELSE ? END", orgcredential.StatusInvalid, orgcr...`: Only a rotation re-enables a key the provider rejected.

### `PostgresRepository.SoftDeleteCredential`

- `Updates(map[string]any{"deleted_at": time.Now(), "status": orgcredential.StatusDisabled, "ciphertext": "", ...`: The row stays for usage history; the secret does not.

### `PostgresRepository.BudgetSplit`

BudgetSplit reads each shared organization or team budget's current window and sums the key-served usage inside it, under the budget's own scope and provider/model filters. The window's used cost is the budget's own figure; the org-key share is at the internal price, as the budget counted it.

### `PostgresRepository.SetModelAccess`

- `updates["enabled"] = false`: A denied or vanished mapping stops serving; the owner re-enables it once the provider account has the model.

### `PostgresRepository.TouchUsed`

TouchUsed deliberately leaves updated_at alone: the secret cache is keyed on it, and a use is not a change to the row.

### `PostgresRepository.ListPrices`

ListPrices is Tokevo's list price per catalog id: the platform provider model's lines, preferring an active row. Platform rows only — BYOK never writes provider_models. An unpriced row stores {"lines": null} (a JSON null, not an SQL NULL), so the length is only taken of a real array.

### `PostgresRepository.ModelRequests`

- `` if err := p.db.WithContext(ctx).Raw(`SELECT model, count(*) AS n FROM token_usage ``: By organization and time first: token_usage has those indexes and no index on org_credential_id.

### `PostgresRepository.UsageRows`

UsageRows reads the fact table: the split is by credential source, which the rollups do not carry.

### `PostgresRepository.MemberUsage`

- `` if err := p.db.WithContext(ctx).Raw(`SELECT m.*, COALESCE(u.auth_provider = 'service_account', false) AS is... ``: An agent's backing principal has no email: the row says it is an agent and carries the agent's name instead.

### `agentName`

agentName is a member row's agent name, kept only for an agent: a person's row is labelled by email as before.
