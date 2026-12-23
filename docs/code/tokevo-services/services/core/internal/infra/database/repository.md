# tokevo-services/services/core/internal/infra/database/repository

## repository_provider.go

### `RepositoryProvider`

- `modelrouterrepo.NewPostgresRepository,`: tokevo/auto routing policies and the read-only access-policy loader the router filters its candidates through.
- `wire.Bind(new(billing.OrgReader), new(*organizationrepo.PostgresRepository)),`: The numeric-org to billing-subject read. A one-method port rather than organization.Store whole, so the translation's dependency is as narrow as the fact it needs.
- `authsyncoutboxrepo.NewPostgresRepository,`: Auth-sync outbox (core -> auth membership/tenancy facts)
- `billingattemptrepo.NewPostgresRepository,`: Billing attempts (ADR-0002). One implementation, two ports: the attempt is a guarded state machine, a provider child is append-then-annotate, and merging the interfaces would put an append with no state precondition next to methods that are nothing but preconditions.
- `wire.Bind(new(billingadmission.ExposureReader), new(*billingattemptrepo.PostgresRepository)),`: A THIRD port on the same implementation (C1): the per-subject exposure caps are a query over the attempt rows rather than a counter, because a counter forgets every hold it was holding when the process died — and the reaper exists precisely because those holds outlive the process.
- `billinggenerationrepo.NewPostgresRepository,`: The generation READ. A separate, read-only port on its own implementation rather than a method on billingattempt.Repository: that interface is money-critical and every method added to it is a method a mock has to implement correctly, whereas this one can only ever answer questions.
- `billingoutboxrepo.NewPostgresRepository,`: Billing lifecycle outbox (core -> billing org facts). Also two ports on one implementation: the outbox is append-only, the version allocator is a compare-and-increment on one row per subject.
