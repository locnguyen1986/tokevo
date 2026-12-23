# tokevo-services/services/core/internal/infra/database/repository/insights/insightsummaryrepo

## claims.go

### `Repository.ClaimSession`

ClaimSession locks one candidate only for this short transaction. Holding the session row makes simultaneous selectors skip it, including before its first ownership row exists. ON CONFLICT rechecks the lease after any concurrent renewal; the database clock, not a replica's wall clock, grants ownership.

### `Repository.PutSessionSummary`

PutSessionSummary checks ownership under the same lock order as claiming: session first, ownership second. No provider work occurs in this transaction. A final expiry check rolls EVERYTHING back if the lease elapsed while writing.

## repository.go

Package insightsummaryrepo persists Insights summaries and durable session claims (prompt-summary and scope-digest tables): prompt captures, summaries, scope digests and leases. Scoped reads agree with client_sessions organization and user ownership.

### `Repository.SessionsForDigest`

- `}`: organization scope adds no filter

### `Repository.GetDigest`

- `return d, nil`: summarised_sessions is the count AT GENERATION: the service compares it with the current count to decide whether the cache holds.

### `Repository.PutDigest`

- `` err := r.db.WithContext(ctx).Exec(`INSERT INTO insights_digests (organization_id, scope_kind, scope_id, tz_... ``: Day lines are not stored with the period: their counters are read live and their text lives in insights_day_digests.

### `Repository.SweepCaptures`

SweepCaptures drops prompt text past retention: unsummarised captures and staged request prompts never adopted. Adopted staged rows hold no text; they are the replay ledger and go only when their session row has.

- `var swept int64`: The sessions' counts of prompts not yet summarised follow the deletion. Their rows are locked first, in the order AdoptRequestPrompts takes them.

### `Repository.PromptsWaiting`

PromptsWaiting reports whether a summary may still come: a captured prompt, a staged request prompt not yet adopted, or a session with telemetry, whose prompts can arrive with a later export. Only a request-derived session with none of these has no prompt source.

### `adoptBatch`

adoptBatch bounds one adoption pass.

### `Repository.AdoptRequestPrompts`

AdoptRequestPrompts moves staged request prompts whose session row now exists into client_prompt_captures, where the summariser reads them, marks them adopted and blanks their text. The text-free staged row stays as the replay ledger: the same turn resent later conflicts on event_id there and is never adopted twice.

A prompt sent while a telemetry session of the same owner and key was open (the reconciler's window rule: started_at \<= t \< last_seen_at + slack) is that session's to summarise from its own export, so it is retired — marked and blanked — without becoming a capture. Its request window-joins that session, and summarising it again on a conversation session would count the work twice. A session that already has a summary gets its pending count raised, as an ingested telemetry prompt does, so the summariser revisits it.
