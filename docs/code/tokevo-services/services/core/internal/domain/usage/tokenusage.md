# tokevo-services/services/core/internal/domain/usage/tokenusage

## analytics.go

This file is the usage analytics API (analytics A10): ONE query family that every scope level — the caller, one API key, a team, an organization, the platform — reads through. The level is a predicate (AnalyticsScope), not a separate handler family, so a team and an organization answer the same questions in the same shapes and the frontend renders them with one kit.

Aggregates read the rollups (token_usage_5min / token_usage_daily); only the request-grade questions the rollups cannot answer — outcomes, latency, cache tokens, the raw listing — touch token_usage, and each of those is bounded by the same indexed scope columns the fact table already carries.

### `AnalyticsScope`

AnalyticsScope is the boundary a query is confined to plus the optional dimension filters inside it. Every field is a conjunct; the zero value is the whole platform.

A nil pointer means "any"; a pointer to zero means "unattributed" (the rollups store 0 / the all-zeros UUID for rows recorded without that dimension, the raw table stores NULL). APIKeyID follows the v2 filter vocabulary: "" any, KeyFilterUnattributed, or a UUID.

### `AnalyticsScope.TeamIDs`

TeamIDs widens TeamID to a SET: the team and every team beneath it (`include_descendants=true`). When non-empty it replaces TeamID in every predicate; TeamID is kept alongside so callers that need "which team was asked for" (rosters, digests) still know.

### `AnalyticsScope.AgentID`

AgentID narrows to one agent identity as recorded at request time: "" any, UnattributedBreakdownKey for rows recorded without an assignment, or a validated agentattr identity. The rollups do not carry it, so a query with an agent filter is answered from the fact table and is bounded to MaxReliabilitySpan by the handler.

### `AnalyticsScope.Tag`

Tag narrows to the requests carrying one caller X-Tokevo-Tag label: "" any, UnattributedBreakdownKey for untagged requests, or a tag in usagemeta.NormalizeTag form. Labels only: it narrows inside the scope above and never widens it. Like AgentID it has no rollup column, so a tag-filtered query reads the fact table, bounded to MaxReliabilitySpan by the handler.

### `AnalyticsScope.Client`

Client narrows client-session reads (Insights) to one coding tool as the telemetry names it ("claude-code", "codex-cli", …). The billing rollups carry no client, so usage analytics requests that name one are refused.

### `AnalyticsScope.ReadsFactTable`

ReadsFactTable reports whether the scope carries a predicate only the raw fact table can answer, so the rollup readers must fall back to it.

### `AnalyticsQuery`

AnalyticsQuery is a scope over a half-open time window [StartDate, EndDate).

### `AnalyticsQuery.ExportByOrganization`

ExportByOrganization sums an export over teams and API keys, which its rows then leave empty.

### `BreakdownDimension`

BreakdownDimension names a rollup dimension a scope can be grouped by.

### `BreakdownWorkloadClass`

BreakdownWorkloadClass groups by the caller-declared workload class. It is read from the fact table, not the rollups.

### `BreakdownAgent`

BreakdownAgent groups by the API key's manual agent classification as recorded at request time. Fact-table only, like workload class; the row Key is the stable agent identity, and rows recorded without an assignment fold into UnattributedBreakdownKey.

### `BreakdownTag`

BreakdownTag groups by caller X-Tokevo-Tag labels. Fact-table only. A request carrying two tags counts under both, so tag rows do not sum to the scope total; untagged rows fold into UnattributedBreakdownKey.

### `ParseBreakdownDimension`

ParseBreakdownDimension accepts the wire vocabulary; ok is false otherwise.

### `BreakdownDimension.ReadsFactTable`

ReadsFactTable reports whether a dimension lives only on token_usage (no rollup column), so its breakdown and grouped series scan the fact table and are bounded to MaxReliabilitySpan.

### `BreakdownSort`

BreakdownSort orders a breakdown; the wire vocabulary is the field name.

### `ParseBreakdownSort`

ParseBreakdownSort accepts the wire vocabulary, defaulting to tokens.

### `UnattributedBreakdownKey`

UnattributedBreakdownKey is the Key a breakdown row carries when the dimension was not recorded (session traffic for keys, no team, no org). It doubles as the filter value that selects those rows again, which is what lets a dashboard drill into "everything without a team".

### `PrincipalKindAgent`

PrincipalKindAgent marks a row, member or session whose principal is an organization's agent rather than a person.

### `DefaultAnalyticsGranularity`

DefaultAnalyticsGranularity picks the bucket a window renders legibly at: 5-minute buckets up to two days, hours up to two weeks, days beyond.

### `MaxAnalyticsSpan`

MaxAnalyticsSpan bounds a window per granularity so one request cannot demand tens of thousands of buckets: 5-minute buckets over a month are ~8.6k points, hours over a year ~8.8k.

### `MinAnalyticsSpan`

MinAnalyticsSpan is the shortest window the family answers. The finest rollup is five minutes, so a sub-minute window has no honest answer, and PreviousWindow's one-second adjacency needs a window it cannot swallow.

### `MaxReliabilitySpan`

MaxReliabilitySpan bounds the window the reliability endpoints answer. Unlike the aggregate figures, which read the pre-summarised rollups, reliability reads the raw token_usage table with ordered-set percentile aggregates (a sort over every matched row), so a year-long window is a year-long scan on every request — cheap for the caller, not for the database, and reachable from the low-privilege self and org-member surfaces. Ninety-two days covers the longest preset (90 days) with slack; a longer window still gets its rollup-backed totals and series, just not the raw-scan reliability figures.

### `ReliabilityAvailable`

ReliabilityAvailable reports whether a window is short enough for the reliability endpoints. The frontend checks the same bound so it skips the request rather than showing an error.

### `MaxUnalignedAnalyticsSpan`

MaxUnalignedAnalyticsSpan bounds a window whose bounds do not sit on UTC day edges. Such a window is answered from the 5-minute rollup (a daily bucket cannot express "from noon"), and a year of 5-minute rows across a busy organization is not a dashboard query. Date-only bounds get the full MaxAnalyticsSpan.

### `DayAligned`

DayAligned reports whether both exclusive window edges are UTC midnights.

### `PreviousWindow`

PreviousWindow is the adjacent half-open window of equal duration.

### `Service.GetAnalyticsSummary`

GetAnalyticsSummary reads the scope's totals for the window and for the window before it.

### `Service.GetAnalyticsSeries`

GetAnalyticsSeries reads the scope's activity time-series, grouped by a dimension when groupBy is set (top N groups by tokens; the rest are left to the client to fold into "other" from the ungrouped totals).

### `Service.GetAnalyticsBreakdown`

GetAnalyticsBreakdown reads one page of the scope grouped by a dimension.

### `Service.GetAnalyticsReliability`

GetAnalyticsReliability reads the scope's outcome and latency aggregate.

### `Service.GetAnalyticsReliabilitySeries`

GetAnalyticsReliabilitySeries reads the scope's outcome/latency series.

### `Service.ListAnalyticsRequests`

ListAnalyticsRequests returns one page of the scope's raw generations plus whether another page exists (the handler encodes the cursor opaquely).

## analytics_cost.go

### `Service.GetAnalyticsCostToServe`

GetAnalyticsCostToServe reads the aggregate and derives the ratios the repository leaves to the domain.

### `finalizeCostToServe`

finalizeCostToServe derives coverage and margins from the sums. Exported through the service so the arithmetic is tested once, here.

## api_v2.go

This file is the usage API v2 surface (analytics A6): the caller-facing generation detail, filtered activity, per-key aggregates, and the recent-generations listing. Everything here is scoped to one user — the caller — by construction; org- and platform-scoped variants live behind their own gates elsewhere.

### `modelRouteOf`

modelRouteOf reads the auto-routing summary from a routing_decision document; nil when the request was not auto-routed or the document does not parse (a row must still list if its evidence is damaged). Rows written by the batch path before it was fixed hold the document double-encoded — a jsonb string of escaped JSON — so a string is unwrapped once first.

### `GenerationFromRow`

GenerationFromRow projects a token_usage row into the caller-facing shape.

### `ActivityGranularity`

ActivityGranularity selects the rollup an activity query reads. Hour buckets are aggregated from the 5-minute rollup at query time.

### `UnattributedKeySentinel`

UnattributedKeySentinel is the all-zeros UUID the rollups store for rows recorded without key attribution (session traffic, pre-A5 history) — the schema. On the raw table the same traffic reads NULL.

### `KeyFilterUnattributed`

KeyFilterUnattributed is the caller-facing filter value selecting traffic with no key attribution (NULL on raw rows, the sentinel on rollups).

### `ActivityFilter`

ActivityFilter narrows an activity time-series. Model/Provider/APIKeyID are exact matches against the rollup dimensions ("" = all); APIKeyID also accepts KeyFilterUnattributed.

UserID, OrganizationID and TeamID are the scope predicates (analytics A10): each is applied when set and every caller-facing handler sets at least one, so no query here is ever unscoped by accident — the platform surface, the one legitimately unscoped reader, is gated at platform-admin standing. A nil OrganizationID / TeamID means "any"; a pointer to 0 selects the unattributed rows (the rollup sentinel, NULL on the raw table).

### `ActivityFilter.AgentID`

AgentID follows AnalyticsScope.AgentID: "" any, "none" unassigned, or an agent identity. Forces the fact-table source (no rollup column).

### `ActivityFilter.Tag`

Tag follows AnalyticsScope.Tag: "" any, "none" untagged, or one tag. Forces the fact-table source too.

### `RequestStatusFilter`

RequestStatusFilter narrows the listing by outcome.

### `RequestsSuccess`

- `RequestsSuccess RequestStatusFilter = "success"`: error_class IS NULL

### `RequestsError`

- `RequestsError   RequestStatusFilter = "error"`: error_class IS NOT NULL

### `RequestFilter`

RequestFilter narrows and paginates the recent-generations listing. Pagination is keyset on (created_at, id) descending: BeforeCreatedAt / BeforeID exclude everything at-or-after the cursor row. Zero values mean "from the newest".

### `RequestFilter.UserID`

UserID / OrganizationID / TeamID are the scope predicates; see ActivityFilter for their semantics.

### `RequestFilter.APIKeyID`

APIKeyID filters to one credential ("" = all); KeyFilterUnattributed selects rows recorded without key attribution (api_key_id IS NULL).

### `RequestFilter.AgentID`

AgentID filters to one agent identity as recorded at request time ("" = all; "none" = rows recorded without an assignment).

### `RequestFilter.Tag`

Tag filters to the rows carrying one X-Tokevo-Tag label ("" = all; "none" = untagged rows).

### `RequestFilter.Route`

Route narrows to auto-routed requests; the zero value lists every row.

### `RouteFilter`

RouteFilter narrows a listing by the `tokevo/auto` routing record (routing_decision.model_route). Tier or Reason imply Routed.

### `RouteFilter.Narrows`

Narrows reports whether the filter narrows anything.

### `Service.GetMyGeneration`

GetMyGeneration returns one generation by request id, scoped to the owner. A row belonging to another user is indistinguishable from a missing one.

### `BillingStatusNotBilled`

BillingStatusNotBilled is the answer for a generation with no billing attempt. Spelled here rather than imported from billinggeneration so this package does not depend on the money-path domain for one string; the vocabulary is pinned equal by a test.

### `BillingStatusUnknown`

BillingStatusUnknown is what a generation carries when the billing-status lookup FAILED — as opposed to succeeding and finding no attempt, which is `not_billed`. The two used to collapse into `not_billed` on a transient outage, which told a customer their charged generation was free. The web app already renders a status outside the closed vocabulary as-is with an unknown settlement, so "unknown" is shown as the word rather than as a wrong answer.

### `BillingStatusResolver`

BillingStatusResolver answers, for a batch of execution ids, the billing status of each generation that HAS a billing attempt. Ids with no attempt are absent from the map and read as not_billed. Implemented by the billinggeneration repository; nil leaves every row not_billed, which is the truth on a deployment where billing is not wired.

### `BillingStatusWired`

BillingStatusWired is the marker ProvideUsageBillingStatusWiring returns so Wire keeps a provider whose whole job is the SetBillingStatusResolver side effect (see infra.ProvideRBACMirrorWiring for the pattern).

### `Service.SetBillingStatusResolver`

SetBillingStatusResolver wires the settlement lookup onto the service.

### `Service.annotateBillingStatus`

annotateBillingStatus fills BillingStatus on each generation from one batch lookup. A row with no execution id can have no attempt and stays not_billed.

IT NEVER FAILS THE LISTING. The generations were already fetched; the billing status is a decoration joined from billing_attempts, and a transient failure of that join used to turn GET /v1/usage/me/requests (and the single-generation read) into an error for rows the caller had every right to see. On failure the rows go out marked `unknown` — NOT `not_billed`, which is a positive statement that no attempt exists and would tell a customer a charged generation was free — and the failure is logged where an operator will find it.

### `Service.GetMyActivity`

GetMyActivity returns the filtered activity time-series from the rollups.

### `Service.ListMyRequests`

ListMyRequests returns one page of recent generations inside the filter's scope plus whether another page exists (the handler encodes the cursor opaquely). Despite the name it serves every analytics scope — the org and platform surfaces set OrganizationID instead of UserID.

### `Service.GetMyKeyUsage`

GetMyKeyUsage returns per-key aggregates for the caller's traffic.

### `keyDetailRecentLimit`

keyDetailRecentLimit bounds the embedded recent-generations listing; the full history stays on /v1/usage/me/requests with its cursor.

### `Service.GetMyKeyDetail`

GetMyKeyDetail returns one key's drilldown. The zero-traffic case is a valid detail (empty series), not an error: key existence is the API-keys surface's concern, usage only reports what was recorded.

- `s.annotateBillingStatus(ctx, recent)`: THE SAME DECORATION THE OTHER TWO GENERATION READS GET. GenerationFromRow starts every row at not_billed, and this listing used to go out without the billing_attempts join its siblings (GetMyGeneration, ListMyRequests) apply — so GET /v1/usage/me/keys/:apiKeyId told a customer every charged generation on the key was free, while /v1/usage/me/requests showed the same rows as captured.

## export.go

### `DailyExportRow`

DailyExportRow is the usage of a day that shares an organization, team, API key, model, provider, set of tags, cost basis and price version. Zero ids mean "unattributed", which the FOCUS builder names. `Price` is empty when no known price explains the cost.

### `MaxExportRows`

MaxExportRows bounds one export. A caller that reaches it asks for a shorter window. One of these becomes up to five rows of the file.

### `exportRoundingPerRequest`

The export states a unit price, so the price must explain the cost more closely than for cache savings: within a millionth of a dollar for each request, which is what rounding a settled charge can add.

### `Service.GetDailyExportRows`

GetDailyExportRows reads the usage for the scope and window and finds the price of each line.

## model.go

### `TokenUsage`

TokenUsage represents a single token usage record

### `TokenUsage.Inserted`

Inserted is a committed write receipt, never a persisted business field.

### `TokenUsage.SettledAt`

SettledAt marks a row that carries a SETTLED customer charge (AT-30).

It is set only by the AT-17 settle transaction, and once set the database refuses to change or delete the row: the resolution and its envelope record the same charge, and reconciliation runs forward from a watermark — so a later rewrite of the customer-facing copy would never be re-examined by anything.

### `TokenUsage.TeamID`

TeamID is the container the CREDENTIAL acts in, resolved at admission from the signed tokevo.principal.team_id claim. NULL means the request had no team context — a personal key with no default team, or a session caller. It is never reconstructed by joining team_members: a user in two teams has no determinate team for a past request.

### `TokenUsage.ProviderCostUSD`

ProviderCostUSD is the cost to serve: what the provider charged for this request, from the provider model's catalog price lines at record time. NULL when the model had no price line — "unpriced", which is not "free". EstimatedCostUSD stays the price charged.

### `TokenUsage.ExecutionID`

ExecutionID is the A0 EX-1 canonical generation id: server-minted, one per attempt, never caller-suppliable (EX-2), and the join key between this row and the money half (EX-3). NULL on rows recorded before billing PR C0 and on OTLP rows, which key on RequestID instead (EX-4).

### `TokenUsage.CacheCreation1hTokens`

CacheCreation1hTokens is the part of CacheCreationTokens written with a one-hour TTL. A SUBSET: the 5m part is CacheCreationTokens minus this, and TotalTokens does not count it again. Zero on rows written before the split, which were all metered as 5m.

### `TokenUsage.RoutingTarget`

RoutingTarget is the upstream/provider model id actually executed for this request. It differs from Model (the requested/public model id) whenever routing resolved a different provider model or a fallback was triggered (e.g. Anthropic -> MiniMax). Empty when no routing was attributed.

### `TokenUsage.APIKeyID`

Request-grade analytics dimensions. All nullable: history predating the migration, and paths that cannot capture a value, read NULL rather than a fake zero. APIKeyID is the auth-side api_keys.id; on the gateway-fronted path it stays nil until the delegation claim from billing A2a is consumed (analytics A5).

### `TokenUsage.AgentType`

AgentType / AgentID / AgentRevision are the key's manual agent classification as admitted for this request: claude_code | codex | opencode | custom, the stable grouping identity (the type name, or custom:\<16 hex>), and the assignment revision the request observed. NULL on history, on unassigned keys and on session traffic; never back-filled from the key's current assignment.

### `TokenUsage.Status`

Status is what the client received; UpstreamStatus is what the provider returned when the two differ (fallback responses mask upstream errors).

### `TokenUsage.UsageReported`

UsageReported separates missing provider accounting from measured zeroes. Nil leaves presence unspecified for producers that do not supply the flag.

### `TokenUsage.WorkloadClass`

WorkloadClass is the caller-declared class of work this request was (X-Tokevo-Workload-Class): lower-case, at most 64 characters, open vocabulary until the Big-T taxonomy publishes its tiers. NULL when the request carried none.

### `TokenUsage.LaunchID`

LaunchID, ClientSessionID and UpstreamRequestID are what the CLIENT attached to the request: the id `tokevo launch` minted for its process (X-Tokevo-Launch-Id, shared with the OTLP exports), the session id the agent put in its body or headers, and the request id the client saw on the response. Insights joins client telemetry to this row by them. Labels only — never authorization, pricing or quota inputs.

### `TokenUsage.Tags`

Tags are the caller's X-Tokevo-Tag labels: lower-case, sorted, at most 16 of at most 64 characters each. NULL when the request carried none. Labels only — never authorization, pricing or quota inputs.

### `TokenUsage.CredentialSource`

CredentialSource is which secret served the request: "provider_key" or "pool" (domain/routing/credentialsource). PoolCredentialID is the Claude Pool credential when the source is the pool. Both nullable: history reads NULL, and there is no FK so rows outlive a revoked credential just as api_key_id outlives key deletion.

### `TokenUsage.OrgCredentialID`

OrgCredentialID is the organization's own key that served the row (credential_source "org_key"). ListCostUSD is Tokevo's list value of such a request: estimated_cost_usd then holds the org's internal price, and nothing was charged.

### `TokenUsage.CostIsExplicit`

CostIsExplicit says the producer priced the row, so a zero EstimatedCostUSD is the price (an organization's free internal price) and not a missing one. Not stored.

### `TokenUsage.TableName`

TableName returns the table name for TokenUsage

### `TokenUsageDaily`

TokenUsageDaily represents aggregated daily token usage

### `TokenUsageDaily.OrganizationID`

OrganizationID is the owning org dimension of the rollup row; 0 means the raw rows were never attributed (pre-backfill history only).

### `TokenUsageDaily.APIKeyID`

APIKeyID is the credential dimension of the rollup row; the all-zeros UUID means unattributed (session traffic, pre-A5 history).

### `TokenUsageDaily.TableName`

TableName returns the table name for TokenUsageDaily

### `UserUsage`

UserUsage represents usage for a specific user

### `UsageFilter`

UsageFilter represents filter options for querying usage

### `UserUsageDetail`

UserUsageDetail represents detailed usage for a specific user (admin view)

### `UserUsageDetail.Name`

Name is the principal's display name: a person's name, or an agent's name when PrincipalKind is "agent" (agents have no email). Filled by the scoped member listing only.

### `ActivityBucket`

ActivityBucket represents a 5-minute bucket of usage activity

### `TokenUsage5Min`

TokenUsage5Min represents aggregated 5-minute token usage

### `TokenUsage5Min.OrganizationID`

OrganizationID is the owning org dimension of the rollup row; 0 means the raw rows were never attributed (pre-backfill history only).

### `TokenUsage5Min.APIKeyID`

APIKeyID is the credential dimension of the rollup row; the all-zeros UUID means unattributed (session traffic, pre-A5 history).

### `TokenUsage5Min.TableName`

TableName returns the table name for TokenUsage5Min

### `ModelPrice`

ModelPrice is the per-token rate pair for one model, including cache-creation and cache-read pricing when the provider charges separately. All values are USD per single token (multiply by 1e6 for $/M).

For Anthropic prompt-caching: cache-creation is billed at 1.25× the prompt rate, cache-read at 0.10× the prompt rate. A model whose price has no cache line carries the prompt rate here, so cached input is never free by omission; a zero field means the price sets that line to zero.

### `ModelPrice.CacheCreation1hPrice`

CacheCreation1hPrice is the one-hour cache-write rate, nil when the catalog carries no per_1k_cache_creation_1h_tokens line; 1h writes are then priced at CacheCreationPrice. A pointer with omitempty so a price without the line marshals exactly as it did before the field existed, which keeps the estimate-v1 pricing_version hash of every existing model unchanged.

### `CacheCreationSplit`

CacheCreationSplit divides a cache-write total into its five-minute and one-hour parts. oneHour is a subset of total, so it is clamped to [0, total]: the parts always sum to the total and neither is negative, whatever a caller passes.

### `Granularity`

Granularity represents the time granularity for aggregated queries

### `ParseGranularity`

ParseGranularity converts a string to a Granularity value, defaulting to days

### `UsageStatistics`

UsageStatistics represents min/mean/max statistics for usage

### `StatRow`

StatRow represents min/mean/max values

### `PlatformDailyTrend`

PlatformDailyTrend represents daily trend data for platform-wide charts

### `LeaderboardEntry`

LeaderboardEntry represents a single user entry in the leaderboard

### `LeaderboardEntry.AvgTokensPerRequest`

AvgTokensPerRequest = total_tokens / request_count. Performance carries the same figure.

### `LeaderboardEntry.Performance`

Deprecated: alias for AvgTokensPerRequest, kept for API clients that still read it.

### `UserDailyUsage`

UserDailyUsage represents a single day's usage for a user (for mini charts)

### `LeaderboardResponse`

LeaderboardResponse represents the paginated leaderboard response

### `LeaderboardFilter`

LeaderboardFilter represents filter/sort options for the leaderboard

### `LeaderboardFilter.SortBy`

- `SortBy       string`: "tokens", "requests", "daily_avg", "performance"

### `LeaderboardFilter.InternalOnly`

- `InternalOnly bool`: Filter to INTERNAL_EMAIL domains or approved invites

### `LeaderboardFilter.Provider`

- `Provider     string`: Filter by provider (e.g. "anthropic", "minimax", "research")

### `PlatformStats`

PlatformStats represents aggregated platform statistics for stats cards

### `UserUsageDetailEnhanced`

UserUsageDetailEnhanced represents enhanced detailed usage for a specific user (admin view)

### `DailyUsageDetail`

DailyUsageDetail represents a single day's detailed usage for chart data

### `PriceLookup`

PriceLookup resolves a model identifier to its pricing rate. The only real implementation is the provider_models catalog (analytics/pricing.DBSource), which bootstrap registers with SetDefaultPriceLookup. There is no hardcoded price table behind it: a model the catalog does not price costs the fallback rate, and billing refuses to charge at that rate (pricing.CheckReadiness).

### `unpricedLookup`

unpricedLookup prices nothing. It is the lookup before bootstrap registers the catalog, so a process that never wires one (a unit test, an offline tool) estimates every model at the fallback rate instead of at a price nobody configured.

### `defaultLookup`

defaultLookup is mutable so application bootstrap can swap in the DB-backed catalog at startup.

### `SetDefaultPriceLookup`

SetDefaultPriceLookup overrides the package-level price source of the estimates. Call this once at application bootstrap to point pricing at the admin-editable DB-backed source. nil restores the lookup that prices nothing.

### `DefaultPriceLookup`

DefaultPriceLookup returns the currently registered lookup (for tests and the backfill command).

### `FallbackPrice`

FallbackPrice is the conservative $3/$6 per 1M rate an estimate uses for a model the catalog does not price. Billing refuses to charge at it.

### `PriceOf`

PriceOf is the per-token price of a catalog price, each class at the rate it is charged at (price.Rate). It is false when the price has neither a prompt nor a completion line.

### `Tokens`

Tokens are one request's token counts by class. CacheCreation1h is the one-hour part of CacheCreation, not a class beside it.

### `ModelPrice.Cost`

Cost is what the tokens cost at the price.

### `CacheSavings`

CacheSavings is what cacheReadTokens saved against the full prompt rate. It is zero for a model without a cheaper cache-read rate.

### `EstimateCost`

EstimateCost prices tokens at the first of models the lookup knows, or at FallbackPrice. Callers pass the public id and the executed upstream id, because catalog rows are keyed by either.

### `ResolvePriceWithBasis`

ResolvePriceWithBasis obtains one rate snapshot and its evidence together.

## repository.go

### `ErrDuplicateKey`

ErrDuplicateKey reports that a write violated one of token_usage's unique indexes.

Declared in the domain and wrapped by the repository from the driver's SQLSTATE 23505, which is the only reliable signal for this. Callers used to infer it by searching the error text for "duplicate key" and an index name, and that is fragile in both directions: GORM and localized PostgreSQL builds can word the message differently ("duplicated key not allowed"), so a genuine conflict could be missed and retried as if transient — while a broad text match could swallow an unrelated failure that merely quoted the failing statement.

Mapping it at the repository keeps the dependency direction R1 requires: the driver stays behind the boundary and the domain gets a sentinel.

### `Repository`

Repository defines the interface for token usage data access

### `Repository.Create`

Create stores a new token usage record.

A duplicate execution_id is an ERROR here, deliberately: the schema's unique index is what stops usagetracking.Service.Record's three-attempt retry from double-counting a cost in the two trigger-maintained rollups.

The error wraps ErrDuplicateKey when the row collides with one of token_usage's unique indexes, so a caller can tell that case from a failure.

### `Repository.CreateForSettlement`

CreateForSettlement stores the row the AT-17 settle transaction owns, ADOPTING an existing row for the same execution_id instead of failing on it.

A usage row can exist before its attempt settles. A plain INSERT would then hit the unique index, roll the whole settlement back, and do so again on every finalizer pass, so the customer's credit would never be released.

ON CONFLICT IT UPDATES THE COST AND NOTHING ELSE. AT-30 makes `usage.cost` the customer charge, and the existing row holds an analytics ESTIMATE — so the money column must be corrected. Every other column is the request handler's own observation, which is strictly better than anything a settlement could reconstruct after the fact, so it is left alone.

The rollups follow: trg_correct_token_usage_rollups applies the difference to the 5-minute and daily buckets.

### `Repository.CreateBatchWithRollups`

CreateBatchWithRollups stores many usage records in one statement and applies the token_usage_5min / token_usage_daily rollups for exactly the rows that were actually inserted (request_id duplicates are skipped and never roll up — the semantics the retired AFTER INSERT triggers enforced by failing the whole insert). Returns how many raw rows were inserted.

### `Repository.GetGenerationByRequestID`

GetGenerationByRequestID fetches one row by request id, scoped to its owner. Returns (nil, nil) when no matching row exists.

### `Repository.GetActivityPoints`

GetActivityPoints returns the filtered activity time-series from the rollup tables (usage API v2).

### `Repository.ListUserRequests`

ListUserRequests returns up to Limit+1 raw rows matching the filter, newest first (the +1 signals another page to the caller).

### `Repository.GetUserKeyUsage`

GetUserKeyUsage aggregates the user's traffic per API key.

### `Repository.GetUserKeyTotals`

GetUserKeyTotals aggregates one key's traffic for the user. KeyFilterUnattributed selects rows with no key attribution.

### `Repository.GetByID`

GetByID retrieves a token usage record by ID

### `Repository.GetUserUsage`

GetUserUsage retrieves aggregated usage for a user within a date range

### `Repository.GetDailyAggregates`

GetDailyAggregates retrieves daily aggregated usage based on filters

### `Repository.GetTopUsers`

GetTopUsers retrieves top users by token usage within a date range source: "" for all, "proxy" for proxy-only, "otlp" for OTLP-only

### `Repository.GetTotalUsage`

GetTotalUsage retrieves total platform usage within a date range source: "" for all, "proxy" for proxy-only, "otlp" for OTLP-only

### `Repository.GetUsageByModel`

GetUsageByModel retrieves usage grouped by model within a date range source: "" for all, "proxy" for proxy-only, "otlp" for OTLP-only

### `Repository.GetUsageByProvider`

GetUsageByProvider retrieves usage grouped by provider within a date range source: "" for all, "proxy" for proxy-only, "otlp" for OTLP-only

### `Repository.GetAllUsersUsage`

GetAllUsersUsage retrieves aggregated usage for all users within a date range (admin)

### `Repository.GetUserUsageDetail`

GetUserUsageDetail retrieves detailed usage for a specific user (admin)

### `Repository.GetUsageStatistics`

GetUsageStatistics retrieves platform-wide min/mean/max statistics for the date range.

### `Repository.GetUsageStatisticsWithGranularity`

GetUsageStatisticsWithGranularity retrieves min/mean/max statistics with specified granularity

### `Repository.GetPlatformDailyTrends`

GetPlatformDailyTrends retrieves daily trend data for platform-wide charts

### `Repository.GetPlatformTrendsWithGranularity`

GetPlatformTrendsWithGranularity retrieves trend data with specified granularity

### `Repository.GetLeaderboard`

GetLeaderboard retrieves paginated leaderboard entries with optional sorting

### `Repository.GetUserDailyUsageForLeaderboard`

GetUserDailyUsageForLeaderboard retrieves daily usage for multiple users (for mini charts)

### `Repository.GetPlatformStats`

GetPlatformStats retrieves aggregated platform statistics for stats cards

### `Repository.GetUserEnhancedDetails`

GetUserEnhancedDetails retrieves enhanced user details for the user modal

### `Repository.GetUsageByOrganization`

GetUsageByOrganization retrieves platform usage grouped by owning organization within a date range (platform-admin breakdown).

### `Repository.GetScopedTotalUsage`

Scoped variants filter on token_usage.organization_id for the delegated org dashboards. Kept as a separate family so the platform-wide signatures above stay untouched.

### `Repository.GetAnalyticsTotals`

Analytics A10 — the scope-generic family (see analytics.go). Totals, breakdowns and grouped series read the rollups; reliability reads the raw fact table because outcomes and latency are not rolled up.

### `Repository.GetAnalyticsCostToServe`

GetAnalyticsCostToServe reads the price charged beside the provider's cost over the fact table (analytics_cost.go).

### `Repository.GetDailyExportRows`

GetDailyExportRows reads the daily sums for an export (export.go).

### `ScopeFilter`

ScopeFilter narrows usage queries to an organization and/or team.

## route_baseline.go

### `WithRouteBaseline`

WithRouteBaseline prices an auto-routed request's tokens at the routing decision's baseline model — what the request would have run on had every `tokevo/auto` request gone to the strongest tier (modelrouter Decision.BaselineModel) — and returns the routing document with the figure recorded as model_route.baseline_cost_usd. The routing report sums it beside the request's own cost to show what routing saved.

cost is what the request itself cost, and the caller vouches that it is a real price for these tokens: a request served by its baseline model is its own baseline, so the two figures agree exactly. Every other baseline is priced from the catalog, and nothing is recorded when the catalog has no price for it, because a saving against an invented rate is not a saving. The same tokens are priced at the baseline — a stronger model might have answered in more or fewer, so the figure is an estimate of the alternative at list price, not a measurement of it.

The document comes back unchanged (the same pointer) when there is nothing to price. Both writers of token_usage call it: the analytics recorder (usagetracking) and the billing settlement (billingsettle).

The rules tried on the request (model_route.rule_trials) are priced the same way, each as cost_usd.

- `amount = rate.Cost(tokens)`: The 1h part of the cache writes at the baseline's 1h rate, as the request's own charge prices it; a baseline without a 1h line prices them at its cache-write rate.
- `priced, err := json.Marshal(baselineCost.String())`: A string, as the other money fields travel, so no float rounding reaches the report's sums.

## service.go

### `Service`

Service provides token usage business logic

### `Service.billingStatus`

billingStatus is optional; see SetBillingStatusResolver.

### `NewService`

NewService creates a new token usage service

### `Service.RecordUsage`

RecordUsage records a new token usage event. It routes through the batch path so the rollups (owned by the application since the schema trigger retirement) apply to single-row writes too.

### `Service.RecordUsageBatch`

RecordUsageBatch normalizes and persists many usage rows in one statement, applying the token_usage_5min/daily rollups for exactly the rows inserted. request_id replays are silently skipped (and never roll up) — the batch equivalent of the unique-violation the old single-row path surfaced. Returns how many raw rows were inserted.

### `normalizeUsageRow`

normalizeUsageRow fills the derived columns a caller may omit.

- `hasTokens := usage.PromptTokens+usage.CompletionTokens+usage.CacheCreationTokens+usage.CacheReadTokens > 0`: Calculate cost if not provided. Zero-token rows (failure records) skip the lookup entirely — pricing a request that produced no tokens can only yield zero, and skipping avoids a spurious fallback_pricing_used warn for every errored call to an unpriced model.
- `if usage.TotalTokens == 0 {`: Calculate TotalTokens from individual counters when not provided. Note: this diverges from what some providers report as total_tokens in their API response — those values reflect prompt+completion only. We include CacheCreationTokens and CacheReadTokens because they carry separate billing rates; omitting them would undercount the actual token volume and break billing accuracy. Do not remove cache tokens from this sum.
- `if usage.CreatedAt.IsZero() {`: Raw SQL bypasses GORM's autoCreateTime; a zero created_at must not reach the rollup bucketing.

### `Service.RecordSettled`

RecordSettled records a usage row whose cost has ALREADY been decided by a settlement, and does not recompute it.

It exists because RecordUsage's convenience is exactly wrong for a settled charge. That method recomputes a ZERO cost from the price catalog, on the reasonable assumption that a zero means "nobody worked it out" — but ADR-0002 AT-30 makes `usage.cost` the CUSTOMER CHARGE and nothing else, and a settlement that charged nothing (every RELEASE: a provider rejection, a client disconnect with no evidence, the AT-36 window expiry) has a genuine, deliberate zero. Sent through RecordUsage it would come out with a per-token estimate in the column an invoice is read from — a charge the customer never incurred, in the one field AT-30 reserves for what they did.

The two paths are separate methods rather than a flag because the flag would be the thing somebody forgets: an analytics caller that wanted the recompute and a settlement caller that must not have it are different callers with different obligations, and naming them apart is what makes the settlement path's requirement visible at the call site.

It joins the caller's ambient transaction, because AT-17 makes the usage row part of the one settle transaction.

- `if usage.TotalTokens == 0 {`: The token sum is still derived when absent, for the reason RecordUsage gives: cache tokens carry their own rates and omitting them undercounts volume.
- `return s.repo.CreateForSettlement(ctx, usage)`: ADOPTING rather than plain Create, because a pre-C2 attempt already has a row for this execution: PR C1 shipped admission without settlement, so its producers wrote the usage row and left the attempt for C2 to resolve. A plain INSERT would hit the schema's unique index, roll the whole settlement back, and do so on every finalizer pass forever — the customer's credit never released. See tokenusage.Repository.CreateForSettlement.

### `Service.GetMyUsage`

GetMyUsage retrieves usage summary for a user within a date range

### `Service.GetMyDailyUsage`

GetMyDailyUsage retrieves daily aggregated usage for a user

### `Service.GetPlatformUsage`

GetPlatformUsage retrieves total platform usage (admin only). source: "" for all, "proxy" for proxy-only, "otlp" for OTLP-only.

- `totalUsage.CacheSavingsUSD = applyCacheSavings(byModel)`: Cache savings are model-priced: attribute per model row and roll up to the total. byProvider carries no model id, so its per-row saving stays zero.

### `Service.GetDailyTrends`

GetDailyTrends retrieves daily usage trends with optional filters

### `Service.GetUsageByOrganization`

GetUsageByOrganization retrieves platform usage grouped by owning organization (platform-admin breakdown).

### `UnattributedOrganizationName`

UnattributedOrganizationName labels the OrganizationID 0 bucket in per-organization summaries. See OrgUsageSummary for what lands there.

### `Service.GetScopedUsage`

GetScopedUsage retrieves usage totals and breakdowns for one org or team. Reuses the PlatformUsageResponse shape (without TopUsers — the members endpoint carries the per-member breakdown) so dashboards can share DTOs.

### `Service.GetScopedTrends`

GetScopedTrends retrieves chart trend data for one org or team.

### `Service.GetScopedMemberUsage`

GetScopedMemberUsage retrieves the paginated per-member breakdown for one org or team.

### `Service.GetAllUsersUsage`

GetAllUsersUsage retrieves usage for all users (admin only)

### `Service.GetAdminUserUsage`

GetAdminUserUsage retrieves detailed usage for a specific user (admin only)

### `Service.GetPlatformStatistics`

GetPlatformStatistics retrieves min/mean/max statistics for the date range (admin only)

### `Service.GetPlatformStatisticsWithGranularity`

GetPlatformStatisticsWithGranularity retrieves min/mean/max statistics with specified granularity (admin only)

### `Service.GetPlatformDailyTrends`

GetPlatformDailyTrends retrieves daily trend data for platform-wide charts (admin only)

### `Service.GetPlatformTrendsWithGranularity`

GetPlatformTrendsWithGranularity retrieves trend data with specified granularity (admin only)

### `Service.GetLeaderboard`

GetLeaderboard retrieves the user leaderboard with pagination (admin only)

- `if len(entries) > 0 {`: Get daily usage for each user to populate mini charts
- `} else {`: Continue without daily usage data - graceful degradation

### `Service.GetPlatformStats`

GetPlatformStats retrieves aggregated platform statistics for stats cards (admin only)

### `Service.GetUserEnhancedDetails`

GetUserEnhancedDetails retrieves enhanced user details for the user modal (admin only)

### `Service.buildUsageResponse`

buildUsageResponse constructs a usage response from summaries

- `response.TotalUsage.CacheSavingsUSD = applyCacheSavings(response.ByModel)`: Cache savings are model-priced: attribute per model row and roll up to the total. Provider rows carry no model id, so their per-row saving stays zero.

### `applyCacheSavings`

applyCacheSavings sets CacheSavingsUSD on each model-grained summary (rows with a non-empty Model) using the model's configured cache-read rate, and returns the total saving across them. Rows without a Model (provider-grained / totals) are left at zero — their saving is surfaced separately on TotalUsage.

### `PlatformUsageResponse`

PlatformUsageResponse represents admin platform-wide usage

### `AllUsersUsageResponse`

AllUsersUsageResponse represents paginated usage for all users (admin)

## analytics_cache.go

### `Service.knownPrices`

The current and past prices of the models. The current one comes first.

### `CacheGroup.price`

The price that explains the recorded cost best, or none within the tolerance. The tolerance covers rounding of settled charges. The current price comes first and wins a tie, which happens only when a group used no cache.

## analytics_forecast.go

### `forecast`

Reads 42 days: the oldest of the 28 days shown needs the 14 before it. Today is left out of the averages because it is not over.
