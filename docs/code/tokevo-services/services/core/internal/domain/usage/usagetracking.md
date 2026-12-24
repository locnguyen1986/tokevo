# tokevo-services/services/core/internal/domain/usage/usagetracking

## durable.go

### `EventJournal`

EventJournal owns durable intake. Pending visits a bounded page, rotating past failed records so one bad event cannot starve later evidence.

### `Service.ConfigureJournal`

ConfigureJournal must run before the HTTP server and Start. j must be an EventJournal (the per-replica file journal) or a ClaimJournal (the shared database journal); anything else would accept intake and never replay it, so it is refused loudly.

### `JournalStats`

JournalStats is an optional EventJournal capability: the backlog depth and the age of its oldest entry, for the pending and oldest-age gauges.

### `maxReplaySuspects`

Replay remembers, per journal id and in memory only, the smallest batch that failed to persist while holding the entry. That makes the poison bisection resumable: a tick that runs out of deadline mid-descent leaves its findings behind, and the next tick continues one level deeper instead of re-running the same failing prefix. Entries without a record are replayed first, then suspects (smallest failing batch first), and quarantined entries (a failing batch of one) last, on a single attempt. Nothing here acknowledges, drops or edits an entry: a quarantined entry is retried at the end of every page that holds it and stays on disk until it persists. The state is a bounded hint; losing it (restart, eviction) only costs a fresh bisection.

maxReplaySuspects bounds the in-memory map. Past it, newly failing entries are simply not remembered and replay as unsuspected.

### `replaySuspectTTL`

replaySuspectTTL forgets ids that no page has returned for this long (acknowledged by an earlier process or removed by an operator). It is far above one rotation of any realistic backlog.

### `replaySuspect.level`

- `level int`: size of the smallest failing batch that held the entry

### `replayState.failed`

failed records that a batch of len(entries) could not persist. A failure caused by the expired deadline is not evidence and must not be recorded.

### `replayState.cleared`

cleared forgets entries whose rows persisted: they are not poison.

### `replayChunk`

replayChunk is one unit of replay work. quarantined chunks hold only entries that already failed alone and skip the retry ladder.

### `replayState.plan`

plan orders a page: unsuspected entries first as one batch, then suspects grouped by the size of their smallest failing batch (smallest first, in halves of that size, continuing the bisection), then the quarantined entries as one batch so a recovered outage drains in one call.

### `batchWriter.replayBatch`

replayBatch replays one page under one shared deadline, so an outage cannot wedge the replay worker. Each planned chunk is one database transaction; a failed transaction is bisected to isolate poison records, and no entry is acknowledged on a failed write.

- `eligible := make([]JournalEntry, 0, len(entries))`: A journal may survive an upgrade from the legacy OTLP importer. Retain those entries for operator reconciliation without pricing, persisting or finalizing them. Pending rotates past retained entries, so valid server evidence in this and later pages can still progress.

### `batchWriter.replayChunk`

- `err = write()`: already failed alone: one attempt, not the ladder

### `batchWriter.durableLoop`

- `}`: Pending evidence survives shutdown and restart.

## durable_claim.go

### `ClaimJournal`

ClaimJournal is a journal shared by every replica (the database journal, infra/usagejournal.DB). Replicas lease disjoint pages, and every state change of an entry commits in the same transaction as the effect that earned it:

- Persist writes the token_usage rows and, in that transaction, deletes the held entries that need nothing else and marks the rest persisted;
- Settle finalizes one persisted entry's reservation and deletes it in that transaction.

So there is no acknowledgement gap: a crash before a commit leaves the entry as it was, a crash after it leaves the next step. A lease another replica took over is not held, and its entry is skipped rather than processed twice.

### `ClaimJournal.Claim`

Claim leases up to limit due entries, oldest due first, to a fresh lease token.

### `ClaimJournal.Persist`

Persist opens one transaction, locks the entries still held by lease and calls write with that transaction in its context. In the same transaction it deletes every held entry write did not return, and marks the returned ones persisted with their returned events.

### `ClaimJournal.Settle`

Settle opens one transaction, locks entry id when lease still holds it, runs settle with that transaction in its context and deletes the entry. held is false when the entry is gone or another lease owns it.

### `ClaimJournal.Fail`

Fail returns held entries after a failed attempt: one more attempt, exponential backoff and a bounded last error. final, or reaching the attempt cap, dead-letters the entry; it is retained, never deleted.

### `ClaimJournal.Release`

Release returns held entries without counting an attempt.

### `ClaimJournal.Drain`

Drain moves entries a degraded intake parked elsewhere (the file fallback) into the journal. Idempotent on the entry key.

### `ClaimJournal.Backlog`

Backlog reports the shared backlog, measured on the database clock.

### `JournalIntake`

JournalIntake is the request-path half of a journal.

### `ClaimedEntry`

ClaimedEntry is one leased journal entry.

### `ClaimedEntry.Persisted`

Persisted entries already have their token_usage row; only the reservation settlement remains.

### `JournalBacklog`

JournalBacklog is the shared journal's state, for the gauges.

### `IsClientTelemetry`

IsClientTelemetry reports whether an event came from the OTLP funnel, which is never usage evidence.

### `claimBacklogEvery`

claimBacklogEvery throttles the backlog query: the gauges are shared across replicas and a count over a large backlog is not free.

### `claimDrainBudget`

claimDrainBudget bounds how long one tick keeps claiming full pages before returning to the loop (so Stop is observed promptly).

### `releaseTimeout`

releaseTimeout bounds the end-of-tick lease release, which runs after the shared deadline may have expired.

### `batchWriter.replayClaimed`

replayClaimed is one tick against a shared journal: migrate parked fallback entries, refresh the backlog gauges, then claim and process pages under one shared deadline until a page comes back short or the budget is spent.

### `batchWriter.replayClaimedPage`

replayClaimedPage claims and processes one page; it returns the page size.

- `defer func() {`: Whatever this tick did not finish goes back without an attempt counted: a deadline is not evidence against an entry. Entries already deleted or failed no longer carry this lease and are untouched.
- `w.svc.logger.Error().Err(ErrClientTelemetryNotUsage).Str("journal_id", e.ID).`: Intake refuses OTLP events and the fallback drain dead-letters them, so this is an operator insert. Retain it, never meter it.
- `settle = append(settle, w.persistClaimed(ctx, j, lease, fresh, true)...)`: Fresh entries share one transaction (retry ladder, bisection on failure). An entry that failed before is tried alone, once, so a poison entry cannot fail its neighbours' batch again on every page.

### `batchWriter.persistClaimed`

persistClaimed writes one chunk's token_usage rows in the journal's transaction and returns the entries that still need settlement. A failed chunk is bisected (single attempts below the top level); a failed single entry counts an attempt unless the shared deadline caused it.

- `event.CostUSD = row.EstimatedCostUSD`: The settled amount is the persisted row's cost, which RecordUsageBatch may have priced; keep it on the entry so a later settlement uses the same value.
- `return nil`: the deferred release returns them; not evidence
- `w.fail(ctx, j, lease, entries, err, conflict)`: An identity conflict cannot succeed on retry: retain it for an operator now instead of after the whole backoff ladder.

### `batchWriter.settleClaimed`

settleClaimed finalizes one persisted entry's reservation and deletes the entry in the same transaction. Finalization only settles reservations still in status "reserved", so a redelivery after a lost commit receipt is a no-op.

### `errJournalIntakeUnsupported`

errJournalIntakeUnsupported reports a journal that implements neither replay contract; ConfigureJournal refuses it rather than silently never replaying.

## entity.go

### `UsageEvent`

UsageEvent is the normalized analytics payload used across proxy, webhook, and OTLP flows.

### `UsageEvent.TeamID`

TeamID mirrors contract.Principal.TeamID — the credential's container, not a request-derived team id.

### `UsageEvent.ExecutionID`

ExecutionID is the A0 EX-1 canonical generation id: server-minted, one per inference execution, never caller-suppliable (EX-2). Mint it with NewExecutionID — never from anything the caller sent.

It is the join key to the money half (EX-3) for rows that HAVE an attempt. Not every stored value does: Service.ensureExecutionID mints a synthetic one for a billable event whose funnel failed to supply any, precisely so the row keeps a uniqueness guard, and those correspond to no attempt. A non-NULL execution_id is therefore not proof an attempt exists — the join must be driven from billing_attempts, never assumed from this column.

Typed as \*uuid.UUID rather than \*string on purpose: the column is `uuid`, and a string field would let a malformed value through to be either silently dropped on the way in or refused by PostgreSQL after the provider has already been paid. The type makes malformed unrepresentable, so the only remaining state is "absent", which is a decision rather than a typo.

nil on the OTLP funnel, which generates nothing and keys on RequestID instead (EX-4), and on rows written before billing PR C0.

### `UsageEvent.RoutingTarget`

RoutingTarget is the upstream/provider model id actually executed for this request. It differs from Model (the requested/public model id) whenever routing resolved a different provider model or a fallback was triggered.

### `UsageEvent.CacheCreation1hTokens`

CacheCreation1hTokens is the part of CacheCreationTokens written with a one-hour TTL. A SUBSET, never added to the total: TotalTokens and every limit keep summing the four classes above.

### `UsageEvent.Tags`

Tags are the caller-declared X-Tokevo-Tag labels, normalised by usagemeta. Labels only; nil when the request carried none.

### `UsageEvent.ProviderCostUSD`

ProviderCostUSD is the cost to serve — what the provider charged for the tokens the upstream reported, priced from the provider model's catalog lines by the handler that selected the provider. Nil when the model had no price line, and written as NULL so an unpriced request never reads as a free one. CostUSD remains the price charged.

### `UsageEvent.WorkloadClass`

WorkloadClass is the caller-declared class of work, from X-Tokevo-Workload-Class via usagemeta; nil when absent.

### `UsageEvent.LaunchID`

LaunchID, ClientSessionID and UpstreamRequestID are the client-attached identities Insights joins telemetry by (usagemeta; the schema). Nil when the request carried none.

### `UsageEvent.APIKeyID`

Request-grade dimensions. Nil/empty means "not captured", never "zero": normalize() maps empty strings to NULL so history and incapable paths stay distinguishable from real values.

### `UsageEvent.AgentType`

AgentType / AgentID / AgentRevision are the key's manual agent classification as ADMITTED for this request (from the tokevo.principal.agent_\* claims). Nil when unassigned or when the caller did not authenticate with a key. Never derived from headers or from the key's current row at read time: the row records what was true when the request was served.

### `UsageEvent.Status`

Status is what the client received; UpstreamStatus what the provider returned when the two differ (a fallback response is Status 200 with the masked upstream failure in UpstreamStatus + ErrorClass).

### `UsageEvent.CredentialSource`

CredentialSource and PoolCredentialID say WHICH secret served the request (domain/routing/credentialsource): the provider's own key, or a Claude Pool credential and which one. Empty/nil means not captured (history, OTLP).

### `UsageEvent.OrgCredentialID`

OrgCredentialID and ListCostUSD are set when an organization's own key served the request (domain/routing/orgcredential): CostUSD is then the org's internal price, ListCostUSD the Tokevo list value, and nothing is charged.

### `ErrorClassUpstreamError`

Coarse machine-readable error classes for UsageEvent.ErrorClass. Kept low-cardinality on purpose — these become chart facets and alert labels; error \*messages\* belong in logs.

### `UsageEvent.normalize`

- `e.Model = strings.ToLower(strings.TrimSpace(e.Model))`: Model ids are recorded lowercase on every path. Chat and messages already lowercased before submitting, but passthrough and responses did not, so their rows could never match the usage API's lowercased model filter.
- `e.ErrorClass = truncate(strings.TrimSpace(e.ErrorClass), 64)`: Clamp to the column widths (varchar(64) / varchar(32)) so an unexpected upstream value degrades to truncation instead of a failed insert.
- `if e.HasExplicitCost {`: Zero-token events (failure records) cost nothing by construction; skipping the estimate avoids fallback_pricing_used noise for errored calls to unpriced models.
- `rate, basis := tokenusage.ResolvePriceWithBasis([]string{e.Model, e.RoutingTarget})`: The estimate prices from the provider_models catalog, the rows admission and settlement read. (The per-source system_settings rates that once took precedence were never set by any caller; the schema drops them.)

### `ClassifyStatus`

ClassifyStatus maps an HTTP outcome to the coarse analytics error class. Empty for success statuses. Shared by every write path so the same status always lands in the same chart facet.

### `EstimateCost`

EstimateCost prices usage from the provider_models catalog, cache tokens included, at the fallback rate when the catalog does not price the model.

- `return tokenusage.EstimateCost(tokenusage.DefaultPriceLookup(), []string{event.Model, event.RoutingTarget},...`: Try both id shapes: Model carries the public id, RoutingTarget the executed upstream id. Catalog rows are keyed inconsistently across the two (chat historically recorded upstream ids, messages public ids), so pricing must survive either.

## execution.go

### `SourceOTLP`

SourceOTLP identifies legacy client reports, which new usage intake rejects.

### `NewExecutionID`

NewExecutionID mints one A0 EX-1 execution id.

Every inference funnel site that persists a billable row obtains its id here, so the "exactly one, server-minted, per execution" property lives in one reviewable line instead of four copies of uuid.New() that can drift apart.

EX-2 — never caller-suppliable — is what makes the helper mandatory rather than merely tidy. A handler that reached for a client-supplied correlation id would hand an attacker the join key between metering and money: colliding with a live execution id would let one request's usage row block another's, and after C1 the same value keys the credit authorization. The mint takes no arguments, so there is no parameter through which request data can reach it.

It is NOT the only mint in the codebase. The admission coordinator mints the ATTEMPT's execution id itself (billingadmission.Coordinator.open). While the coordinator is off the request path those are independent and only this one exists per request; when C1 wires it in, the handlers must stamp the UsageEvent with the coordinator's id and stop calling this helper. Two surviving mints would make the EX-3 join between billing_attempts and token_usage match nothing, silently.

### `executionIDColumn`

executionIDColumn renders the id for the `uuid` column the GORM model exposes as \*string. Canonical lower-case text, which is the only form PostgreSQL's uuid type round-trips, so a caller comparing its minted value against the stored one finds them identical.

uuid.Nil is treated as ABSENT, and that guard is doing real work. A non-nil pointer to the zero UUID is what a zero-valued struct field or a forgotten assignment produces, and it is the one value that is both syntactically present and shared by every caller who makes that mistake. Written through, it would land as '00000000-0000-0000-0000-000000000000' and hit uq_token_usage_execution_id on the SECOND such request — so one bug in one handler would start refusing other requests' usage rows. Degrading it to NULL keeps the damage to the row that has the bug, and hasExecutionID makes sure it is still reported.

### `hasExecutionID`

hasExecutionID reports whether the event carries a usable execution id.

### `errNoRetry`

errNoRetry marks an error the retry loop must abandon immediately.

The default policy is "retry everything", which is right for a funnel whose failures are overwhelmingly transient. But some failures are proofs about state rather than accidents of timing — a key that is already taken is taken on every attempt — and retrying those only delays the report by the length of the backoff schedule while emitting misleading "retrying" warnings.

### `errKeyConflict`

errKeyConflict means the insert was refused because a row with this event's key is already present.

It is distinct from a lost write because the two need different investigations: a lost write means someone must go looking for missing data, while a conflict means someone must look at the row that is in the way.

WHAT IT POINTEDLY DOES NOT CLAIM is that the existing row is this call's. That would need a read-back and a field-by-field comparison; guessing it from the retry attempt number is unsound, because an attempt can fail before ever reaching PostgreSQL, so "this is attempt 2" is no evidence that attempt 1 committed anything. If the conflict comes from an id reuse or a request_id collision, THIS request's metering really is missing — so the sentinel selects a different alert, not a quieter one.

The write is reported as a failure either way, which is safe on the axis that matters: Record finalizes the usage-limit reservation only on success and every caller finalizes in its error branch, so it is finalized exactly once on both paths.

### `duplicateKeyIndexNames`

duplicateKeyIndexNames are the token_usage uniqueness guards whose violation means a row with this event's key is already present.

ALL of them, not just the execution_id one, and the responses funnel is why. It sets both request_id (the response's public id) and execution_id, so a re-insert violates two unique indexes at once and PostgreSQL is not obliged to report either one in particular. Recognising only uq_token_usage_execution_id would classify the same event as "already recorded" or "lost" depending on which index the server happened to name.

- `"idx_token_usage_request_id",`: the earlier global index, which the composite one replaces. Kept for the rollout window, when a pod running new code can still meet the old schema.

### `duplicateKeyColumns`

duplicateKeyColumns back the fallback for a driver that reports the violation without naming the index.

### `isDuplicateTokenUsageKey`

isDuplicateTokenUsageKey reports whether err is a token_usage unique-index violation.

The authoritative answer is tokenusage.ErrDuplicateKey, which the repository derives from the driver's SQLSTATE 23505. That is checked first and is the path every production write takes.

The text match below is a FALLBACK for error values that never passed through that mapping — a fake repository in a test, or a future write path that forgets to translate. It is deliberately narrow, requiring BOTH the unique-violation phrase AND a known index or column name, because neither half alone is safe: the phrase alone would swallow a violation on some unrelated index, and a name alone would match any error whose text merely quotes the failing INSERT statement. It cannot be relied on by itself — GORM and localized PostgreSQL builds word the message differently — which is exactly why the SQLSTATE mapping exists.

## metrics.go

### `usageJournalPending`

The first request-grade Prometheus series in the repo — until now the only exposition was runtime gauges. Registered explicitly by bootstrap/runtime/metrics.go (the repo deliberately avoids the global prometheus registerer); the collectors live here so the writer can observe without importing bootstrap.

### `usageJournalDeadLettered`

Shared (database) journal series. The table is shared, so every replica reports the same backlog: aggregate with max(), never sum().

### `ObserveJournalIntake`

ObserveJournalIntake counts one durable intake by the store that took it: "db", "file_fallback" or "failed". Lives here so the journal store shares the package's single registration path.

### `PrometheusCollectors`

PrometheusCollectors returns every collector this package owns, for the runtime to register on its explicit per-process registry.

### `observeEvent`

observeEvent records the request-grade series for one normalized event. Called after a successful persist so the series and the table agree.

- `fiveMin, oneHour := tokenusage.CacheCreationSplit(e.CacheCreationTokens, e.CacheCreation1hTokens)`: The TTL split of the same writes. cache_creation stays the total, so these two sum to it rather than adding to it: never add all three kinds together.

## principal_team.go

### `PrincipalTeamID`

PrincipalTeamID returns the container the authenticated credential acts in, taken from the signed tokevo.principal.team_id delegation claim.

This is the ONLY team attribution usage capture may use. It is deliberately not derived from:

- the X-Tokevo-Team-ID header, which the gateway strips inbound because nothing upstream authenticates it;
- contract.ScopeRef at team scope, which resolveRequestScope reads out of the path, body and query — caller-controlled, and it answers "which team is this request ABOUT", not "which team is spending";
- a join through team_members, which cannot answer at all for a user in two teams and would silently pick one.

Returns nil when the credential has no container: a personal key with no default team, a session caller, or a delegation token minted before the claim existed. nil is recorded as NULL and read as "unattributed" rather than guessed at.

## route_baseline.go

### `costBasisBYOKInternal`

withRouteBaseline records an auto-routed request's cost on the strongest tier as model_route.baseline_cost_usd (tokenusage.WithRouteBaseline) on the rows this recorder writes — requests billing does not gate. A settled row is written by the billing settlement instead, which prices it the same way from the settled charge (billingsettle.routeBaseline).

It is recorded only when the served side is a real price too: nothing when the request's own cost was a fallback guess, and nothing for a zero-token failure record. Nor for a request an organization's own key served (byok_internal): its cost is the organization's internal price, which a catalog-priced baseline would turn into a routing saving that is really the organization's discount. Such rows stay out of both sides of the savings.

## service.go

### `recordRetryBackoff`

recordRetryBackoff is the wait schedule between retry attempts for analytics writes (attempts = len+1). Usage records are fire-and-forget from the request path, so a failed write is silent data loss — a brief transient DB error (pool exhaustion, failover, deadlock) should not drop the row.

### `SubjectResolver`

SubjectResolver attributes a usage event to its owning organization when the caller could not do so explicitly. It mirrors the inference usage-limit subject resolution; client telemetry never uses this metering service.

### `Service`

Service records normalized usage events into the analytics tables.

### `NewService`

NewService creates a new usage tracking service.

### `Service.ConfigureWriter`

ConfigureWriter sizes the batch writer Start will launch. Call before Start; calling it later has no effect on a running writer.

### `Service.Start`

Start launches the batch writer (startable contract for runtime.runJob — core-owned). Until Start runs, Submit falls back to the legacy synchronous per-event path, which keeps gateway-mode binaries and unit tests working with no writer goroutine.

### `Service.Stop`

Stop drains and stops the batch writer. Safe when never started.

### `Service.Submit`

Submit takes ownership only after durable intake when a journal is configured. False leaves reservation compensation with the caller. The production runtime always installs a journal; locally constructed services may use the batch writer.

- `w.intake.Add(1)`: Stop closes admission under this lock, then waits for accepted submissions. Organization lookup and durable I/O run concurrently.
- `ctx, cancel := context.WithTimeout(context.Background(), flushTimeout)`: Without a worker, complete the write synchronously before returning ownership.
- `_ = s.settleSkipped(ctx, event)`: failures are logged inside settleSkipped

### `Service.settleSkipped`

settleSkipped finalizes the reservation of an event that wrote no row because RecordTokenUsage was false. Events that do write a row settle inside Record, next to the insert that earned it.

### `Service.Record`

Record writes the normalized usage event to token_usage.

### `Service.record`

- `if errors.Is(err, errKeyConflict) {`: A key conflict and a lost write need different investigations, so they get different alerts. Both are alertable: a conflict is not known to be harmless.

### `Service.writeTokenUsage`

writeTokenUsage retries the same identity and evidence. The database registry verifies replays before returning zero inserted rows; conflicting evidence is an alertable, non-retryable error. Older schema unique-index errors remain failures because those versions cannot verify the stored payload.

- `return fmt.Errorf("%w: %w: execution_id=%s request_id=%s: %w",`: The driver error stays in the chain: callers can classify legacy redeliveries by matching the index name in this text.

### `executionIDForLog`

executionIDForLog renders the event's execution id without dereferencing a nil pointer.

### `Service.ensureExecutionID`

ensureExecutionID repairs a billable event whose funnel failed to mint an execution id, and does it BEFORE the retry loop so every attempt carries the same value.

WHY A SYNTHETIC ID RATHER THAN NULL. Writing the row with execution_id = NULL looks like the conservative choice and is not: chat, messages and passthrough leave request_id NULL too, so such a row is covered by NO partial unique index at all. If attempt 1 commits and reports a transport failure, attempt 2 inserts a SECOND row and the request's tokens and cost are double-counted in token_usage and in both rollups. An over-count is worse than a missing row — it is wrong data that looks right, and no later reconciliation can tell which of the two rows was the duplicate.

WHY NOT REJECT THE EVENT. Dropping it would also lose the org, model, token counts and cost of real provider spend. A synthetic id gives up nothing that was not already lost: it is unjoinable to an attempt, which is exactly what the missing id meant, and the alert below names it so the join can be repaired by hand.

Minting once here rather than per attempt is the whole point: a fresh id per retry would defeat the index just as thoroughly as NULL.

Client telemetry is rejected at intake before this inference-only helper.

### `Service.withOrganization`

withOrganization fills a missing OrganizationID so org-scoped usage analytics see every row. Events that already carry an org (proxy paths attribute via the usage-limit subject) pass through unchanged.

### `Service.ResolveOrganization`

ResolveOrganization resolves the owning organization for a user via the attribution chain Record applies to org-less events: the user's sole org membership. Returns nil when attribution is ambiguous. Batch callers can stamp each event so the per-event fallback short-circuits.

### `Service.withRetry`

withRetry runs fn up to len(recordRetryBackoff)+1 times, backing off between attempts. It gives up immediately once ctx is done so a cancelled caller doesn't keep hammering the database.

### `Service.logDropped`

logDropped emits the alertable signal for a usage record that was permanently lost after retries. Keep the message stable — Loki alerts match on "usage_record_dropped".

### `Service.logKeyConflict`

logKeyConflict reports an insert refused because the key was already taken.

IT DOES NOT CLAIM THE DATA IS SAFE. Without reading the existing row back, this code cannot tell whether the row belongs to this call — an earlier attempt that committed and reported a transport failure — or to a different one, which is what an id reuse or a request_id collision looks like. In the second case THIS request's metering is genuinely missing.

So it is a distinct alertable signal rather than a downgrade: separate from usage_record_dropped, because the remedy differs (find the conflicting row, not the lost one), but not reassuring, because "nothing was lost" is exactly the thing that has not been established. Client telemetry retries are handled independently in their activity store.

### `buildTokenUsage`

- `var teamID *int64`: The team is carried, never derived. Leaving it nil when the event has no team is the honest answer: a personal key with no default team and a session caller genuinely have no container, and guessing one by joining team_members would be wrong for anyone in two teams.

### `credentialSourceColumn`

credentialSourceColumn maps the event's credential source onto the nullable token_usage column: empty means "not captured", never a fake default.

### `tagsColumn`

tagsColumn keeps an untagged row's tags NULL rather than an empty array.

## writer.go

### `WriterConfig`

WriterConfig sizes the batch writer. Zero values take the defaults.

### `WriterConfig.BufferSize`

BufferSize sizes the legacy in-memory queue when no journal is configured. Production Submit waits for its own durable write; it holds no global writer lock across disk or attribution I/O.

### `WriterConfig.BatchSize`

BatchSize flushes when this many events are pending.

### `WriterConfig.FlushInterval`

FlushInterval flushes whatever is pending on this cadence.

### `flushTimeout`

flushTimeout bounds one flush end to end (normalization lookups, the batched insert with its retry ladder — 3 attempts over ~1.2s — and the reservation finalizations). The writer is a single goroutine: without a deadline a hung database wedges it forever, the queue fills, and every subsequent event drops silently as queue_full.

### `batchWriter`

batchWriter turns per-request usage events into batched inserts: one multi-row statement per flush (raw rows + both rollups, see tokenusagerepo.CreateBatchWithRollups) instead of one INSERT plus two trigger upserts per request. It owns everything downstream of Submit: normalization, org attribution, retries, reservation finalization, drop accounting, and the Prometheus series.

### `batchWriter.state`

state is owned by the single durable replay goroutine.

### `batchWriter.backlogAt`

backlogAt is when the shared journal's backlog gauges were last refreshed (replay goroutine only).

### `batchWriter.stop`

stop closes intake and waits for admitted submissions and the worker.

### `batchWriter.submit`

submit enqueues without blocking. False means the event was dropped (queue full or writer stopped) and the caller keeps reservation ownership.

### `batchWriter.flush`

flush persists one batch and settles its reservations. Reservations are finalized with actual amounts whether or not the analytics write survived — mirroring the legacy contract where a handler fell back to FinalizeActual when Record failed — so quota accounting never depends on analytics availability.

- `ctx, cancel := context.WithTimeout(context.Background(), flushTimeout)`: One deadline for the whole flush: a hung database must fail the batch (counted, logged) instead of wedging the single writer goroutine while the queue fills and drops.
- `skipped := make([]UsageEvent, 0)`: Events that write no row but arrived with a reservation: Submit already returned true for them, so the pipeline owns settling the reservation — skipping them entirely would leak the caller's quota until the window expired.
- `n = w.svc.ensureExecutionID(n)`: The execution-id BACKSTOP belongs on this path too, not only on the synchronous Record fallback. This is the path real traffic takes, so a synthesis that only ran on the other one covered the case that does not happen and missed the one that does — and `funnel_conformance_test`'s claim that runtime "covers part of the gap" was true only of Record.

  Every funnel site inline-mints today, so this is unreachable now; the point of a backstop is the site that forgets tomorrow, which would otherwise write NULL silently (the column's absence has no error).
- `n.CostUSD = rows[i].EstimatedCostUSD`: The repo row carries the cost RecordUsageBatch may have computed; observe that, not the pre-normalization zero.
