# tokevo-services/services/core/internal/infra/database/repository/billing/billinggenerationrepo

## repository.go

Package billinggenerationrepo answers the `GET /v1/generation` read against PostgreSQL.

It is READ-ONLY — no INSERT, no UPDATE, no transaction — and every query carries the caller's scope in its WHERE clause. Filtering in SQL rather than after the fetch is the difference between "not yours" and "not found": a query that returns the row and then compares owners in Go has already loaded another org's money into this process, and the comparison is one refactor away from being dropped.

Tables are named UNQUALIFIED, as every other raw query in this tree does: the connection's search_path already points at the configured core schema, so spelling it here would be a second place for it to be wrong.

### `PostgresRepository`

PostgresRepository implements the read port.

### `NewPostgresRepository`

NewPostgresRepository binds the repository to the database handle.

### `row`

row is the flat projection the two queries share.

It is a hand-written row struct rather than a GORM association graph because the join spans four tables owned by three different writers, two of the joins are OUTER (a generation may have no settlement and no usage row yet), and the serving-provider pick is a rule rather than a relationship. An association graph would express none of that and would issue four queries to get it wrong.

### `selectClause`

selectClause is the projection both queries share.

THE SERVING PROVIDER IS A LATERAL PICK, not a plain join, and the ordering is the rule AT-13 and AT-14 imply together: a fallback APPENDS a child, so the interaction that served the request is the one the settlement found billable; when none is billable (a RELEASE, or an attempt still in flight) the last child is the best available answer, because it is the one that was in progress. A plain join would multiply the row by the number of provider interactions and a `MAX(child_seq)` would silently prefer a FAILED fallback over the primary that actually served.

### `fromClause`

fromClause joins the settlement, the usage row and the serving interaction onto the attempt.

### `PostgresRepository.Get`

Get answers one generation for one subject.

- `return nil, nil`: An unbound principal owns no generations. Answering "not found" rather than running a query with an empty subject is what keeps `billing_subject_id = ''` from ever reaching the WHERE clause, where it would match nothing today and something the day a bug writes an empty subject.
- `return r.getFromUsage(ctx, scope, executionID)`: NO ATTEMPT ROW. This is a request served with billing switched off, which has only a usage row and is attributed by the NUMERIC organization id — the subject string does not exist for it. Skipping this second query would make every generation on a DISABLED deployment invisible to the customer who produced it, which is most generations while billing is not enforced.

### `PostgresRepository.getFromUsage`

getFromUsage answers a generation that billing never admitted.

### `PostgresRepository.ListByClientRequestID`

ListByClientRequestID answers the A0 EX-5 correlation search.

It reads ATTEMPTS, which is where `client_request_id` is stored — so a deployment or org that billing has not admitted at all produces no attempts and therefore no matches. That is a genuine limitation of the column's placement (it is on the attempt row) rather than a bug here, and the handler documents it rather than papering over it with an empty 200 that looks like a definite answer.

### `row.toDomain`

toDomain converts the flat row into the read model.

- `ProviderRequestID:      deref(e.ProviderRequestID),`: The provider's own id for the interaction, which is what a support ticket to that provider is opened with.
- `if e.Resolution != nil && gen.Status != billinggeneration.StatusNotBilled {`: THE CHARGE IS PUBLISHED ONLY WHERE A RESOLUTION DECIDED ONE \*\*AND THE ADMISSION WAS BILLABLE\*\*. Copying `customer_charge` in unconditionally would render a NULL as zero, and a zero charge on an unsettled attempt is the one lie this endpoint exists to avoid.

  `Resolution != nil` alone was not that condition. A SHADOW or FREE_STATUS_APPROVED admission always resolves — `planShadow` writes a SHADOW_OBSERVATION row with `customer_charge = 0` — so the resolution exists and the charge is a structural zero, never a decided one. The endpoint then answered `billing_status: "not_billed"` and `total_cost: "0"` in the same object: two fields contradicting each other, and the zero is precisely the "claim rather than a silence" the DTO's own doc forbids.

  Gated on the STATUS rather than on AdmissionKind directly, so it stays correct if the set of non-billable admission kinds grows: DeriveStatus is already the one place that decides what "not billed" means.
- `if e.ProviderFirstContactAt != nil && e.SettledAt != nil {`: Latency is reported only when BOTH ends exist. A span measured from the attempt's creation to its settlement would include the admission round trip and the queueing behind it, which is not what a caller asking about a generation's latency means.

## status.go

### `PostgresRepository.BillingStatuses`

BillingStatuses implements tokenusage.BillingStatusResolver: for each execution id that has a billing attempt, the same derived status GET /v1/generation publishes, from the same two tables and the same rule (billinggeneration.DeriveStatus). Ids with no attempt are absent — the caller reads absence as not_billed.

One query per page, never one per row: the usage listing pages at up to 1000 rows and this is called on the hot path of the spend history.
