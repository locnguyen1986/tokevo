# tokevo-services/services/core/internal/domain/insights/clientsessions: tests

## fold_codex_test.go

### `TestCodexTokensFoldIntoTheirConversation`

- `{Signal: "metrics", Client: "codex-cli", SessionID: "launch:abc", OccurredAt: now, Kind: clienttelemetry.Ki...`: The session-less histogram lands in the launch session and must add nothing.

## fold_test.go

### `TestFoldGroupsBySessionAndCountsOnlyDeltas`

- `{Signal: "metrics", Client: "claude-code", Name: "claude_code.commit.count", OccurredAt: t0.Add(4 * time.Mi...`: Cumulative sums restate a running total; they must never add up.
- `{Signal: "logs", Client: "claude-code", Name: "claude_code.user_prompt", OccurredAt: t0},`: No session id: contributes nothing.
- `{Signal: "logs", Client: "codex-cli", Name: "codex.user_prompt", OccurredAt: t0.Add(time.Hour), SessionID: ...`: A second session of the same owner.

### `janRecord`

janRecord is a Jan Agent log record as its encoder writes it: the full name as event_name, body and event.name, then session.id and prompt.id.

### `parsed`

parsed runs exports through the ingest parser, as the OTLP handler does before it stores and folds the accepted rows.

### `TestJanAgentExportFoldsIntoOneSession`

TestJanAgentExportFoldsIntoOneSession: a Jan Agent export folds prompts, inference calls, errors, tool results and tool decisions from its log events and tokens, cost and active time from its delta metrics, all into the session.id it reports. A subagent's records (agent.run_id) land in the parent session, every metric point carries session.id so no launch:\<id> session appears beside it, and Jan's chat / execute_tool spans (a hand-run Jan with traces on) add nothing, because its log events already counted that work.

- `janRecord(now.Add(-30*time.Second), "jan_agent.api_request", session, false, append(child, kv("model", mode...`: The subagent: its own run id, the parent's session id.

### `TestOpenCodeSpansStillCount`

TestOpenCodeSpansStillCount is the regression guard for the span switch the Jan adapter introduced: OpenCode exports traces only, so its chat and execute_tool spans are its inference calls and tool runs.

## people_test.go

### `TestSortMemberStatsOrders`

- `cp := append([]MemberStats(nil), rows[:2]...)`: Ties on active time fall back to the name.

### `TestLocalDaysAndFillSeriesAlignToTheCallerCalendar`

- `start := time.Date(2026, 9, 15, 20, 0, 0, 0, time.UTC)`: UTC+7: 2026-09-17T20:00Z is already the 18th locally.
