# tokevo-web/src/components/agents: tests

## agent-capture.test.tsx

The agent's data-capture controls, rendered to static markup (the web app's Vitest runs in node, no DOM).

## agents-data.test.ts

### `assignments`

- `{ agent_id: "opencode", agent_type: "opencode", label: "OpenCode", linked_keys: 1, expired_keys: 0, disable...`: Configured, no calls in the period.

### `agent rows`

- `expect(byId.get("claude_code")).toMatchObject({ label: "Claude Code", linkedKeys: 2, revokedKeys: 1, hasCal...`: Current group with usage.
- `expect(byId.get("opencode")).toMatchObject({ hasCalls: false, retired: false, linkedKeys: 1 });`: Configured agent with no calls is an explicit zero, not omitted.
- `expect(byId.get("custom:fedcba9876543210")).toMatchObject({ label: "Research bot", retired: true, linkedKey...`: Retired identity keeps its usage and its historical label.
- `expect(rows[rows.length - 1]).toMatchObject({ agentId: "none", label: "Unassigned", linkedKeys: 3, expiredK...`: Unassigned is last and carries both the current unassigned keys and the historical unassigned usage.
- `expect(byId.get("claude_code")).toMatchObject({ linkedKeys: 2, expiredKeys: 4, disabledKeys: 0, revokedKeys...`: linkedKeys is the ACTIVE count; expired, disabled and revoked keys are kept apart from it.
- `expect(inactiveKeyCount(byId.get("custom:fedcba9876543210")?.group)).toBe(0);`: A retired identity has no current keys of any class.

## managed-agents-model.test.ts

### `describeAgentEvent`

- `expect(describeAgentEvent({ occurred_at: "", action: "service_account.mcp_token_created", actor_name: "Ana"...`: Tokens agents held under the earlier agent-owned scheme stay in their history.
