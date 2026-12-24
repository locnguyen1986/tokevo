# tokevo-services/services/core/internal/infra/database/repository/routing/orgcredentialrepo: tests

## repo_pg_test.go

### `testDB`

- `if err := database.AutoMigrate(db, schema); err != nil {`: Every core migration, the schema included: the tables, the widened CHECK and the redefined batch writer are all exercised below.

### `TestRepositoryRoundTripsPostgres`

- `old := *c`: A write computed from a secret that has since been replaced changes nothing.
- `if cands, _ := repo.RouteCandidates(ctx, orgID, "anthropic/claude-sonnet-5"); len(cands) != 1 || cands[0].C...`: An invalid key is still a candidate, with its status: the domain decides whether it holds the model (org_only, a pin) or Tokevo may serve it.
- `alias, disabled, active, hdr := "renamed", orgcredential.StatusDisabled, orgcredential.StatusActive, map[st...`: A rotation writes the secret and re-enables the key; it leaves the settings. An edit writes only the fields it names, never the secret.
- `rotated := *c`: the row as it was read before the edit above
- `if _, err := repo.BudgetSplit(ctx, orgID); err != nil {`: The budget split and the platform-route check run against the real schema.
- `if st, _ := repo.GetSettings(ctx, orgID); st.Precedence != orgcredential.PrecedenceOrgFirst || len(st.Allow...`: Settings, including the kinds array.
- `if ids, err := repo.StrictOrganizations(ctx); err != nil || len(ids) != 0 {`: Strict organizations: a key, org_only, and BYOK on. With the feature off the org's keys do not serve at all, so it is not listed.
- `lines := domainmodel.Pricing{Lines: []domainmodel.PriceLine{{Unit: domainmodel.Per1KPromptTokens, Amount: 1...`: Prices are append-only versions; clearing supersedes.
- `list, err := repo.ListPrices(ctx, []string{"anthropic/claude-sonnet-5", "anthropic/claude-nothing"})`: List price from the platform catalog row.
- `credID := c.ID`: A BYOK row through the REAL batch writer: the widened CHECK and the two new columns must survive record_usage_batch.
- `for _, provider := range []string{"prod", "Anthropic Platform"} {`: The budget split attributes key-served spend the way the reservation matched it: an org-key request reserves under the key's alias as its provider (passthrough.providerKeyOf of byok Route.Provider), and its usage row records the same alias. A policy scoped to that alias gets the share; one scoped to a platform provider gets none.
- `if err := repo.SoftDeleteCredential(ctx, orgID, c.ID); err != nil {`: Soft delete hides the key from every read.
