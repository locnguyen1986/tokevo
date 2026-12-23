# tokevo-services/services/core/internal/domain/insights/insightsummary

## model.go

Package insightsummary turns the prompts an organization opted to capture into short generated text — what a session was about, what a person worked on this week, what the organization did — and forgets the prompts.

It is a router-vocabulary domain next to clientsessions (Insights): it reads client_prompt_captures and the session projection, writes client_session_summaries and insights_digests, and calls one model through the Generator interface. Nothing here touches token_usage, pricing, quota or billing, and nothing here grants scope: every read arrives through the organization-admin analytics surface with an organization already resolved.

### `ErrUnavailable`

ErrUnavailable: no generator is constructed for this deployment.

### `ErrNoModel`

ErrNoModel: the generator exists but this organization has no model to summarise with — no internal model chosen in the console and no deployment default. Captures are kept; nothing is generated.

### `ErrNotFound`

ErrNotFound: the session exists but has no summary yet (or is not in scope).

### `ErrNoPrompts`

ErrNoPrompts: a request-derived session with no summary and no prompt waiting to be summarised, so none will be written — no telemetry can bring one and no request prompt was staged for it. Distinct from ErrNotFound, which promises a summary once the session goes quiet; a session with telemetry always reads as ErrNotFound.

### `ErrScope`

ErrScope: the digest request named a scope kind the service does not know.

### `ErrWindow`

ErrWindow mirrors clientsessions: digests cover at most 92 days.

### `ErrClaimLost`

ErrClaimLost is ordinary when another worker recovered an expired lease.

### `MaxWindow`

MaxWindow bounds a digest window like clientsessions.MaxWindow does.

### `MaxPromptChars`

MaxPromptChars is how much of ONE prompt the model sees. The ask is at the top; a pasted stack trace or file body is not what a summary needs.

### `MaxSessionPromptChars`

MaxSessionPromptChars bounds the whole session's prompt text per call.

### `MaxDigestSessions`

MaxDigestSessions bounds how many session summaries feed one digest.

### `DigestMinAge`

DigestMinAge is how long a cached digest is served unconditionally: a page opened twice within a minute is one model call at most, whatever landed in between.

### `DigestStaleAfter`

DigestStaleAfter bounds how long a cached digest may ignore rewritten session summaries. New sessions and newly summarised sessions refresh the digest as soon as DigestMinAge allows; a long-running session whose summary is merely re-folded refreshes it only past this age, so a busy organization does not pay a model call per page view.

### `QuietBefore`

QuietBefore is how long a session must have been silent before its prompts are summarised, so one generation covers a whole burst of work.

### `DefaultCaptureRetention`

DefaultCaptureRetention is the longest a captured prompt may wait for summarisation before it is dropped unsummarised.

### `DaySettle`

DaySettle is how long after a local day ends it still counts as live: sessions that went quiet just before midnight are summarised a few minutes later, and their day should pick that up once.

### `MaxDaySessions`

MaxDaySessions bounds how many session summaries feed one day digest.

### `MaxDayGenerations`

MaxDayGenerations bounds the day digests one read may generate. A 90-day window read cold would otherwise be 90 model calls; the rest are answered as pending and filled by later reads, newest first.

### `DayMinAge`

DayMinAge is how long the current day's text is served before a newly summarised session may rewrite it: the summary job sweeps every couple of minutes, and each sweep must not cost a model call per page view.

### `DayGenerationConcurrency`

DayGenerationConcurrency is how many day digests generate at once.

### `MaxTZOffsetMinutes`

MaxTZOffsetMinutes bounds the caller's UTC offset (UTC-14 … UTC+14).

### `SessionClaimLease`

Session ownership is short, renewable, and bounded even if a model stalls.

### `ScopeKind`

ScopeKind names what a digest is about.

### `Capture`

Capture is one prompt awaiting summarisation.

### `ToolEvent`

ToolEvent is one tool result the client reported inside a session; the service groups them under the prompt that preceded them.

### `SessionFacts`

SessionFacts is what the service knows about a session besides the prompts: enough for the model to write an outcome line without inventing one.

### `PendingSession`

PendingSession is a session with captured prompts the summariser has not consumed yet.

### `DayStatus`

DayStatus says where a day line's text came from.

### `DayFinal`

DayFinal: the day has ended and its text is the cached final one.

### `DayLive`

DayLive: the day is still running (or settling); its text is refreshed.

### `DayUnsummarised`

DayUnsummarised: the day had sessions but none with a summary; the line carries counters only and no model is called.

### `DayPending`

DayPending: the day has summaries but no text yet — this read reached its generation bound first. A later read fills it.

### `DayFailed`

DayFailed: generating the day's text failed and nothing was cached.

### `DayDigest`

DayDigest is the cached generated text for one local day of one scope.

### `DigestRequest`

DigestRequest names a scope and window.

### `DigestRequest.ScopeID`

ScopeID is the user id for member, the team id for team, 0 for org.

### `DigestRequest.TZOffsetMinutes`

TZOffsetMinutes places by-day lines on the caller's calendar.

### `SessionForDigest`

SessionForDigest is one session's summary with the facts a digest needs beside it.

### `PendingFilter`

PendingFilter narrows the summariser's sweep.

### `PendingFilter.RequireOrganizationModel`

RequireOrganizationModel leaves out sessions of organizations that have not chosen an internal model. It is set when the deployment has no default model either, so those sessions — which cannot be summarised yet — do not fill every batch and starve the organizations that can.

### `ClaimRequest`

ClaimRequest acquires one session just before work starts; an empty SessionID selects the next eligible quiet session. Token must be unique per acquisition. Persistence owns the lease clock, retry eligibility and fair attempt ordering.

### `SessionClaim`

SessionClaim is a capability to complete, renew or release ONE acquisition. Fence never resets across attempts or successful generations of this session.

### `Store`

Store is the persistence side. Session-claim mutations validate organization, owner, monotone fence and an unexpired lease using the persistence clock. Claims and completion are short transactions; no transaction spans Generator.Complete.

### `Store.PutSessionSummary`

PutSessionSummary atomically fences the write, deletes only scoped consumed IDs and releases this claim. New captures are not consumed by completion.

### `Store.SessionsForDigest`

SessionsForDigest lists the scope's sessions in the window with their summaries where one exists (summary fields empty otherwise).

### `Store.GetDayDigests`

GetDayDigests reads the cached day texts of the scope for the given local dates (YYYY-MM-DD) at req.TZOffsetMinutes, keyed by date.

### `Store.SweepCaptures`

SweepCaptures drops prompts older than before, summarised or not.

### `Store.AdoptRequestPrompts`

AdoptRequestPrompts moves staged request prompts whose session row exists into the captures the summariser reads.

### `Store.PromptsWaiting`

PromptsWaiting reports whether a summary may still come: a prompt captured or staged and not yet summarised, or a session with telemetry, whose prompts can arrive later.

### `Generator`

Generator is the one model call, made on behalf of an organization: a system instruction and a user message in, the model's text and the id of the model that answered out. Implementations live in infrastructure and decide which model an organization's summaries use — the internal model a platform administrator chose for it, else the deployment default. Complete returns ErrNoModel when the organization has neither; the caller keeps the captures and tries again on a later sweep.

### `Generator.Available`

Available reports whether Complete has a model to call for the organization, without calling it. The handler gate reads this.

### `Generator.RequiresOrganizationModel`

RequiresOrganizationModel reports that no deployment-wide default exists, so only organizations with a chosen model are worth sweeping.

### `Warnings`

Warnings every generated shape carries.

## prompts.go

### `buildSessionPrompt`

- `fmt.Fprintf(&b, "Session ran %s to %s. Outcome signals: %s.\n",`: Activity counters are deliberately withheld: the model echoes whatever numbers it is given, and volume is not what a summary is for.

### `buildPeriodPrompt`

- `for i := len(d.ByDay) - 1; i >= 0; i-- {`: Oldest day first: the model reads the period in the order it happened.

### `toolsByPrompt`

toolsByPrompt assigns each tool event to the latest prompt at or before it.

### `toolNames`

toolNames lists the tools used, most used first, without counts: the kinds of tools hint at the approach; their tallies only invite the model to repeat numbers.

### `outcomeSignals`

outcomeSignals states in words whether a session produced commits or pull requests, without the counts.

### `extractJSON`

extractJSON tolerates a code fence or prose around the object the model was told to return alone.

### `mergeRequests`

mergeRequests builds the request lines for the captures just summarised and prepends the lines an earlier generation produced, so a regenerated session keeps its history in order. A prompt the model skipped still gets a line — a generic one — so the count of lines equals the count of prompts.

### `countThemes`

countThemes turns the digest's theme tags into counts of the sessions that carried them (exact tag match on the session themes), keeping the model's order. Tags no session carried keep a count of zero rather than vanish: the model saw something the tags did not capture.

### `normaliseBullets`

normaliseBullets trims, drops empties and duplicates, and bounds a day's bullets to five of at most 400 bytes.

### `normaliseHighlights`

normaliseHighlights bounds the period's highlights to six, drops ones with no title, and keeps only days the digest actually has, newest first.

## service.go

### `Service`

Service is the summariser. It is safe to construct without a Generator: every read then answers ErrUnavailable and the job does nothing, so a deployment without a configured model keeps Insights exactly as it was.

### `Service.pendingBatch`

pendingBatch bounds one sweep; slots also bound overlapping sweeps and direct session generation through this service instance.

### `Service.Enabled`

Enabled reports whether a generator is constructed at all. It says nothing about any one organization: see EnabledFor.

### `Service.EnabledFor`

EnabledFor reports whether this organization's summaries can be generated: a generator exists and it has a model for the organization (the internal model chosen for it in the console, or a deployment default).

### `Service.SessionSummary`

SessionSummary reads one generated summary inside the organization.

### `Service.Digest`

Digest answers the narrative for a scope and window. It is built in two layers so that a day which has ended is paid for once, whichever windows later cover it:

1. Day texts — a headline, bullets and themes per local calendar day, cached in insights_day_digests (see fillDays for when one is regenerated). The counters beside each day are recomputed from the sessions on every read, so they are current even when the text is not.
2. The period text — headline, highlights and themes — written from the day texts, not from every session, and cached per scope, window and time zone together with the fingerprint of the day texts it read.

A failed generation never takes away text already written: the cached version is served and the digest is marked Stale. Only when nothing was ever written does the digest carry an Error, and it still carries every counter.

- `shift := tzShift(req.TZOffsetMinutes)`: The window is widened to the reader's day edges: the cache key, the session query and the day lines then all agree on what "Thursday" is. The bound is checked on the EXPANDED window, with one day of slack for the expansion, so a 92-day request from mid-day is still answered.
- `d.Fresh = false`: Every day with summaries is pending or failed: there is nothing to write the period from yet. Keep what was written before, if anything.

### `Service.fillDays`

fillDays puts the cached or freshly generated text on every day line that has summarised sessions. A day's text is regenerated when:

- it has no text yet (subject to MaxDayGenerations);
- the day is FINAL — ended more than DaySettle ago — and one of its sessions was newly summarised since the text was written. Nothing else regenerates a final day: not a regenerate request, not a re-folded summary. What a past day did does not change, so re-reading it must not cost a model call;
- the day is LIVE (today, or still settling) and: a regenerate request asked; or its summarised count moved and the text is DayMinAge old; or a summary was rewritten after it and the text is DigestStaleAfter old.

Generation runs newest day first, DayGenerationConcurrency at a time, at most MaxDayGenerations per read. A day past that bound keeps its older text if it has one and is otherwise answered as pending. The only error returned is ErrNoModel: every other failure leaves the day on its cached text.

### `dayFinal`

dayFinal: the local day ended more than DaySettle ago.

### `periodStale`

periodStale: a cached period text holds while the day texts it was written from are the ones on the page. DigestMinAge still bounds a burst of reads.

### `usePeriod`

usePeriod copies the generated period fields of a cached digest onto the live one; counters and day lines stay live.

- `d.Headline = cached.Summary`: A digest written before highlights existed carries its paragraph.

### `dayFingerprint`

dayFingerprint names the day texts a period text is written from. Times are taken at microseconds, the precision the database keeps: a day text read back must fingerprint the same as when it was written.

### `localDayStart`

localDayStart is the UTC instant at which t's local day (at shift) began.

### `sessionDay`

sessionDay is the reader's local date a session counts toward: the day it started, or the window's first day for a session that started before the window and ran into it.

### `dayFacts`

dayFacts builds one line per local day with sessions, newest first, with every counter the page shows beside the day's text.

- `sort.Slice(out, func(i, j int) bool { return out[i].Date > out[j].Date })`: Newest day first, the way a manager reads a week.

### `Service.SweepCaptures`

SweepCaptures drops prompts older than the retention bound, summarised or not — a prompt that waited that long is not going to be summarised.

## session.go

### `Service.SummarizePending`

SummarizePending claims just-in-time, at most pendingBatch attempts per sweep. Independent replicas skip live claims; failed work is delayed durably and the oldest last-attempt is selected first. A model call holds no database lock.

- `if _, err := s.store.AdoptRequestPrompts(ctx); err != nil {`: Request prompts wait for the reconciler to build their session row; adopting them first lets this sweep claim those sessions. A failed adoption is retried by the next sweep and never blocks this one.

### `Service.SummarizeSession`

SummarizeSession uses the same durable ownership as the job. An empty, deferred or already claimed session is a no-op, never a second model call.

### `Service.summarizeClaim`

- `releaseCtx, releaseCancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)`: Cancellation must not leave owned work waiting for the full lease; release has its own small budget and is fenced just like completion.

### `Service.renewClaim`

renewClaim cancels work on a lost lease OR a persistence outage. It never renews an expired claim; persistence also caps renewal at acquisition + 5m. The ticker seam permits deterministic expiry/renewal tests without sleeps.
