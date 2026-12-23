# tokevo-services/services/core/internal/domain/insights/insightlink

## model.go

Package insightlink joins the gateway's metered requests (token_usage) to the coding-tool sessions Insights reads (client_sessions), by evidence, in tiers:

```text
request  — the request id the client saw on its response and recorded in
           its telemetry equals the id the gateway stamped on the row;
session  — the session id the agent put in its request body or headers
           names a session row (a telemetry session, or one this package
           builds from the requests alone);
launch   — the launch id `tokevo launch` minted rides on both the
           requests and the exports;
window   — owner, key and time window, the old read-time match, kept as
           the last resort and flagged as an upper bound where sessions
           overlap;
none     — nothing to join to.
```

The result is a ledger (session_usage_links) and a rollup on the session row (metered_\*), both projections of token_usage: the fact table stays the only source of money and request volume, and nothing here writes to it. Sessions the reconciler builds from requests alone carry source 'api' so a reader can tell "no telemetry was received" from "the client reported nothing".

Router-vocabulary domain, next to clientsessions and clienttelemetry: no price, quota, reservation or billing dependency (AGENTS.md R12).

### `Tier`

Tier is how a request was joined to a session, strongest first.

### `Tier.Rank`

Rank orders tiers for "best link of a session": lower is stronger.

- `}`: values not listed above need no handling here

### `Config`

Config is the reconciler's cadence and bounds.

### `Config.Interval`

Interval is the tick; a link is re-evaluated at most once per tick.

### `Config.Lookback`

Lookback bounds re-evaluation of weak links (none, window, or joined to a request-derived session): telemetry that arrives later than this after the request is not waited for.

### `Config.SessionGap`

SessionGap is the silence that ends a request-derived session: two requests of one owner on one key further apart than this belong to different sessions.

### `Config.Batch`

Batch is rows per pass; MaxPasses bounds one tick's backfill.

### `Config.FullRescan`

FullRescan is how often the new-row phase re-reads the whole retention window instead of only the ids above the scan floor (ScanCursor). It bounds how late a row the floor cannot vouch for is linked: one whose inserting transaction stayed open longer than CommitSlack, or one whose link was deleted (a cascade from a deleted session) after it was examined.

### `Config.CommitSlack`

CommitSlack is how long an observed id ceiling waits before it becomes the scan floor: token_usage ids are drawn before their transaction commits, so a lower id can become visible after a higher one. Every insert transaction that ends within the slack is read by an incremental scan; a longer one waits for the next full rescan.

### `DefaultInterval`

Defaults; DefaultRetention mirrors the telemetry retention (93 days): a request older than that has no session to meet.

### `DefaultFullRescan`

DefaultFullRescan and DefaultCommitSlack bound the scan cursor.

### `RequestRefWindow`

RequestRefWindow bounds the request-tier join in time: an event that records a request id is exported within minutes of the request.

### `Request`

Request is one metered row as the reconciler sees it: identity and the client-attached labels, never the counts (the rollup reads those in SQL).

### `Request.APIKeyID`

APIKeyID is "" when the row carried none (a session credential).

### `Request.UserAgent`

UserAgent lets a row written before the User-Agent fallback existed (client_name NULL, user_agent "claude-cli/…") still name its client.

### `Request.LaunchID`

The three labels usagemeta stamps; "" when absent.

### `Request.PriorSession`

PriorSession and PriorTier are the decision the row carried before a re-evaluation; both "" for a row seen for the first time.

### `Owner`

Owner is the (organization, user, key) a request-derived session belongs to.

### `Link`

Link is the decision for one request. SessionRowID is "" with TierNone.

### `Link.Unchanged`

Unchanged marks a re-evaluated request whose stored decision is already this one (same tier, same target): Apply only refreshes its decision time, so the re-evaluation rotation advances without rewriting it.

### `APISession`

APISession is a client_sessions row built or extended from requests alone (source 'api'). The window is min/max of its requests' created_at; the upsert widens, never narrows, and never touches a telemetry session.

### `Resolution`

Resolution is one pass's output: the links to record, the request-derived sessions to upsert first (an existing gap session only when this pass widened it or added to it), and every session whose rollup must be recomputed (new targets and prior targets alike).

### `Stats`

Stats is what one tick did. Skipped is true when another process held the tick and this one did nothing.

### `Stats.Unchanged`

Unchanged counts re-evaluated links whose decision stood.

### `Stats.FullScan`

FullScan is true when the new-row phase read the whole retention window; false when it read only ids above the scan floor.

### `ScanCursor`

ScanCursor is the reconciler's durable progress over token_usage, one row per schema. It is a cache of work already done: losing it only makes the next tick a full scan.

Invariant, kept by Service.tick: every metered row with id \<= Floor was examined by a complete scan, unless the transaction that inserted it was still open more than the commit slack after a higher id had become visible. The periodic full rescan covers that case and every other way a row can lose its link after it was examined.

### `ScanCursor.Stored`

Stored is false when no cursor has been saved yet.

### `ScanCursor.Floor`

Floor: incremental scans read only ids above it.

### `ScanCursor.PendingFloor`

PendingFloor is the highest visible id read at PendingAt (database clock) before a complete scan. It becomes the Floor once a later complete scan starts at least the commit slack after PendingAt.

### `ScanCursor.OptIn`

OptIn is the opted-in organization set (fingerprint) that the last complete full scan covered. FullScanAt is when that scan started.

### `ScanFrontier`

ScanFrontier is read before a tick's new-row scan, in one statement.

### `ScanFrontier.Now`

Now is the database clock; every cursor time is on it, so replica clock skew never shortens the commit slack.

### `ScanFrontier.Top`

Top is the highest token_usage id visible (0 when none).

### `ScanFrontier.OptIn`

OptIn fingerprints the organizations with Insights on right now.

### `Repository`

Repository is the persistence side. Every query is bounded by the arrays or the time range it is given; Apply is the only writer and writes in one transaction.

### `Repository.Exclusive`

Exclusive runs fn as the only tick in the deployment: it takes a non-blocking, deployment-wide hold and, when it gets it, calls fn with a repository pinned to the session that holds it, releasing the hold when fn returns. When another process holds it, fn is not called and Exclusive reports false. The hold never waits and is never kept past fn.

### `Repository.Unlinked`

Unlinked lists metered rows since `since` that have no link row yet, oldest first, for organizations with Insights on. afterID > 0 limits it to ids above afterID (an incremental scan); 0 reads every id.

### `Repository.ScanState`

ScanState reads the stored cursor and, in the same statement, the frontier: the database clock, the highest visible token_usage id and the current opt-in fingerprint.

### `Repository.SaveScanCursor`

SaveScanCursor stores the cursor (Stored is ignored).

### `Repository.Stale`

Stale lists rows whose link is weak (none, window, or to a request-derived session) inside the lookback and decided before `decidedBefore`, for organizations with Insights on (the same opt-in as Unlinked), oldest decision first, with PriorSession and PriorTier filled.

### `Repository.RequestMatches`

RequestMatches answers the request tier: request id → session row id for rows whose upstream or gateway request id a telemetry event of the same owner recorded.

### `Repository.SessionSources`

SessionSources answers which of the given session row ids exist, with their source.

### `Repository.LaunchMatches`

LaunchMatches answers the launch tier against telemetry sessions.

### `Repository.WindowMatches`

WindowMatches answers the window tier against telemetry sessions.

### `Repository.APISessions`

APISessions lists the gap-derived sessions (session id prefix GapSessionPrefix) of the owners, last seen since `since`.

### `Repository.Apply`

Apply upserts the sessions, records the links (an Unchanged link only has its decision time refreshed) and recomputes the rollup of every touched session, writing a session only when a figure differs; request-derived sessions left with no links are deleted.

### `Repository.Sweep`

Sweep drops link rows whose request is older than `before`.

### `GapSessionPrefix`

GapSessionPrefix names request-derived sessions built by silence gaps (the owner+key fallback). LaunchSessionPrefix ones are built per launch id and meet the telemetry side's fallback of the same name.

## service.go

### `Service`

Service runs the reconciler: new rows first (backfill-bounded), then a re-evaluation of weak links inside the lookback, then the sweep.

### `Service.Config`

Config reports the effective configuration.

### `Service.RunOnce`

RunOnce is one tick. Every core replica runs the job, so the tick is single-owner: when another process is mid-tick this one skips (Stats.Skipped) rather than scanning and rewriting the same rows concurrently.

- `defer func() {`: A panic inside the tick becomes its error: the hold is released on the normal path and the job loop (and the process) keeps running. Nothing after the panic ran, so the scan cursor did not advance.

### `Service.tick`

tick is RunOnce's body under the exclusive hold: new rows first (backfill-bounded), then the re-evaluation of weak links, then the sweep.

The new-row phase reads only ids above the scan floor (ScanCursor) unless a full scan is due, so a quiet tick no longer anti-joins the whole retention window. The cursor is saved only when the phase drained (its last pass came back short): a tick that stops on the pass budget leaves it as it was, and the next tick resumes in the same mode from the same floor.

- `if next := s.advance(cur, front, full); !sameCursor(next, cur) {`: A quiet tick whose cursor did not move writes nothing.

### `cursorReset`

cursorReset reports a cursor the table no longer matches: ids below its floor are all that is left (token_usage was truncated or restored), so it vouches for nothing.

### `Service.fullScanDue`

fullScanDue: no cursor yet, a reset cursor, a changed opt-in set (an organization that switched Insights on needs its whole window backfilled, whatever the floor says), or the periodic rescan. A full-scan time in the future (the database clock moved back) counts as due.

### `Service.advance`

advance is the cursor after a drained new-row phase that started at frontier f and read every id above c.Floor (or every id, when full).

The floor never takes f.Top directly: an id at or below f.Top may belong to a transaction that commits after this scan. f.Top waits as the pending floor instead, and is promoted by the first drained scan that starts at least CommitSlack after it was read: that scan read every id above the old floor, so a row at or below the pending floor that it did not see was inserted by a transaction already open (its id was drawn before a higher one became visible) for longer than the slack. Such rows, and rows whose link was deleted after they were examined, are read by the periodic full rescan.

- `next.PendingAt = time.Time{}`: the clock moved back: wait the slack again

### `Service.Resolve`

Resolve decides a link for every request, strongest tier first. It is pure apart from the lookups it asks the repository for, and never writes.

### `Service.resolve`

- `loaded := map[string]APISession{}`: loaded holds the stored state of the existing gap sessions read below, so one this pass leaves as it was is not rewritten.
- `ensure := func(r Request, sessionID string) string {`: ensure records a request-derived session to upsert (or extend) with this request; the row id is the same RowID the telemetry fold uses, so an export under the same session id lands on the same row.
- `var withRef []Request`: Tier 1: the request id the client saw and recorded.
- `if err := s.byIdentity(ctx, repo, unlinked(), func(r Request) string {`: Tier 2: the session id the agent sent with the request. A derived conversation id is not one the agent sent: a launched client whose telemetry has no request header to carry a launch id would otherwise lose its window join, so those requests wait for tier 4.
- `var withLaunch []Request`: Tier 3: the launch id, against telemetry sessions first, then the launch session both sides build under the same name.
- `var withKey, conversations []Request`: Tier 4: owner, key and time window against telemetry sessions; then a derived conversation id builds that conversation's session; then silence-gap sessions from the requests alone, for callers that named their client (an unlabelled SDK or script is usage, not a session).
- `for _, r := range unlinked() {`: Tier 5: examined, nothing to join.

### `Service.byIdentity`

byIdentity links requests whose identity function names a session: an existing row (telemetry or request-derived) is used as is; a missing one is built from the requests when build is true.

- `link(r, ensure(r, identity(r)), tier)`: A request-derived row (existing or new) is extended by every request that names it.

### `Request.conversation`

conversation reports a session id core derived from the conversation rather than one the client sent (clientsessions.ConversationSessionPrefix).

### `Request.client`

client is the row's client label: the declared one, else the one its User-Agent names (the same fallback usagemeta applies at write time, here for rows written before it existed), else "unknown".

### `sameAPISession`

sameAPISession reports whether extending a stored gap session left every column the upsert writes as it was, so there is nothing to write.

## sessionize.go

### `GapSession`

GapSession is one request-derived session the silence-gap rule produced: its stable session id and the requests it takes.

### `Sessionize`

Sessionize groups requests that carried no identity at all into sessions by silence: within one owner and key, a request less than `gap` after the previous one (or before the next) continues the session, a longer silence starts a new one. Existing gap sessions of the same owners are continued when the request falls within `gap` of their window, so the rule is stable across ticks: a request that arrives ten minutes after the last one joins the session that already exists rather than opening another.

A new session's id is GapSessionPrefix plus a digest of (owner, key, first request time), so the same requests always name the same session.

### `gapSessionID`

gapSessionID is stable for (owner, key, first request second): 4 + 24 characters, inside the 64-character session id bound.
