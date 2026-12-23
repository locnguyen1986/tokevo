# tokevo-services/services/core/internal/domain/limits/usagelimits

## adjustments.go

Window adjustments: a budget administrator helping one member (or a shared budget) through a busy period, without editing the budget for everyone.

- extend adds USD to the window that is open now. Admission, the remaining headroom and threshold alerts compare against limit_usd + extra for that window only; the next window starts from the plain limit.
- reset ends the window now, so the next request opens a fresh one.

Every adjustment is logged with its author. A budget caps spend; neither action moves money or touches the ledger.

### `MaxAdjustmentNoteRunes`

MaxAdjustmentNoteRunes bounds the free-text reason (varchar(500)).

### `WindowAdjustment`

WindowAdjustment is one logged extend or reset.

### `WindowAdjustment.ActorName`

ActorName is read-only: the author's display name, joined on read.

### `ErrWindowNotOpen`

Errors an extend can meet that the caller caused; handlers answer 409/400.

### `WithWindowExtra`

WithWindowExtra is the policy as one window enforces it: limit_usd raised by the window's administrator extension. Rolling budgets are never extended, so they come back unchanged, as does a policy without a USD limit.

### `CanExtend`

CanExtend reports whether a policy's windows accept an extension.

### `ValidateExtension`

ValidateExtension checks an extension amount against the policy, given what the window already carries.

### `Service.ExtendWindow`

ExtendWindow adds amount to the open window id, logged under actor.

### `Service.ResetWindowBy`

ResetWindowBy is ResetWindow with the reset logged under actor.

### `MaxAdjustmentsListed`

MaxAdjustmentsListed bounds one adjustment log read.

## alerts.go

### `DefaultAlertThresholds`

DefaultAlertThresholds are the percentages a new budget alerts at unless its writer chose others. An empty list means no alerts.

### `MaxAlertThresholds`

MaxAlertThresholds bounds a budget's alert list.

### `EventKindThreshold`

EventKindThreshold is the one budget event kind today: usage crossed one of the budget's alert thresholds.

### `Event`

Event is a budget_events row. At most one exists per budget, subject, period and threshold, so a crossing is announced once however many requests settle past it.

### `Crossing`

Crossing is one threshold a settlement carried usage across.

### `CrossedThresholds`

CrossedThresholds reports the alert thresholds settled usage moved across, from before to after. A budget with several limits is as far along as its furthest dimension, so a threshold is crossed once — when the furthest dimension reaches it — and names that dimension.

### `furthestDimension`

furthestDimension is the configured limit with the highest used/limit ratio. A zero limit with any usage counts as fully used.

### `NormalizeAlertThresholds`

NormalizeAlertThresholds sorts and de-duplicates the list.

### `Headroom`

Headroom is what the tightest blocking USD budget has left after a request's own reservation, for the X-Tokevo-Budget-\* response headers.

### `HeadroomAfter`

HeadroomAfter returns the tightest blocking USD budget among an admitted request's decisions, net of the request's own reservation; nil when no blocking budget with a USD limit matched. Track-only budgets never refuse, so their remainder is not a limit the caller can run into.

## breakdown.go

### `SpendRow`

SpendRow is settled spend a budget counted, grouped by member and model. It comes from the budget's own finalized reservations joined to the usage rows that carried them, so it is exactly what the budget counted, not a re-derivation from scope filters.

### `SpendRow.PrincipalKind`

PrincipalKind is "agent" when the member is an organization's agent.

### `MemberSpend`

MemberSpend and ModelSpend are a breakdown's two views.

### `MemberSpend.PrincipalKind`

PrincipalKind is "agent" for an organization's agent, whose Name is the agent's name; omitted for people.

### `Breakdown`

Breakdown is a budget's current-period spend by member and by model.

### `CurrentPeriodStart`

CurrentPeriodStart is where a budget's current period begins at now: the trailing range for a rolling budget, the start of the period otherwise. For a fixed window, whose start depends on each subject's first request, the repository narrows to windows still open at now.

### `Service.Breakdown`

Breakdown reports what the budget counted this period, by member and model.

### `Service.OwnSpend`

OwnSpend is the caller's own settled spend in a budget's current period — what a member sees of a shared budget (D4: totals and their own share, never other members').

## hierarchy.go

Hierarchy semantics: runtime enforcement is min-wins across every matching scope (platform, organization, team, user, agent) and is unchanged by this file. These pure functions add write-time semantics on top:

- a child policy's limits may not exceed a comparable ancestor's limits (ValidateAgainstAncestors -> ClampError, HTTP 422 at the handler);
- tightening a parent below existing descendants warns but never blocks or rewrites the descendants (ValidateDescendants -> WriteWarnings);
- ResolveEffective merges all policies that apply to a scope into the binding limit per dimension with its source scope.

### `ClampViolation.PolicyID`

PolicyID is the offending descendant policy when the violation comes from ValidateDescendants; zero for a prospective (not yet saved) child.

### `ClampViolation.WindowsDiffer`

WindowsDiffer marks comparisons made on rate (limit/window) rather than on the raw limit because the two windows have different lengths.

### `EffectiveLimitGroup.TagMatch`

TagMatch: an agent budget's required request tags; the group covers only requests carrying them.

### `AncestorChain`

AncestorChain lists the scope kinds whose policies clamp a policy of the given kind, nearest first.

- `return []ScopeKind{ScopeAgent, ScopeOrganization, ScopePlatform}`: An agent's broader budgets (fewer required tags) clamp its narrower ones before the organization's do.

### `IsComparableAncestor`

IsComparableAncestor reports whether candidate's limits bound child: candidate sits at an ancestor scope, its traffic filters cover at least the child's traffic, and its allocation caps the child's subjects.

- `if !samePeriod(child, candidate) {`: A month has no fixed number of seconds. Different period kinds — and the same calendar kind in two zones, two rolling lengths or two date ranges — remain independent runtime constraints, not a fabricated average-rate comparison.

### `filterCovers`

filterCovers reports whether an ancestor filter applies to all traffic the child filter applies to: a nil ancestor filter matches everything; a set ancestor filter only covers a child pinned to the same value. A child with a nil filter sees traffic a value-filtered ancestor never constrains, so that pair is not comparable.

### `allocationClamps`

allocationClamps: a shared ancestor pool is a hard cap for every subject beneath it, so it clamps any child. A per-user ancestor only caps per-user budgets — a shared child pool may legitimately exceed one user's share.

- `if child.ScopeKind == ScopeAgent && ancestor.ScopeKind != ScopeAgent {`: An agent is one principal: an organization's per-user allowance caps all of its traffic, so it caps every one of its budgets.

### `agentBudgetCovers`

agentBudgetCovers reports whether one of an agent's budgets bounds another of the same agent: it must see all of the child's traffic (its required tags are a subset of the child's) and be broader — fewer tags, or the same tags as a per-tag child it pools. A per-tag ancestor only bounds a per-tag child keyed on the same tag. Equal shared budgets are siblings.

### `ValidateAgainstAncestors`

ValidateAgainstAncestors returns one violation per (dimension, ancestor) pair where the child's limit exceeds a comparable ancestor's. Candidates may include non-ancestor or non-comparable policies; they are skipped. Disabled children are the caller's concern (a disabled policy may stage any value; validation re-runs when it is enabled).

### `ValidateDescendants`

ValidateDescendants reports which existing descendants now exceed parent. Used to warn (never block, never rewrite) when a parent tightens: runtime min-wins already makes the tightened parent the binding constraint, and auto-clamping would destroy the descendants' recorded intent.

### `ResolveEffective`

ResolveEffective merges enabled policies into, per distinct traffic filter group, the binding (minimum-rate) limit per dimension and where it comes from. Ties go to the most specific scope.

- `if NormalizedWindowKind(q.WindowKind) != WindowFixed {`: Only fixed windows have a length to divide by; every other kind is compared against the same kind and period only.

### `ApplyPatch`

ApplyPatch merges a sparse patch into policy. Double pointers distinguish "leave unchanged" (outer nil) from "clear" (inner nil).

### `periodKey`

periodKey groups policies that count usage over the same stretch of time.

- `}`: values not listed above need no handling here

## model.go

### `ScopeAgent`

ScopeAgent targets one of an organization's agents (service accounts): scope_id is the agent's backing principal and organization_id its organization. It is the only scope whose budgets read request tags (tags.go).

### `WindowKind`

WindowKind keeps first-request durations distinct from calendar periods, rolling ranges and date ranges (periods.go).

### `AllocationPerTag`

AllocationPerTag gives every value of the policy's TagKey its own allowance (agent budgets only).

### `Policy.RollingDays`

RollingDays is set exactly when WindowKind is rolling; StartsAt and EndsAt exactly when it is date_range. TimeZone (IANA) moves calendar and rolling bounds; UTC keeps earlier-schema policies on their original bounds.

### `Policy.ModelIDs`

ModelIDs and ModelPatterns are the catalog-validated model set (modelsets.go). When either is non-empty, Model is not consulted.

### `Policy.ExcludeOrgKey`

ExcludeOrgKey leaves requests an organization's own provider key served (bring your own key) out of this budget, so it caps only what Tokevo charges. By default a budget counts them at the organization's internal price.

### `Policy.TagMatch`

TagMatch and TagKey are agent-budget only: the budget applies when the request carries every TagMatch tag, and a per_tag budget keeps one allowance per value of "\<TagKey>:".

### `Policy.AlertThresholds`

AlertThresholds are the percentages of the furthest-along limit at which settlement raises a budget event (alerts.go); empty for none.

### `Window.ExtraCostUSD`

ExtraCostUSD is what an administrator added to this window only; see WithWindowExtra.

### `Subject.Agent`

Agent is set only from the signed service-account claim: the request came on an agent's key, so the agent's own budgets apply. Tags and MalformedTagKeys are the request's X-Tokevo-Tag labels, read only for such a request (RequestTags); nothing but an agent budget consults them.

### `Match.OrgKey`

OrgKey is a request the organization's own provider key serves; budgets with ExcludeOrgKey do not see it.

### `Match.AllTraffic`

AllTraffic is for read-side explanations ("which budgets apply to me"): it ignores the model, provider, source and key filters. Admission never sets it.

### `PolicyDecision.PeriodStart`

PeriodStart and PeriodEnd bound what Used counts: the window itself, or for a rolling policy the trailing range (PeriodEnd is when the oldest bucket is next released). NextReleaseUSD is that oldest bucket's settled spend; rolling policies only.

### `CheckResult.TagRefusal`

TagRefusal is set when an agent's per_tag budget applies but the request does not name exactly one well-formed value of its key (tags.go). It is carried on the limit error so every admission path refuses it as a decision, and rendered as 400 rather than 429: the client must fix the request; waiting will not help.

### `SubjectUserID`

SubjectUserID returns the principal id of a "user:\<id>" subject key, the form SubjectKey writes for member and per-member windows. Shared and tag subjects, and malformed or zero ids, report false.

## modelsets.go

A policy's model set is a list of exact catalog public ids and a list of prefix patterns written with a trailing '\*' ("anthropic/claude-opus-\*", "openai/\*"). A request whose model is outside a non-empty set does not match the policy at all: it is neither checked nor charged there and falls through to the other policies that apply. Budgets are never allow-lists; model access is the access policies' job.

Patterns rather than the catalog's family field: family is empty for most catalog rows and inconsistent where set, while the public id's prefix names the vendor and the model line reliably, and a pattern covers a model added to the catalog after the budget was written.

### `MaxModelSetEntries`

MaxModelSetEntries bounds each list so the admission test stays trivial.

### `maxModelIDLength`

maxModelIDLength mirrors model_catalogs.public_id.

### `UnknownModelsError`

UnknownModelsError names the ids and patterns a write referenced that the catalog does not hold. Handlers answer it with 422 unknown_model.

### `IsUnknownModels`

IsUnknownModels reports whether err carries an UnknownModelsError.

### `Policy.HasModelSet`

HasModelSet reports whether the policy restricts traffic by the schema model set. When it does, the legacy free-text Model column is ignored.

### `PatternPrefix`

PatternPrefix is the literal prefix a pattern matches.

### `Policy.MatchesModel`

MatchesModel reports whether a request for model is inside the policy's model filter. It is the Go twin of the SQL predicate in the repository and exists for read-side explanations and tests; admission uses the SQL.

### `NormalizeModelSet`

NormalizeModelSet lower-cases, trims, de-duplicates and sorts both lists so equality, coverage and the stored row are independent of how a client typed them.

### `validateModelSet`

validateModelSet checks the shape of both lists. Whether each entry names something in the catalog is the repository's check, inside the write transaction.

- `if len(prefix) < 3 || len(pattern) > maxModelIDLength || !validModelChars(prefix) {`: "a\*" would match half the catalog by accident; a vendor prefix such as "openai/\*" is the broadest intended pattern.

### `modelFilterCovers`

modelFilterCovers reports whether every request the child's model filter admits is also admitted by the ancestor's, which is what makes the ancestor's limit a bound on the child's.

- `return false`: The child sees every model; a set-filtered ancestor sees some.

## periods.go

Budgets name IANA zones, and the runtime image is not guaranteed to ship a zoneinfo database; without one LoadLocation would refuse every zone but UTC and a valid "Asia/Ho_Chi_Minh" would read as a client error.

### `WindowCalendarWeek`

Period kinds added with the calendar-period budgets. The calendar kinds and the rolling buckets follow the policy's TimeZone; fixed windows and date ranges are absolute instants.

### `WindowRolling`

WindowRolling caps the trailing RollingDays days. Usage is kept as one window row per local calendar day (a bucket); a check sums the buckets inside the trailing range, so the oldest day's spend is released at local midnight rather than recomputed from raw usage.

### `WindowDateRange`

WindowDateRange is one window over [StartsAt, EndsAt). The policy matches no request outside that range and never renews.

### `MaxRollingDays`

MaxRollingDays bounds the trailing range, and with it the number of bucket rows one check sums.

### `DefaultTimeZone`

DefaultTimeZone keeps every earlier-schema calendar policy on its UTC bounds.

### `IsCalendarKind`

IsCalendarKind reports the kinds whose bounds are calendar boundaries in the policy's zone. A calendar period has no fixed length, so it is compared against a parent only when both use the same kind in the same zone.

- `}`: values not listed above need no handling here

### `IsZoned`

IsZoned reports whether the policy's TimeZone moves its bounds.

### `Policy.Location`

Location is the policy's zone. An empty or unknown name is UTC: writes validate the zone, so an unknown one can only be a row written by hand, and UTC is the earlier-schema behaviour.

### `PeriodBounds`

PeriodBounds returns the bounds of the window a request at now opens. For a rolling policy that is the local day's bucket, not the trailing range; see RollingRangeStart. Existing windows retain their bounds when a policy changes; the new period takes effect when the next window opens.

- `}`: values not listed above need no handling here
- `offset := (int(local.Weekday()) + 6) % 7`: Weeks start on Monday (ISO 8601).

### `RollingRangeStart`

RollingRangeStart is the start of the oldest bucket a rolling check at now counts: local midnight RollingDays-1 days before today, so "7 days" means today plus the six days before it.

### `Policy.ActiveAt`

ActiveAt reports whether a date-range policy covers now. Every other kind is always active; its windows renew.

### `localDay`

localDay is the start of the day offset days from now's day in loc. Each day is resolved on its own, so a 23 h or 25 h day is still exactly one bucket.

### `dayStart`

dayStart is the first instant of a calendar day in loc. Where clocks go forward at midnight that day has no 00:00 and time.Date answers an hour of the day before; the day then starts at the change itself.

### `samePeriod`

samePeriod reports whether two policies of the same kind count usage over the same stretch of time, which is what makes one a comparable ancestor of the other.

- `}`: values not listed above need no handling here

### `RollingSummary`

RollingSummary is a rolling policy's state at one instant.

### `RollingSummary.PeriodStart`

PeriodStart is the oldest counted bucket's start; PeriodEnd is the next local midnight, when that bucket leaves the range.

### `RollingSummary.NextReleaseUSD`

NextReleaseUSD is the settled spend PeriodEnd releases.

### `SummarizeRolling`

SummarizeRolling sums the buckets inside the trailing range at now. Buckets outside it are ignored, so callers may pass a wider set.

## repository.go

### `Repository.SetBudgetTimeZone`

SetBudgetTimeZone stores the organization's default zone for new budgets.

### `Repository.ResetWindow`

ResetWindow ends the window now; a non-nil adjustment is logged in the same transaction.

### `Repository.ExtendWindow`

ExtendWindow adds adjustment.AmountUSD to an open window's extra allowance and logs the adjustment in the same transaction.

### `Repository.ListWindowAdjustments`

ListWindowAdjustments is the policy's newest-first adjustment log.

### `Repository.PoliciesForHierarchy`

PoliciesForHierarchy returns the enabled policies at the scope's ancestor levels (platform, plus the resolved organization for team/user scopes), and at the scope itself when includeSelf is set.

### `Repository.DescendantPolicies`

DescendantPolicies returns enabled policies at scopes contained in parent's scope (org parent: its teams' and members' policies; platform parent: every non-platform policy).

### `Repository.SpendRows`

SpendRows is the settled spend the policy counted from since to now, grouped by member and model; only userID's when it is set.

## service.go

### `Service.CreatePolicy`

CreatePolicy / UpdatePolicy delegate hierarchy clamping to the repository, which validates the exact snapshot it persists inside one transaction (UpdatePolicy locks the row, so concurrent patches serialize). The service adds the warn-only children check after the write.

### `maxChildrenWarnings`

maxChildrenWarnings caps the advisory children_exceeding list in write responses; the descendant scan itself is bounded in the repository.

### `Service.childrenWarnings`

childrenWarnings lists existing descendants the written policy now caps. Warn-only by design: runtime min-wins already enforces the parent, so a descendant that slipped past clamping (created while this ancestor was disabled, or before the ancestor tightened) is never an enforcement hole — it is just dead headroom this warning makes visible.

### `Service.PreviewEffectiveLimits`

PreviewEffectiveLimits omits the policy being edited from the read-only explanation. It never changes write-time clamping or request admission.

### `EstimateJSONStringTokens`

EstimateJSONStringTokens estimates the tokens of s sent as a JSON string, at four characters per token, rounded up. It counts the characters json.Marshal would produce for s (the quotes, its escapes and its U+FFFD replacements) without building the encoded string. A request body is estimated in one pass with no copy of it.

- `chars := jsonStringChars(s)`: The encoded form starts and ends with a quote, so it is never empty and strings.TrimSpace leaves it whole.

### `jsonEscapedWidth`

jsonEscapedWidth is how many characters json.Marshal (HTML escaping on) writes for each ASCII byte: 1 when copied, 2 for \", \\, \b, \f, \n, \r, \t, and 6 for a \u00XX escape (other control bytes and \<, >, &).

### `jsonStringChars`

jsonStringChars counts the runes of json.Marshal(string(s)). It walks s the way encoding/json's appendString does: an invalid byte becomes the six-character \ufffd, U+2028 and U+2029 become six-character escapes, and every other multi-byte rune is copied, counting once.

## tags.go

Agent budgets by tag.

Request tags (X-Tokevo-Tag) are caller-declared labels. They become a quota input in exactly one place: a budget on one of the organization's agents. An agent's key lives on its owner's server, which knows its own end users ("user:u_123", "tier:guest"); a budget there can give each of them an allowance. Every other budget the request matches — the agent's shared caps, the organization's, the platform's — still applies, so a wrong or forged tag only moves spend inside what the agent may already spend. It never raises it.

Three rules keep that true:

- Tags are read only for a request on an agent key (Subject.Agent, from the signed service-account claim) and only by that agent's budgets.
- A per_tag budget that applies requires exactly one well-formed value of its key. None, two, or a malformed one is refused (400), never admitted unbounded: a request that dodged its per-user allowance by dropping or mangling its tag would otherwise fall through to the shared pools.
- Only the request's own tags count; data capture default tags never reach admission.

### `TagSubjectPrefix`

TagSubjectPrefix starts a per_tag window's subject key: "tag:user:u_123".

### `MaxTagMatch`

MaxTagMatch bounds the tags one budget may require.

### `tagShape`

tagShape is usagemeta's request-tag shape; tagKeyShape is the part before the first ':' of such a tag.

### `TagRefusal`

TagRefusal says why an applicable per_tag budget could not place a request.

### `TagValue`

TagValue returns the one "\<key>:\<value>" tag the subject carries for a per_tag policy, or the refusal reason when there is not exactly one.

### `CheckTagValues`

CheckTagValues returns the first per_tag policy among the matched ones that cannot place the subject, or nil.

### `ParseRequestTags`

ParseRequestTags reads raw X-Tokevo-Tag values for an agent budget. Unlike the label path it keeps every well-formed tag (no 16-tag cap: a budget key must not be dropped for sorting late) and reports the key of every value it could not accept, so a mangled "user:" tag refuses instead of vanishing.

### `NormalizeTagMatch`

NormalizeTagMatch lower-cases, trims, de-duplicates and sorts a budget's required tags; validation rejects what is left malformed.

### `NormalizeTagKey`

NormalizeTagKey trims and lower-cases a budget's tag key, accepting a trailing ':' ("user:" means the key "user").

### `validateTagFields`

validateTagFields keeps tags a label everywhere except an agent budget.

### `tagSubset`

tagSubset reports whether every tag in sub is in super.

## validation.go

### `ErrPolicyNotFound`

ErrPolicyNotFound is returned by write paths when the target policy does not exist, so handlers can shape it as 404.

### `ValidationError`

ValidationError marks client-input policy errors so handlers can return 400 with the message, while unexpected persistence errors stay opaque.

### `MaxLimitUSDExclusive`

MaxLimitUSDExclusive mirrors the numeric(12,6) limit_usd column: six integer digits, so any value >= 10^6 overflows at INSERT time.

### `limitUSDScale`

limitUSDScale is the fractional-digit capacity of numeric(12,6); more digits than this also raises SQLSTATE 22003 at INSERT time.

### `MaxWindowSeconds`

MaxWindowSeconds caps policy windows at one year — far beyond any real metering window, comfortably below the integer column ceiling.

### `MaxPolicyNameLength`

MaxPolicyNameLength mirrors usage_limit_policies.name.

### `ValidatePolicy`

ValidatePolicy checks the exact policy snapshot about to be persisted. Every rejection is a \*ValidationError.

- `if policy.Allocation != AllocationShared && policy.Allocation != AllocationPerUser && policy.Allocation != ...`: A team budget is one shared pool by default. per_user gives every member whose key is attributed to the team their own allowance of the same size ("each member of Field Tools may spend $50 a week"), keyed on the request's user exactly like an organization per_user budget. A team service-account key has no human user: its requests carry user 0, so all of the team's service-account traffic shares the one `user:0` allowance (the workspace labels it "Service-account allocation"), as it already does under an organization per_user budget.
- `if policy.LimitUSD.Exponent() < -limitUSDScale {`: Exponent() reflects how the decimal was constructed, not its canonical form — "0.000000" carries exponent -6 and 0 carries 0; both fit. The strict `<` only rejects values declaring more fractional digits than the column stores (e.g. 0.0000001).

### `validatePeriod`

validatePeriod checks the kind and the fields that belong to it. Each extra field is required by exactly one kind and refused on every other, so a row can never carry a stale rolling_days or range that a later kind change would silently resurrect.

### `ValidateTimeZone`

ValidateTimeZone accepts an IANA zone name. "Local" is refused: it means the server's zone, which is not something a customer chose.

## workspace.go

### `BudgetTarget`

BudgetTarget exposes only the identity needed to select a spending target. Budget administrators do not gain directory contact data or role management.

### `BudgetWorkspace.BudgetTimeZone`

BudgetTimeZone is the organization's default for new budgets.

### `BudgetWorkspace.Periods`

Periods is each policy's current state per subject, with rolling buckets already summed; see PeriodStatus.

### `PeriodStatus`

PeriodStatus is what a budget has counted in its current period for one subject ("shared", or "user:\<id>" for per-member allocations). WindowID is the row an administrator resets; for a rolling policy it is the newest bucket, and resetting it resets the whole range.

### `PeriodStatus.ExtraUSD`

ExtraUSD is the administrator extension on this window; the period's USD limit is the policy's limit_usd plus ExtraUSD (WithWindowExtra).

### `SummarizePeriods`

SummarizePeriods folds a policy's active windows into one PeriodStatus per subject. Windows that do not cover now (or, for rolling, fall outside the trailing range) are ignored, so callers may pass a wider set.

### `MaxTagPeriods`

MaxTagPeriods bounds the per-value rows one per_tag budget reports: an agent may serve thousands of end users, and the workspace shows the ones spending most. Admission is unaffected; every value keeps its own window.

### `Service.SetBudgetTimeZone`

SetBudgetTimeZone changes the zone the budget form offers by default. It never moves an existing budget: each policy carries its own zone.
