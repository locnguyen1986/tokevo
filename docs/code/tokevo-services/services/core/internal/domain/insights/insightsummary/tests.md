# tokevo-services/services/core/internal/domain/insights/insightsummary: tests

## ownership_fixture_test.go

### `ownershipState`

Two services share this persistence seam, not a service-local ownership lock. Database time is represented by an explicitly advanced clock, never sleeps.

## service_test.go

### `fakeStore.PutDayDigest`

- `cp.GeneratedAt = cp.GeneratedAt.Truncate(time.Microsecond)`: The database keeps microseconds; so does the fake.

### `fakeGen.noModel`

noModel lists organizations the generator has no model for.

### `fakeGen.requireOrgModel`

requireOrgModel is what RequiresOrganizationModel answers.

### `fakeGen.answerFor`

answerFor, when set, picks the answer from the prompt; the digest tests use it to answer day and period calls differently.

### `fakeGen.mu`

Day and period calls run concurrently; these are counted under mu.

### `TestSummarizeSessionBuildsPromptGroupsToolsAndConsumesCaptures`

- `for _, want := range []string{"[1] 22:01", "double count", "tools used after this prompt: Read", "[2] 22:20...`: The prompt carries the asks, the tools used and the outcome in words, and bounds a long prompt.
- `for _, banned := range []string{"×", "API calls", "API errors", "active minutes", "3 prompts", "1 commits"} {`: Activity counters never reach the model: it echoes numbers it is given.
- `if strings.Join(got.Themes, "|") != "insights aggregate|go tests" {`: Themes are lowercased and deduplicated in the model's order.
- `if len(got.Requests) != 3 || got.PromptsCovered != 3 {`: One line per prompt, in time order, tools attached, bogus index ignored, the skipped prompt given a generic line.
- `if len(store.consumed) != 3 || store.consumed[0] != 1 || store.consumed[2] != 3 {`: The captures that fed the summary are consumed in the same write.
- `for _, r := range got.Requests {`: Nothing stored quotes the prompt.

### `TestSummarizeSessionWithoutAModelForTheOrganizationKeepsCaptures`

- `gen.requireOrgModel = true`: The sweep treats it as "not yet", not as a failure, and hands the generator's answer about deployment defaults to the store as the filter.
- `store.sessions = []SessionForDigest{{SessionSummary: SessionSummary{SessionID: "a", Summary: "earlier", Gen...`: A digest that would need the model reports the same condition.

### `digestGen`

digestGen answers day and period calls differently and counts each kind. Day calls see only the sessions of one day, so the answer names the day found in the prompt.

### `digestSessions`

- `{SessionSummary: SessionSummary{SessionID: "d", UserID: 3}, UserName: "Long", TeamName: "Field Tools", Star...`: Started before the window, ran into it: counted on the first day.
- `{SessionSummary: SessionSummary{SessionID: "e", UserID: 2}, UserName: "Ash", TeamName: "Basalt", StartedAt:...`: A day with sessions and no summary at all.

### `TestDigestBuildsDayTextsThenThePeriodAndCachesBoth`

- `svc.now = func() time.Time { return day.Add(14*time.Hour + 123456789*time.Nanosecond) }`: Nanoseconds on the clock: the cache must survive the database dropping them.
- `if !d.Period.StartDate.Equal(day.Add(-6*24*time.Hour)) || !d.Period.EndDate.Equal(day.Add(24*time.Hour)) {`: Window on day edges; totals over every session in it.
- `if gen.dayCalls != 2 || gen.periodCalls != 1 || len(store.putDays) != 2 {`: Two day calls (the two days with summaries) and one period call.
- `dates := []string{}`: Days newest first; the early session lands on the window's first day.
- `if len(today.TopPeople) != 2 || today.TopPeople[0].Name != "Ash" || today.TopPeople[0].Team != "Basalt" || ...`: Most active first (by active time), teams by session count then name.
- `if d.ByDay[1].Status != DayFinal || d.ByDay[1].Headline == "" {`: Yesterday has ended and settled: final.
- `if d.ByDay[2].Status != DayUnsummarised || d.ByDay[2].Headline != "" || d.ByDay[2].Commits != 1 || d.ByDay[...`: A day with sessions but no summary carries counters and no text.
- `if !strings.Contains(gen.periodUser, "## 2026-09-16 Wed") || strings.Index(gen.periodUser, "2026-09-16 Wed"...`: The period is written from the day texts, oldest day first.
- `if h := d.Highlights[0]; strings.Join(h.Days, ",") != "2026-09-17,2026-09-16" || strings.Join(h.Who, ",") !...`: Highlights keep known days only, newest first, and de-duplicate names.
- `store.digest = store.putD`: Read again, past DigestMinAge: both layers come from the cache.
- `store.sessions = append(store.sessions, SessionForDigest{SessionSummary: SessionSummary{SessionID: "f", Use...`: A session joining today without a summary changes counters only.
- `store.sessions[5].Summary, store.sessions[5].GeneratedAt = "Design sync.", day.Add(15*time.Hour)`: A newly summarised session today rewrites today (past DayMinAge) and then the period, because the day text it read changed.

### `TestDigestNeverRewritesAFinishedDay`

- `req.Regenerate = true`: Regenerate rewrites today and the period, never a finished day.
- `store.sessions[2].GeneratedAt = day.Add(13 * time.Hour)`: A finished day's summary re-folded later changes nothing.
- `store.sessions[4].StartedAt = day.Add(-20 * time.Hour)`: A session of that day newly summarised does rewrite it, once.

### `TestDigestServesCachedTextWhenGenerationFails`

- `gen.err = errors.New("provider-apikey-get-error")`: Nothing cached and the model is down: the digest still answers, with every counter, an Error, and the days marked failed.
- `gen.err = nil`: Written once, then the model fails again on a regenerate: the earlier text stays on the page, marked stale, with no Error.
- `gen.noModel = map[uint]bool{1: true}`: No model for the organization is still the handler's 503.

### `TestDigestFollowsTheReadersCalendar`

- `store.sessions = []SessionForDigest{{SessionSummary: SessionSummary{SessionID: "a", UserID: 1, Summary: "Ni...`: 20:00Z on the 17th is 03:00 on the 18th at UTC+7.
- `if !d.Period.StartDate.Equal(time.Date(2026, 9, 11, 17, 0, 0, 0, time.UTC)) || !d.Period.EndDate.Equal(time...`: Local day edges: 17:00Z the day before.
- `req.TZOffsetMinutes = 100000`: An absurd offset is clamped rather than trusted.

### `TestDigestBoundsDayGenerationsPerRead`

- `if d.ByDay[0].Headline == "" || d.ByDay[MaxDayGenerations-1].Headline == "" || d.ByDay[MaxDayGenerations].S...`: The newest days are written first; the oldest wait as pending.
- `store.digest = store.putD`: The next read fills the rest.

### `TestDigestValidatesScopeAndWindow`

- `if _, err := svc.Digest(context.Background(), DigestRequest{OrganizationID: 1, ScopeKind: ScopeOrg, Start: ...`: A future end clamps to now first; a window wider than retention is refused.
- `if _, err := svc.Digest(context.Background(), DigestRequest{OrganizationID: 1, ScopeKind: ScopeOrg, Start: ...`: The bound applies to the day-edged window that is actually used: a full 92-day request from mid-day expands by under a day and is answered; one that expands past the slack is refused.

### `TestSessionSummaryTellsPendingFromNoPrompts`

A missing summary says whether one is coming: prompts captured or staged keep it pending; none at all means nothing will ever be written.

### `TestSummarizePendingAdoptsRequestPromptsFirst`

Every sweep adopts staged request prompts before it claims sessions, so a request-derived session becomes claimable in the same sweep.
