# tokevo-web/src/components/profile

## agent-assignment-dialog.tsx

### `AgentAssignmentDialog`

The owner-only agent classification edit (PUT /auth/api-keys/{id}/agent). It changes nothing but the assignment: payer, class, team, disabled and revoked state stay as they are, and the server says so too. The revision the key was read at travels as expected_revision, so an edit made in another tab is reported as stale instead of being overwritten.

## agent-labels.ts

Display helpers for the manual agent classification of API keys. The catalog mirrors contract/agentattr on the backend; these are product choices, not detected clients.

### `agentAssignmentLabel`

The display name of a key's assignment, or Unassigned.

### `agentClassificationSupported`

Whether the deployment reports agent classification at all. An auth service that predates the field omits agent_revision entirely; treating that as "revision 0" would let a client overwrite an assignment it never saw once the server is upgraded, so the editor is hidden instead.

### `agentAssignmentEditable`

Whether the owner may (re)classify this key: live, bound, inference class.

## allowed-ips-dialog.tsx

### `AllowedIpsDialog`

Used for personal keys and for agent keys. It shows the address Tokevo sees for the reader, because behind an undeclared proxy that address is the proxy's, and a list would then refuse everyone or nobody.

## api-key-binding.ts

The A2b org-binding affordance on an API key, as pure functions.

A2b (contract PB-1…PB-12) makes the billing organization a property of every inference-capable principal. A key with no binding is FREE-MODELS-ONLY and excluded from billing enrolment, and every other property of it is frozen until it is bound. None of that is visible on the key list today, which is the gap A2b recorded and this closes.

THE THREE STATES ARE NOT TWO. `pending_org` and `legacy_unbound` both mean "no payer" and mean opposite things — "not yet" versus "never, by grandfather" — so collapsing them into one "unbound" flag would tell a user whose personal org is mid-provisioning to go and bind a key that the system is about to bind itself.

### `BindingPresentation.state`

A stable id, so a test names the state rather than matching prose.

### `BindingPresentation.label`

The badge text, or null when the key needs no badge at all.

### `BindingPresentation.explanation`

What this means for the key's owner.

### `BindingPresentation.canBind`

Whether to offer the bind action.

### `bindingPresentation`

bindingPresentation reads a key's binding state.

`binding_state` is ABSENT on a deployment whose auth service predates A2b, and absence is reported as `unknown` rather than assumed to be either extreme. Assuming "bound" would hide a real problem; assuming "unbound" would put a migrate button on every key in a deployment that has no such endpoint.

- `canBind: false,`: NO BIND BUTTON. The platform is already binding this key; offering the action would invite the user to race it, and the loser gets a 409.
- `return {`: A state this build has not learned. It is reported as unknown rather than defaulted, because defaulting to "bound" would hide a key that cannot serve traffic.

### `bindingDeadlineNote`

bindingDeadlineNote renders the migration deadline, when one is announced.

Absent means no deadline has been set — which is NOT the same as "no deadline exists", and the copy says so rather than implying the key is safe forever.

### `explainBindingFailure`

explainBindingFailure turns A2b's refusal codes into something a user can act on.

Each of these is a 4xx the backend deliberately gave a STABLE CODE so a UI could react to it specifically. Rendering the raw message instead would show "binding is immutable" — true, and useless to somebody who does not know that a key binds exactly once.

## api-keys-tab.tsx

### `ScopedApiKeys`

- `const [agentKeyId, setAgentKeyId] = useState<string | null>(null);`: The key whose agent assignment is being edited. The Agents page links here with #agent-\<key id>; the hash is consumed once the list is loaded.
- `const teamOrgs = teamNameOrganizations(keys, activeOrganizationId).join(",");`: Team names are resolved per payer organization: a key keeps its original payer when the browser switches workspaces, so the active organization's roster alone would leave every other key's team unnamed. An organization the user has since left answers 403 and is simply skipped — that key then shows its team id rather than a guessed name.
- `if (attribution.mode === "derived") {`: A key minted before the team question existed carries no stored team, yet auth attributes its requests to the owner's team from live membership (attributed_team_id). Saying "no team attribution" for such a key was false: its spend does land on a team on People — it just follows the owner around instead of being fixed.
- `return key.kind !== "management" ? (`: A key with no team is the silent default, and nothing on this page used to say so — which is why an organization can run for months with every team reading $0.00 on People and nobody able to tell why. The choice cannot be changed on an existing key (the schema makes default_team_id immutable: revoke and reissue), so the honest thing to say is what a new key would do differently.

## api-setup.tsx

### `ApiSetup`

- `const body = JSON.stringify({`: Examples always use placeholders; one-time secrets never enter reusable snippets.

## create-key-dialog.tsx

### `CreateKeyDialog`

- `const [teamChoice, setTeamChoice] = useState<TeamChoice>(null);`: null until the user answers (or the answer is obvious); see TeamChoice.
- `useEffect(() => {`: Teams follow the PAYER, not the browser's active organization: the key is billed to the payer, so its team has to be one of the payer's. Reloading on every payer change is what lets the form be a cascade — pick the organization, then pick from that organization's teams — instead of hiding the selector and asking the user to go and switch first.

  A stale response cannot win: each load owns a flag its cleanup clears, so a lookup still in flight when the payer changes (or a Retry starts) is discarded rather than overwriting the newer list. teamAttempt lets the user retry a failed lookup in place instead of closing the form.
- `const decision = decideTeam(teams, teamChoice, teamError);`: One team is not a question worth asking, so it is not asked: the single team is taken as the default. Two or more is a real choice the user has to make — the select starts on a placeholder and submit waits for an answer, with "no team attribution" one of the answers — because an unattributed key is a reporting gap, and a wrong team is a permanent mis-attribution on a value that cannot be edited afterwards. decideTeam holds the rule.
- `{Object.entries(`: Grouped by the top of each team's path, so

  ```text
  two teams named "Infra" under different departments read
  apart; a top-level team is its own group.
  ```

## team-attribution.ts

### `TeamChoice`

A key's team is fixed at creation, so the creation form is the only place the question can be answered. This module holds the two decisions the forms share so the dialog and the CLI approval page cannot drift apart on them.

TeamChoice: `null` means the user has not answered yet; `0` is an explicit "no team attribution"; a positive id is a chosen team. Keeping "not asked yet" distinct from "declined" is what stops a several-team user from minting an unattributed key by never touching a select that silently defaulted.

### `TeamDecision`

- `| { kind: "loading"; teamId: null }`: Teams are still loading; the form must not mint yet, or a one-team user who clicks fast ends up with the unattributed key the auto-select was about to prevent.
- `| { kind: "unavailable"; teamId: 0 }`: The team lookup failed. A key without a team still works, so the form may proceed — unattributed, and saying so.
- `| { kind: "none"; teamId: 0 }`: The user is on no team in the payer organization.
- `| { kind: "single"; teamId: number }`: Exactly one team: taken as the answer without a prompt.
- `| { kind: "undecided"; teamId: null }`: Several teams and no answer yet: submit stays blocked.
- `| { kind: "declined"; teamId: 0 }`: The user explicitly declined attribution — with several teams, or with the one team the form pre-selected.
- `| { kind: "chosen"; teamId: number };`: Several teams and one was chosen.

### `decideTeam`

- `if (choice === 0) return { kind: "declined", teamId: 0 };`: The one team is pre-selected, but "no team attribution" is still on offer; an explicit decline must stick, since the key cannot be re-teamed.

### `teamDecisionBlocks`

True when the form must not submit yet. Everything else is a valid answer, including "no team attribution".

### `TeamAttribution`

What an existing key attributes to, as the list should describe it.

`attributed_team_id` is computed by auth on every read: the stored default_team_id when one was chosen, else the team derived from the owner's live membership for a key that predates the team question (see attributedTeamSQL). The two shapes mean different things to the owner — a fixed team refuses the key when membership lapses; a derived team simply moves — so the list names which one it is. An auth service that predates the field reports neither, and a key with a stored team but no attributed one is still read as fixed.

### `teamNameOrganizations`

The organizations whose team names the list needs, so every key's team can be named — not only the ones paid by the browser's active organization.
