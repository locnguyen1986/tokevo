# tokevo-services/services/core/internal/handlers/inference/usagemeta: tests

## body_session_memo_test.go

### `TestBodySessionReusesARememberedSession`

A session a caller read in its own walk of the body (passthrough's single parse) is returned by BodySession without decoding again, and remembering it does not touch ClientSessionKey.

## claude_session_header_test.go

### `TestClaudeCodeSessionHeaderIsTheLastFallback`

B9: X-Claude-Code-Session-Id attributes a request whose body carries no session, and changes nothing any earlier source attributed.

- `c := testContext(t)`: The passthrough handler walked the body and found no session.
- `c.Set(ClientSessionKey, "session-from-body")`: A session the body carried wins.
- `c = testContext(t)`: Every earlier header spelling wins too (Codex's Session-Id).
- `c = testContext(t)`: Nobody parsed the body yet: the raw body's session still wins.
- `c = testContext(t)`: ...and a raw body with no session falls through to the header.

## conversation_test.go

### `TestConversationDigestFollowsTheOpeningTurn`

Agents resend the whole history: every turn of one conversation carries the same opening turn, so they share one digest, while two conversations an agent runs side by side under one key do not. A cache breakpoint that moves between turns is not text and changes nothing.

### `TestConversationAcrossDialects`

Chat sends tool output as role "tool" and Responses as typed items; neither is a person's turn. A bare Responses string is one opening turn.

### `TestCollectDerivesTheConversationSession`

A labelled client that sent no session id and no launch id gets the conversation id on its usage row; a one-shot opening turn does not.

### `TestCollectNeverDerivesOverStrongerIdentity`

The client's own session id, a launch id, or an unrecognised client each keep the derived id off the row: the launch id must keep joining launched telemetry, and an unlabelled script is usage, not a session.

### `TestConversationDigestIncludesChatSystemMessages`

Chat carries the system prompt as a leading message: two conversations with the same first ask under different system prompts are different sessions.

### `TestClipPromptDropsNUL`

A JSON "\u0000" decodes to a NUL, which PostgreSQL refuses in text: a kept prompt never carries one.

## tags_test.go

### `TestMergeTagsKeepsEarlierSetsAtTheBound`

Earlier sets have priority at the bound: a default that sorts before every request tag still cannot displace one.

## usagemeta_agent_test.go

### `TestCollectStampsAgentAttributionFromThePrincipal`

Collect stamps the agent classification the delegation token carried — and only that: no header, no key lookup, nothing derived.

- `"agent_revision": "6",`: The revision is bridged as text and parsed back.
- `plain := Collect(agentTestContext(&domain.Principal{`: An unassigned key leaves every agent field nil.
- `for name, creds := range map[string]map[string]string{`: A half-stamped triple never reaches the row: an identity without its type, or without a positive revision, collects as unassigned.
- `session := Collect(agentTestContext(&domain.Principal{`: A session principal carrying stray agent credentials is ignored.

## usagemeta_test.go

### `TestCollectReadsLaunchAndClientSessionIdentities`

- `c.Set(ClientSessionKey, "conv-from-body")`: The parsed-body key wins over a header.
- `c.Request.Header.Set(LaunchHeader, "not a label")`: Free text and over-long values are dropped, never truncated.

### `TestCollectReadsJanAgentRequestsWithNoJanSpecificParsing`

TestCollectReadsJanAgentRequestsWithNoJanSpecificParsing pins the request shape Jan Agent sends (Jan PR 1): a `Jan-Agent/<ver>` User-Agent names the client and X-Session-Id carries its session, even though passthrough already walked a Jan body that names no session (the key is set to ""). A launched run adds X-Client-Name and the launch id through JAN_CUSTOM_HEADERS.

- `d := testContext(t)`: Jan Desktop's `Jan/<ver>` is not the agent.

### `TestClientSessionBodyIsReadAtMostOnce`

- `c := testContext(t)`: Nobody parsed the body yet: the captured raw body is the fallback.
- `c = testContext(t)`: A handler already walked the body and found nothing: the raw body is NOT read again, and a header still counts.

## workload_class_test.go

### `TestNormalizeWorkloadClass`

TestNormalizeWorkloadClass pins the shape rule the column's CHECK enforces, so a value that would fail the constraint is dropped here and never fails a whole usage batch on the hot path.
