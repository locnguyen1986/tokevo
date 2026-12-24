# tokevo-services/services/core/internal/domain/limits/usagelimits: tests

## alerts_test.go

### `TestCrossedThresholds`

- `{"the furthest dimension decides", usd(30, 7), usd(40, 9), []int{80}, DimensionRequests},`: Requests are furthest along (9/10 = 90%) though USD is at 20%.

## estimate_bench_test.go

### `estimateFixtureBody`

estimateFixtureBody builds a realistic Chat Completions request body of roughly size bytes: JSON-escaped prose and code with HTML-significant characters, multi-byte UTF-8 and U+2028, as a client would send it.

### `BenchmarkEstimateJSONStringTokensBody`

BenchmarkEstimateJSONStringTokensBody measures the estimate exactly as the passthrough call site invokes it on a captured request body.

## estimate_equivalence_test.go

### `legacyEstimateJSONTokens`

legacyEstimateJSONTokens is the original string → json.Marshal → []rune estimate, kept verbatim as the oracle for the single-pass counter.

### `checkEstimate`

checkEstimate compares every new entry point with the oracle on s. The character count is compared as well as the rounded token figure, so a divergence cannot hide inside the divide-by-four.

### `TestEstimateJSONStringTokensMatchesMarshal`

- `for a := 0; a < 256; a++ {`: Every byte alone, and every byte pair: covers each ASCII escape class, HTML escaping, DEL, lone continuation/lead bytes and every 2-byte sequence, valid or not.
- `for r := rune(0); r <= utf8.MaxRune; r += 97 {`: Every code point boundary class, including surrogates and the replacement character, as encoded runes.

## hierarchy_test.go

### `TestIsComparableAncestorFilters`

- `broadChild := policy(10, ScopeOrganization)`: Child with nil filter is broader than a value-filtered ancestor: not comparable.

### `TestValidateAgainstAncestorsSameWindow`

- `p.LimitTotalTokens = i64Ptr(1_000_000)`: parent has no token limit -> never clamped

### `TestValidateAgainstAncestorsRateNormalized`

- `parent := policy(1, ScopePlatform, func(p *Policy) {`: Parent: $48 per 24h => $2/h. Child: $3 per 1h => exceeds by rate.
- `child.LimitUSD = usdPtr("2")`: $2 per 1h matches the parent rate exactly: allowed.

### `TestValidateAgainstAncestorsReportsEveryOffendingLevel`

- `violations := ValidateAgainstAncestors(child, []Policy{platform, org})`: Org ($100) allows the child but platform ($50) does not — under min-wins the child's $80 would be dead config, so it is rejected.

### `TestResolveEffectiveFilterGroups`

- `if anthropicGroup.Dimensions[0].SourcePolicyID != 2 {`: The anthropic group is constrained by both its own policy and the broader unfiltered platform policy; min is the anthropic one.
- `if openGroup.Dimensions[0].SourcePolicyID != 1 {`: The unfiltered group must not be constrained by the narrower policy.

## model_test.go

### `TestSubjectUserIDParsesOnlyUserSubjects`

- `key := SubjectKey(Policy{ScopeKind: ScopeOrganization, Allocation: AllocationPerUser}, Subject{UserID: 1943...`: Round-trips what admission writes for a per-member budget.

## modelsets_test.go

### `TestModelFilterCoverage`

- `org, team := uint(1), uint(2)`: Clamping follows coverage: an Opus team budget above an Anthropic org budget of the same period is refused; above a GPT-only one it is not.

## periods_test.go

### `TestPeriodBoundsInZone`

- `{"week across DST in New York", Policy{WindowKind: WindowCalendarWeek, TimeZone: "America/New_York"}, "2026...`: 2026-11-01 is the US fall-back day: the week containing it is 169 h long.

### `TestRollingSummaryReleasesTheOldestLocalDay`

- `bucket(14, "500", "0", "active"),`: outside the range on the 21st
- `bucket(15, "140", "0", "active"),`: the oldest counted day
- `bucket(18, "100", "0", "reset"),`: reset by an administrator
- `next := SummarizeRolling(policy, buckets, time.Date(2026, 9, 22, 0, 1, 0, 0, loc))`: One local minute past midnight the 15th leaves the range.

### `TestPeriodBoundsHoldNowAcrossMidnightClockChanges`

Every instant falls inside the window it opens, including the days whose midnight a clock change skips (Santiago, Havana) or repeats.

## tags_test.go

### `TestParseRequestTags`

- `many := make([]string, 0, 20)`: The label path stops at 16 tags; the budget path must not, or a key that sorts late would vanish and the request would escape its allowance.

### `TestAgentBudgetHierarchy`

The agent's broader budgets clamp its narrower ones; organization budgets clamp all of them, whatever their allocation, because an agent is one principal.

- `if IsComparableAncestor(policy(0, ScopeUser, limit("999")), agentCap) {`: A team or member budget never sees an agent's budgets as ancestors.

### `TestHeaviestTagPeriods`

Equal spend: the request count breaks the tie, heaviest first.

### `TestResolveEffectiveSeparatesTaggedAgentBudgets`

The scope preview keeps tag-limited agent budgets in their own groups: a tier:guest pool never reads as a limit on all of the agent's traffic.

- `want = "5"`: the guest group is bound by its own pool, under the cap

## validation_test.go

### `TestValidatePolicyRejectsLimitUSDAtColumnCeiling`

- `for _, raw := range []string{"1000000", "2501000", "999999.9999995"} {`: limit_usd is numeric(12,6): six integer digits, so 10^6 overflows the column. The pre-write check must catch it with a clean message instead of letting the raw SQLSTATE 22003 error surface.
