# tokevo-web/src/components/agents

## agent-capture.tsx

An agent's data-capture ceiling. It is stored with the agent, signed into every request of its keys by the gateway and applied by core after the organization's capture decision, so it only ever lowers what is recorded and no client header or tag raises it. Whoever manages the agent sets it; what was already captured is shown to, and purged by, the organization's admins, the same people who browse Captured data.

### `AgentCapturePill`

"Capture off" / "Metadata only" for a lowered agent; "Follows org" otherwise, unless hidden.

### `AgentCaptureChoices`

The three ceilings as radio cards, shared by the New agent sheet and the agent's settings.

### `orgMode`

The organization's mode when the caller may read it; null when unknown.

### `AgentCaptureCard`

Agent → Settings: the agent's capture ceiling, saved under the edit revision.

### `onPurged`

The agent's captured records were purged (refresh any count of them).

### `save`

Saves without publishing the new agent: the caller hands it to onSaved when its own flow is done, because the new capture_mode re-keys this card (and would unmount the turn-off dialog in the middle of its purge).

### `submit`

- `if (value === "off") {`: Turning capture off is confirmed: an org admin may also purge what this agent already left in Captured data.

### `SINCE_EVER`

Everything the agent's keys left in Captured data, from the first record on.

### `onConfirm`

Saves capture off and answers the agent as it now stands.

### `onDone`

Runs once the whole flow (save, then the optional purge) has finished.

### `run`

- `message = "";`: One notification per action: the error already says capture is off.
- `onDone(next, purged);`: Publish the saved agent last: it re-keys the card that owns this dialog.

### `AgentCapturedData`

What data capture already holds for this agent (the last 30 days), for the organization's admins when capture is on for the organization. Records carry the agent's backing principal as their user, so Captured data filters on it.

### `agent`

- `export function AgentCapturedData({ agent, version = 0 }: { agent: ManagedAgent;`: Bumped when the records changed elsewhere (a purge).

### `LoweredAgentsPanel`

Settings → Data capture: the agents whose own setting records less than the organization does, so an admin sees at a glance which bots are kept out of Captured data. Reads the agent list (every member may).

- `const lowered = all.filter((a) => capturesLessThanOrg(agentCaptureMode(a), orgMode));`: Only agents that record less than the organization does right now: a metadata-only agent in a metadata-only organization lowers nothing.

## agent-detail.tsx

### `AgentDetailPage`

One agent: the keys that currently carry it (as far as the caller may see them) and the usage recorded under it — two facts kept apart on purpose.

- `` return <ScopedAgentDetail key={`${userId}:${orgId}:${params.agentId ?? ""}`} />; ``: Keyed by the agent too, so per-page state (the inactive-keys disclosure) starts closed on every agent rather than carrying over between them.

### `ScopedAgentDetail`

- `const [showInactive, setShowInactive] = useState(false);`: Inactive keys (expired, disabled, revoked) are fetched only when asked for: a production organization carries thousands of dead CLI keys, and the page is about the assignment that can still call.
- `const hiddenActive = group ? Math.max(0, group.linked_keys - activeShown - group.keys_omitted) : 0;`: Active keys the caller may not see by name (no org.admin): the complete count minus what is listed and what the cap left out.

## agent-dialogs.tsx

### `OneTimeSecret`

The one-time secret of a freshly minted agent key. Never stored client-side.

### `CreateAgentKeyDialog`

Mint one more key for an agent, then show its secret once.

### `submit`

- `const state = useOrganizationStore.getState();`: A write must act in the organization the dialog was opened in.

### `ConfirmDialog`

A confirmation step for disable, revoke and delete.

### `confirmText`

When set, the person must type this to confirm.

## agent-usage.ts

### `agentUsageSource`

The analytics surface the caller may read for one agent, pinned to its backing principal: the organization's admin surface, or the owning team's surface for that team's owner/admin. null when neither applies.

## agents-data.ts

The Agents page joins two authorized sources and keeps them distinct:

- USAGE, from core's analytics breakdown by agent: what was recorded at request time under each agent identity in the selected period. This is history and never moves when a key is reassigned.
- ASSIGNMENTS, from auth's sanitized projection: which keys CURRENTLY carry each agent, how many owners, and the labels. This is a snapshot.

A group with usage but no current keys is a retired agent; a group with keys but no usage in the period has No calls. Both are shown as such.

### `useAgentAssignments`

Loads the assignment projection. includeInactive asks for each group's expired, disabled and revoked keys as well (capped); the default answer carries active keys only, which is what the list and detail pages show first.

### `inactiveKeyCount`

Keys that still carry the agent but can no longer call: expired, disabled or revoked.

### `inactiveKeySummary`

"3 expired · 1 disabled · 2 revoked", omitting the zero classes; empty when none.

### `agentLabelFrom`

A label resolver for agent identities, backed by the projection.

### `AgentRow.agentId`

"none" for the Unassigned group.

### `AgentRow.linkedKeys`

Active keys carrying the agent right now.

### `AgentRow.figures`

Null while usage loads; zero figures when the period has no calls.

### `AgentRow.retired`

Usage exists but no current key carries the identity.

### `AgentRow.group`

The current key group, when one exists.

## agents-page.tsx

Agents has two views:

```text
?tab=managed (default)  the organization's own agents: service accounts
                        with their own keys, kept when their creator
                        leaves. Organization agents are created by org
                        owners/admins; a team's agents also by that
                        team's owners/admins;
?tab=personal           API usage grouped by the agent each key owner
                        assigned to a PERSONAL key (the view this page
                        used to be, unchanged).
```

?new=1 opens the New agent sheet. Everything remounts on a user or organization change, so no state crosses accounts.

### `AgentsShell`

- `const agents = useLoaded(() => agentService.list(), [org?.id], Boolean(org?.id));`: The list carries what the caller may do with agents (authority follows each agent's owner), so the button, the form and the rows all follow the server. A response for another organization (a switch raced the request) is never used under this one.

## create-agent-sheet.tsx

### `CreateAgentSheet`

New agent: details, owner and the first key, then the key's secret once. There is no runtime choice: any client may call with the key, and the one that does is observed per request. The owner choices follow the caller's authority: Organization only for org owners/admins, teams only where the caller is an owner/admin (the server refuses anything else). The form mounts per opening, so a closed sheet holds no secret.

### `CreateAgentForm`

- `const teamId = picked || (!access.canManageOrg && choices.teams.length === 1 ? String(choices.teams[0].inte...`: A caller who reaches exactly one team gets it preselected.

## managed-agent-detail.tsx

### `ManagedAgentDetailPage`

/agents/sa_… — one managed agent.

### `ScopedAgentDetail`

- `const canManage = agent?.can_manage === true;`: The server decides per agent: an organization agent is managed by org owners/admins, a team's agent also by that team's owners/admins.
- `const reach = agent ? usageReach(agent, orgUsage, canManage && agent.team_id ? [agent.team_id] : []) : null;`: Below org usage standing, whoever may manage a team's agent is that team's owner/admin, and reads its usage on the team's surface.

### `ClientsSeen`

Which clients called with this agent's keys, in the workspace's period (the same range/start/end URL params). An agent declares no runtime: this is observed per request from the X-Client-Name header or User-Agent.

## managed-agents-model.ts

Pure helpers for the managed Agents page. No React, no fetch, so each rule is unit-tested on its own.

### `isManagedAgentId`

Managed agents have sa_… ids; anything else on /agents/$id is a personal-key label.

### `agentNameError`

Client-side mirror of auth's serviceaccount.NormalizeName. Returns an error message or null.

### `agentErrorMessage`

Readable message for an agent API refusal.

### `AgentAccess`

What the caller may do with agents, as the server reports it on the list. Authority follows the agent's owner: org owners/admins reach the organization and every team; a team's owners/admins reach that team only.

### `AgentAccess.canCreate`

Create an agent somewhere.

### `AgentAccess.canManageOrg`

Create organization-owned agents and manage every agent.

### `AgentAccess.teamIds`

Below org standing: the teams whose agents the caller creates and manages.

### `ownerChoices`

The owners the New agent form may offer: the organization only to org owners/admins, teams only where the caller reaches.

### `usageReach`

Which usage surface the caller may read for one agent: the organization's (org usage administrators, every agent) or, for a team's owner/admin, that team's (its own agents only). null = no figures.

### `managedByLabel`

Who may change this agent, in words.

### `AgentFilters.owner`

- `owner: string;`: "all" | "org" | team internal id

### `AgentFilters.capture`

"all" | "lowered" | an AgentCaptureMode. Absent = all.

### `agentCaptureMode`

An agent's capture ceiling; a server without the field means inherit.

### `effectiveCapture`

What is actually recorded for an agent's requests: the lower of the organization's mode (off when the feature is off or unknown) and the agent's ceiling. Mirrors core's capture.ApplyAgentCap.

### `capturesLessThanOrg`

Whether the agent's ceiling makes it record less than the organization does.

### `lowersCapture`

Whether a new ceiling records less than the current one (the change that warrants a confirmation).

### `usageByAgent`

Usage per agent from an organization user breakdown, keyed by agent id.

### `agentsByPrincipal`

The organization's agents by backing principal: the key token_usage and every member breakdown carry for an agent's requests. Only a listing for the given organization counts, so a late answer for the previous organization never labels this one's rows.

### `ownerLabel`

"Organization" or the owning team's path, e.g. "Platform / Release".

### `ClientSeen.share`

Share of the agent's requests in the period, 0–1.

### `clientsSeen`

The clients observed on an agent's keys, most requests first, from the tools report pinned to its backing principal. An agent declares no runtime: whichever client calls with its key is what shows here. "unknown" is a request whose client sent no recognised name.

### `expiringSoon`

Keys expiring within the window, among active keys.

### `describeAgentEvent`

One sentence for an audit row.

### `currentAgent`

The agent to show after a write. The write answers with the agent as it then stands, so it is shown until a fetch is as new. On equal times the fetch wins: a key change alters the key count but not updated_at.

## managed-agents.tsx

### `ManagedAgents`

The organization's agents (service accounts). Every member sees the list; row actions follow each agent's can_manage. Figures: org usage administrators see every agent's; a team's owner/admin sees their teams' agents', read from those teams' surfaces.

- `const teamIds = useMemo(() => (seesOrgUsage ? [] : access.teamIds), [seesOrgUsage, access.teamIds]);`: Below org usage standing, a team's owner/admin reads their own teams.
- `const figures = useMemo(`: Figures only for the agents whose usage the caller may read.
- `{agents.error || (!agents.loading && !listed) ? <ErrorBanner message="Agents could not be loaded." onRetry=...`: No list after loading: the answer was for another organization.
- `const lastCall = agent.last_used_at ?? f?.lastActiveAt;`: The key's own last use is exact; the breakdown's is a rollup bucket.

### `AgentClients`

The clients seen on one agent's keys in the period, from the tools report pinned to its backing principal. Rendered only for an agent that made calls, so an idle agent costs no request.

## use-org-capture-mode.ts

### `useOrgCaptureMode`

The organization's capture mode, for the org admins who may read it (capture-settings is org.admin). null while unknown or for anyone else; the feature being off reads as "off".
