# tokevo-services/services/core/internal/domain/content/guardrail

## ac.go

### `acMachine`

acMachine is an Aho–Corasick automaton over bytes with a fully computed transition table, so a scan is one table lookup per input byte however many keywords there are. It is the prefilter: one pass over the (ASCII-lowercased) text finds which secret rules are worth running and where.

### `acMachine.out`

- `out  [][]int32`: node -> keyword indexes ending here

### `newAC`

- `fail := make([]int32, len(m.next))`: BFS: failure links folded into the transition table.

### `acMachine.scan`

scan calls fn(keywordIndex, endOffset) for every occurrence.

## cloak.go

### `Cloaker`

Cloaker turns a real value into a format-valid stand-in from a range reserved for testing or documentation, deterministically per organization: the same value always gets the same stand-in, across turns and replicas, so no mapping is ever stored. Each request rebuilds its reverse map from the real values in that request — the client re-sends its history, and the history holds the values Tokevo restored on the previous turn.

### `NewCloaker`

NewCloaker derives the organization's key from the platform secret, the organization id and the key version (rotation bumps the version).

### `Cloaker.StandIn`

StandIn returns the stand-in for value, or false when the entity has no generator (the caller then masks it).

- `return fmt.Sprintf("+1 555-01%02d", int(d[0])%100), true`: NANP 555-0100..0199 is reserved for fiction.

### `cloakCard`

cloakCard keeps the network's first digit, the length and the grouping, and fills the rest from the digest with a valid Luhn check digit.

### `cloakIBAN`

cloakIBAN keeps the country and length with recomputed check digits.

### `regroup`

regroup lays digits/characters of compact over the separators of original.

## engine.go

### `Match`

Match is one rule finding. The matched value itself is kept only in memory (value) — it is never serialized, logged or stored unless the organization turned on matched-content logging, and then only as a redacted sample.

### `Match.Value`

Value is the matched text (sandbox and sample use only).

### `compiledPattern`

compiledPattern is a customer pattern. cut is used for a text whose beginning is missing, when the pattern is anchored to the start of the text.

### `compiledPattern.in`

in is the expression to run over sp.

### `Compiled`

Compiled is a policy ready to evaluate. It is immutable and safe to share.

### `Compiled.trackers`

for streamed answers: patterns that can match more than the holdback, and the secret rules that mask or block

### `Compile`

Compile prepares a normalized policy.

- `sort.Slice(quoted, func(a, b int) bool { return len(quoted[a]) > len(quoted[b]) })`: longest first so leftmost-first alternation prefers the longer word

### `EvalOptions`

EvalOptions tune one evaluation.

### `EvalOptions.FlagOnly`

FlagOnly downgrades every enforcing action to flag (platform incident switch); matches are still recorded.

### `Decision`

Decision is the outcome of evaluating one request or response.

### `Decision.rewritten`

per span: rewritten text when any edit applies

### `Decision.Restore`

stand-in -> original, for restoring cloaked values in the answer

### `Decision.Changed`

Changed reports whether any span was rewritten.

### `editPriority`

- `}`: values not listed above need no handling here

### `Compiled.Evaluate`

Evaluate runs the compiled policy over spans.

- `included := make([]bool, len(spans))`: scan budget: newest spans first

### `Compiled.detect`

- `}`: values not listed above need no handling here

### `maskTag`

- `}`: values not listed above need no handling here

### `Compiled.effectiveAction`

- `return ""`: Cloak screens what leaves for the provider; on the way back it restores, and the organization's own data in the answer is not a finding (it would only count the values just restored).

### `Compiled.finish`

finish resolves overlaps, assigns stand-ins and builds rewritten spans.

- `for i := range d.Matches {`: overall action and the first block
- `owner := map[string]string{}`: stand-ins, with collision fallback to mask
- `bySpan := map[int][]*Match{}`: edits per span, non-overlapping

### `resolveOverlaps`

resolveOverlaps merges matches that overlap: the whole stretch they cover is replaced once, by the match that wins (mask over cloak, then the longer one), so no part of a protected value is left beside another rule's replacement.

- `best := 0`: length of the match whose replacement is used last

### `Decision.RewrittenText`

RewrittenText returns the rewritten text of span i (or the original).

### `Decision.applyToJSON`

applyToJSON splices every rewritten span back into raw.

### `Restorer`

Restorer replaces stand-ins with the real values in answer text.

### `Restorer.lens`

- `lens   []int`: the stand-ins' distinct lengths, longest first

### `NewRestorer`

NewRestorer builds a restorer for a request's stand-ins (nil when none).

### `Restorer.Apply`

Apply restores every stand-in in s.

### `Restorer.next`

next restores the stand-ins in s and returns what of s is left because more text could still complete a stand-in there; with final, nothing is left. One stand-in can be the beginning of another (192.0.2.1 and 192.0.2.15), so the longest that fits is the one meant.

## extract.go

### `Dialect`

Dialect is the wire format of a request or response.

### `DialectForPath`

DialectForPath maps a forward's upstream path to its dialect.

### `TrustUser`

Trust levels of a span: who wrote the text.

### `Span`

Span is one piece of scanned text and where it lives.

### `Span.cutStart`

cutStart: Text begins in the middle of the answer

### `skipKeys`

Keys whose string values are identifiers, enums or opaque payloads — never prose a person wrote. Everything else under the content roots is scanned: a missed field is how every surveyed gateway was bypassed, so the walker scans by default and skips by name.

### `skipTypes`

Content blocks never scanned or rewritten: signed reasoning (rewriting it would invalidate the provider's signature) and binary media.

### `isDataURL`

isDataURL reports whether s is nothing but a large base64 data URL. Text that merely begins with "data:" (a YAML document) is screened like any other.

### `extractRequest`

extractRequest returns every scannable string in a request body.

### `extractResponse`

extractResponse returns every scannable string in a non-streaming answer.

## injection.go

### `injectionPatterns`

injectionPatterns is a deterministic, versioned heuristic set for indirect prompt injection — instructions planted in tool output or documents. It is deliberately narrow (phrases that address the model about its own instructions) because coding-agent traffic is full of imperative text, and it defaults to flag. A model-based classifier is a later, opt-in addition.

### `detectInjection`

detectInjection returns heuristic prompt-injection findings, including invisible Unicode "tag" characters and long zero-width runs used to hide instructions from a human reviewer.

## jsontree.go

### `node`

node is one value of a parsed JSON document, carrying the byte span of its token in the source. Only what the guardrail needs is kept: object keys in order, array items, and the decoded text of strings. Every rewrite replaces whole string tokens by span, so the bytes between them — key order, whitespace, number spelling, unknown fields, duplicate keys — are never touched. Offsets are BYTE offsets throughout (no rune indexes anywhere).

### `node.kind`

- `kind  byte`: 'o' object, 'a' array, 's' string, 'x' anything else

### `maxJSONDepth`

maxJSONDepth bounds nesting: a span's path grows with its depth. The forward accepts deeper documents, so a body beyond it is one that cannot be screened.

### `parseJSON`

parseJSON parses one JSON value spanning the whole of raw (surrounding whitespace allowed).

### `jsonParser.string`

- `n.str = string(body)`: invalid UTF-8 is valid JSON to encoding/json, so the forward accepts it: read it the way that decoder does

### `jsonParser.scalar`

- `if _, err := strconv.ParseFloat(string(tok), 64); err != nil && !errors.Is(err, strconv.ErrRange) {`: a number out of range (1e999) is still a number

### `node.get`

get returns the value of the LAST occurrence of key in an object (the occurrence a last-wins decoder keeps); nil when absent or not an object.

### `node.strOf`

strOf is the string value of key, "" when absent or not a string.

### `encodeJSONString`

encodeJSONString renders s as a JSON string token without HTML escaping, so a rewritten value carries only the escapes JSON requires.

### `tokenEdit`

tokenEdit replaces raw[start:end] (one whole string token) with the encoding of value.

### `applyTokenEdits`

applyTokenEdits splices the edits into a copy of raw. Edits must not overlap; each covers exactly one string token, so the document stays valid JSON.

- `for i := 1; i < len(sorted); i++ {`: insertion sort ascending by start — edit counts are small

## live.go

A streamed answer can only be sent once no later text could still make a rule mask it. For a pattern with a short maximum length, holding back holdback bytes is enough. A tracker covers the other patterns: it runs the pattern's own program over the text received so far and reports the match that is still undecided at its end, if there is one.

### `tailLimit`

tailLimit is the longest masked span (with what must follow it) that the fixed holdback covers, leaving room for one rune of lookahead.

### `unboundedLen`

unboundedLen stands for "no maximum" in the length analysis.

### `maskWhole`

progGroup says which part of a match a rule masks.

### `maskAnyGroup`

- `maskAnyGroup = 0`: the first capture group that takes part

### `tracker`

tracker is a pattern whose matches can be longer than the holdback.

### `newTracker`

newTracker returns nil when the holdback alone covers the pattern.

### `maxLen`

maxLen is the most bytes a match of re can take, unboundedLen when it has no maximum.

- `return capLen(3 * len(re.Rune))`: 'k' also matches the 3-byte Kelvin sign
- `return 0`: assertions and the empty match

### `maskedLen`

maskedLen is the most bytes from the start of what the rule masks to the end of the match.

- `}`: a repeated or optional group: any repetition may hold it

### `liveThread`

liveThread is one way a match can still go on. start is where the match begins; mask is where the text it would replace begins, -1 while the match has not reached it.

### `liveRun`

liveRun steps a tracker's program over text, with the priorities of regexp's leftmost-first matching.

### `liveRun.pending`

- `pending  []liveThread`: before the assertions at the current position

### `liveRun.waiting`

- `waiting  []liveThread`: at an instruction that consumes a rune

### `liveRun.prev`

- `prev     rune`: the rune before the current position, -1 at the text start

### `liveRun.follow`

follow adds what th reaches without consuming a rune and reports whether that includes the end of the pattern, which ends every lower priority.

### `liveRun.step`

step moves over the rune c at pos. With seed, a match may also begin there. It returns false when nothing is under way any more; c is then not consumed.

### `tracker.undecided`

undecided runs the tracker over text[from:], the way FindAll would (or, with once, for one match that begins at from), and returns the run when a match is still undecided at the end of text.

- `from, r.matched = r.matchEnd, false`: the match is settled: the next one is searched from its end

### `liveRun.start`

start is the first byte of the undecided match, mask the first byte it could still replace (-1: none yet).

### `liveRun.swallow`

swallow consumes text for as long as the undecided match can go on and returns how many bytes that is; done reports that it cannot go on further.

### `outputTracker`

outputTracker ties a tracker to the rule that masks or blocks with it.

### `undecidedMatch`

undecidedMatch is the earliest undecided match of any output rule.

### `Compiled.buildOutputTrackers`

buildOutputTrackers prepares the trackers of every rule that can change an answer. A flag rule changes nothing, so it never holds text back.

### `Compiled.undecided`

undecided finds the first byte of text that a rule could still mask or block once more text arrives (nil: none), and the first byte an undecided match needs as context (len(text): none). textStart says that text begins where the answer does.

- `continue`: the rule never looks further than its window
- `ok := searched[idx]`: The value may come before the keyword, so one literal is enough.

### `undecidedEmail`

undecidedEmail is the start of an address whose domain reaches the end of text, or len(text). Longer domains than emailCandidates reads are not addresses, so this never holds back more than one address.

### `notAtStart`

notAtStart is pattern for a text whose beginning was cut off: what is anchored to the start of the text can no longer match. "" when the pattern has no such anchor.

## model.go

### `FeatureKey`

FeatureKey is the per-organization feature that unlocks guardrails.

### `EnforcementEnforce`

Platform enforcement modes (the incident lever).

### `FailOpen`

Fail modes and truncation behaviour.

### `Settings`

Settings are an organization's guardrail settings.

### `DefaultSettings`

DefaultSettings applies when an organization never saved any.

### `PlatformSettings`

PlatformSettings is the platform-wide switch.

### `Binding`

Binding attaches a policy to one API key.

### `Event`

Event is one recorded match. Never billing evidence.

### `EventFilter`

EventFilter narrows an events listing.

### `EventFilter.Before`

- `Before   int64`: cursor: events with id \< Before

### `DayCount`

DayCount is one day's counts by action.

### `RuleCount`

RuleCount is how often one rule/entity fired.

### `Stats`

Stats summarizes an organization's events.

### `OrgSummary`

OrgSummary is the platform console's content-free view of one org.

### `Repository`

Repository is the persistence port.

### `Repository.UpdatePolicy`

UpdatePolicy writes p when the stored version equals expectVersion and appends the version row; ErrConflict otherwise.

### `FeatureSource`

FeatureSource answers whether an organization has the feature on.

## pii.go

### `EntityInfo`

EntityInfo describes a built-in PII entity for the catalog the UI reads.

### `entityCatalog`

entityCatalog is the built-in PII set. Every entity is validated beyond its shape (checksum, range or context), so a bare digit run does not fire.

### `EntityCatalog`

EntityCatalog returns the built-in entities in display order.

### `hit`

hit is one detector finding inside one text.

### `hit.entity`

- `entity     string`: pii entity, secret rule id, keyword, …

### `fileExtensionTLDs`

- `"internal": true, "local": true, "localhost": true, "lan": true, "corp": true, "home": true}`: private names, never a mailbox on the internet

### `contextWindow`

Context words: a match within contextWindow bytes after one of these gains contextBoost (Presidio's model: base score + 0.35).

### `detectPII`

detectPII runs the enabled built-in entities over text. Nothing here runs a regular expression over the whole text: cheap byte anchors ('@', digit runs, ':' between hex digits, an upper-case pair before two digits) select small windows, and only those are matched and validated.

### `emailCandidates`

emailCandidates expands each '@' to the longest local@domain around it.

- `if l > 0 && (text[l-1] == ':' || text[l-1] == '/') && insideURL(text, l) {`: URL credentials (scheme://user:pass@host) are not an address.

### `insideURL`

insideURL reports whether a scheme:// stands before p in the same unbroken piece of text (of at most urlLookback bytes).

### `hexColonRuns`

hexColonRuns are maximal runs of hex digits and separators that contain a ':' or '-' and stand alone as a word (IPv6 / MAC candidates).

### `anchorsOf`

anchorsOf returns the offsets of every occurrence of c.

### `ibanEnd`

ibanEnd is where an IBAN that starts at p ends: after as many characters as its country uses, optionally grouped by single spaces, and at a word boundary. 0 means there is none.

### `windowedFind`

windowedFind runs re over merged windows around anchors and returns absolute, de-duplicated match spans.

### `scanDigitRuns`

scanDigitRuns finds candidate runs of digits with phone/card separators (space - . ( )) and an optional leading +, of at least 7 digits, without a regular expression. dotted reports a run containing '.' (IPv4 candidate, which may be shorter).

Spaces also stand between unrelated numbers (a card and its expiry date), so when fn does not take a run (returns false), its beginnings up to each space are tried, longest first, and then the same from the next number on. part marks those: a piece of a longer run needs a stricter shape.

- `runEnd := 0`: the furthest end of a run that was already looked at
- `next := ends[0]`: where to go on: the next number, unless one is taken
- `start = i + 1`: an unpaired "(" is punctuation around the number, not part of it
- `break`: the shorter ones have fewer still

### `classifyDigits`

classifyDigits decides which digit entity a candidate run is, if any. Each candidate maps to at most one entity, tried from most to least specific. part says that other numbers stand right beside the candidate.

- `if enabled["credit_card"] && n >= 13 && n <= 19 && !plus && strings.Trim(seps, " -") == "" &&`: card: 13-19 digits, separators only spaces or dashes

### `cardGroups`

cardGroups reports whether a number is written the way its network prints it. One in ten random numbers passes the Luhn check, so a piece of a longer row of numbers has to look like a card as well.

### `knownIIN`

knownIIN reports whether a PAN starts with a known network's issuer range.

### `ibanLengths`

ibanLengths is the registry length per country (SWIFT IBAN registry).

## pii_national.go

Country identifiers (US, UK, Spain, France, Italy, Singapore). Each one is validated beyond its shape: a check digit or letter where the issuer defines one, otherwise issuance rules, and a bare digit run that neither can tell apart from an ordinary number also needs a context word.

### `digitEntityKeys`

digitEntityKeys are the entities classifyDigits can return.

### `alnumEntities`

alnumEntities mix letters and digits; scanAlnumIDs finds their candidates.

### `classifyNationalDigits`

classifyNationalDigits is classifyDigits' step for the country digit entities, tried after cards and SSNs and before generic phone formats.

- `if !plus && reSGPhoneLocal.MatchString(cand) && (!part || !strings.Contains(cand, " ")) && ctx("sg_phone") {`: two groups of four inside a longer row of numbers are rarely a phone

### `validITINGroup`

validITINGroup: an ITIN's middle digits are 50-65, 70-88, 90-92 or 94-99.

### `validABA`

validABA checks a routing number's Federal Reserve prefix and its 3-7-1 weighted checksum.

### `validNHS`

validNHS checks the mod-11 check digit (weights 10..2; a remainder that would need check digit 10 is never issued).

### `validNIR`

validNIR checks a French social security number: sex digit, month and the 97 key over the first 13 digits. Corsican department codes (2A/2B) contain letters and are not matched.

### `scanAlnumIDs`

scanAlnumIDs reports standalone tokens of ASCII letters and digits (inner hyphens allowed) 9 to 16 bytes long that contain a digit, and the spaced UK form "AB 12 34 56 C", without a regular expression over the text.

- `if k := j; k < n && isWordByte(text[k]) {`: '_' or a non-ASCII letter is glued on

### `classifyAlnum`

classifyAlnum decides which letter-and-digit identifier a token is, if any.

### `validNINO`

validNINO checks a National Insurance number's shape and HMRC's allocation rules. It has no check character, so only the upper-case form is accepted.

### `validNRIC`

validNRIC checks a Singapore NRIC (S/T) or FIN (F/G/M) check letter.

### `validNIF`

validNIF checks a Spanish DNI (8 digits) or NIE (X/Y/Z + 7 digits) and its mod-23 check letter, optionally written with a hyphen before the letter.

### `fiscalOdd`

fiscalOdd is the codice fiscale value of 0-9 / A-Z at odd (1-based) positions; at even positions a character counts as its index.

### `validFiscalCode`

validFiscalCode checks an Italian codice fiscale: name letters, birth date (with omocodia letters in place of digits), municipality and check letter.

## policy.go

Package guardrail is the content policy an organization applies to its own inference traffic: rules that find PII, secrets and denylisted content in what a caller sends (and what the model answers) and flag, mask, cloak or block it. Detection is deterministic and in-process — regular expressions with checksum and context validation, the vendored gitleaks secret rules and a small prompt-injection heuristic set; nothing leaves core to classify a request.

Guardrail decisions are never billing evidence and never authorization: cost stays on token_usage, and a request tag or header can neither select nor skip a policy. See docs/reference/guardrails.md.

### `Action`

Action is what a rule does to a match.

### `Action.severity`

severity orders actions for "stricter wins": block > cloak > mask > flag.

### `Stricter`

Stricter returns the stricter of two actions.

### `Stage`

Stage is which side of the exchange a rule screens.

### `RuleType`

RuleType is the detector a rule runs.

### `SegmentsUntrusted`

Prompt-injection segment scopes.

### `MaxRules`

Limits enforced when a policy is saved.

### `CustomEntity`

CustomEntity is an organization-defined PII pattern.

### `Rule`

Rule is one detector plus what to do with its matches.

### `Rule.Exclude`

secrets: rule ids to skip (empty = all rules)

### `Policy`

Policy is a named, versioned, ordered rule set owned by one organization.

### `Policy.AllowUnscreenedVoice`

AllowUnscreenedVoice lets the voice surfaces that cannot be screened — Realtime sessions and calls, and file transcription, whose audio goes to the provider as recorded — serve keys this policy applies to. Off, they are refused (403 guardrail_policy_unsupported) rather than served past the policy. Text to speech is screened like any prompt either way.

### `PolicyVersion`

PolicyVersion is one immutable history entry.

### `PolicyVersion.AllowUnscreenedVoice`

AllowUnscreenedVoice is the version's Policy.AllowUnscreenedVoice.

### `ErrInvalid`

ErrInvalid wraps every policy validation failure; handlers render it 400.

### `Policy.Normalize`

Normalize fills defaults and validates the policy. It compiles every pattern, so a saved policy always compiles at request time.

### `Rule.actionFor`

actionFor is the effective action for an entity under this rule.

## presets.go

### `Preset`

Preset is a starting point an admin can edit ("a seed, not a lock").

### `Presets`

Presets are the built-in templates.

### `RuleTypeInfo`

RuleTypeInfo describes a rule type for the editor.

### `Meta`

Meta is the catalog the editor reads.

### `Service.Catalog`

Catalog returns the editor catalog.

## runtime.go

### `HeaderName`

Header values for X-Tokevo-Guardrail.

### `RefusalBody`

RefusalBody renders a block in the dialect's own error shape. The message names the policy, rule, entity and location — never the matched value.

### `UnavailableBody`

UnavailableBody is the fail-closed answer: an outage, not a content refusal.

### `Runtime`

Runtime is one organization's resolved guardrail for one request.

### `Runtime.AllowsUnscreenedVoice`

AllowsUnscreenedVoice reports whether a request whose audio cannot be screened (a Realtime session or call, a file transcription) may be served under rt: when no policy applies, when the platform enforces flag_only (which observes and never refuses), or when the applying policy allows it (Policy.AllowUnscreenedVoice).

### `InputResult`

InputResult is what the input stage decided.

### `InputResult.Unscreenable`

Unscreenable: the body is valid JSON that the forward accepts but the screen cannot read. The caller applies the organization's fail mode.

### `Runtime.Input`

Input screens a request body. A body that is not a JSON object is returned unchanged with no decision (the forward refuses those itself). One the forward would accept but the screen cannot read is recorded and marked Unscreenable.

### `Runtime.outputPlan`

outputPlan is nil when nothing on the way back needs screening.

### `EventMeta`

EventMeta is the request context recorded with every match.

### `entityTruncated`

Entities of the events that record content no rule could read.

### `Runtime.emitUnscreened`

emitUnscreened records content that was not (fully) screened.

### `sampleOf`

sampleOf is a matched value safe to store: secrets are never kept, other values are capped at 256 characters.

## secrets.go

### `gitleaksTOML`

The secret rules are gitleaks' default ruleset (MIT, vendored unmodified from the tag below — see rules/GITLEAKS_LICENSE) parsed by this package's own engine, plus Tokevo's additions in tokevoRules. Bumping the tag is an ordinary reviewed change; RulesetVersion is recorded on every event.

### `RulesetVersion`

RulesetVersion identifies the detection ruleset on events and in the UI.

### `secretRule.anchored`

anchored is the rule's regex with its lazy identifier prefix removed and anchored at the keyword: run once per keyword occurrence instead of being searched from every position (the prefix carries no capture group).

### `secretRule.wordStart`

wordStart: the original regex began with \b, which an anchored run at a substring start cannot see; it is checked by hand.

### `secretRule.wideWindow`

wideWindow: a multi-line rule whose whole match fits in a few lines.

### `secretRule.required`

required are lower-cased literals every match contains; a window without all of them cannot match and is skipped.

### `secretRule.tracker`

tracker follows the rule over a streamed answer; nil when its masked value always fits in the holdback.

### `secretEngine.always`

- `always      []int`: rules with no keywords: run over the whole text

### `secretEngine.searched`

- `searched    []int`: rules with a tracker that are not anchored at a keyword

### `secretEngine.kwRules`

- `kwRules     [][]int`: keyword index -> rule indexes

### `loadSecrets`

loadSecrets compiles the ruleset once per process.

### `SecretRuleCount`

SecretRuleCount is the number of secret rules loaded (for the catalog).

### `buildSecretEngine`

- `continue`: path-only allowlists do not apply to request text
- `continue`: path-only rules (file names) do not apply to request text

### `DefaultAPIKeyPrefix`

DefaultAPIKeyPrefix is the API key prefix when none is configured.

### `SetAPIKeyPrefix`

SetAPIKeyPrefix sets the deployment's API key prefix (API_KEY_PREFIX) for the tokevo-api-key rule. Call it while wiring, before the first request: the secret engine is built once, on first use.

### `tokevoRules`

tokevoRules are secrets gitleaks does not cover in request text. The Tokevo key rule follows the deployment's key prefix (auth mints prefix + "_" + hex).

### `startsAtKeyword`

startsAtKeyword reports whether every match of pattern must begin with a literal that itself begins with one of the rule's keywords — then the regex only ever needs to run anchored at keyword occurrences. It also reports whether the pattern opens with \b.

### `requiredLiterals`

requiredLiterals returns literals (3+ bytes, lower-cased) that every match of pattern contains — a cheap substring prefilter for the regex.

### `mustContain`

- `}`: values not listed above need no handling here

### `firstLiterals`

firstLiterals is the set of literal strings every match starts with.

- `if len(lits) == 1 && i+1 < len(re.Sub) && re.Sub[i+1].Op == syntax.OpLiteral && sub.Op == syntax.OpLiteral {`: a literal followed by more literal text: extend the prefix
- `}`: values not listed above need no handling here

### `secretEngine.detect`

detect returns every secret in text. lower is asciiLower(text).

- `end -= e.ac.lens[kw]`: anchored rules run from the keyword's start
- `curFrom, curTo := -1, -1`: Small windows around each keyword keep Go's regexp on its fast bounded backtracker; overlapping windows merge up to a cap and the hits are de-duplicated by absolute span.

### `keywordWindow`

keywordWindow is the slice of text a rule's regex runs over for one keyword occurrence ending at end: a bounded neighbourhood, widened back to a word boundary so a \b at the window edge is a real one.

### `reMaskTag`

reMaskTag is a tag this engine itself writes ([AWS_ACCESS_TOKEN], …): an answer that repeats a masked prompt must not be re-detected as a secret.

### `clampUTF8`

clampUTF8 moves i back to the start of a UTF-8 sequence.

### `clampUTF8End`

clampUTF8End moves i forward to the end of a UTF-8 sequence.

### `asciiLower`

asciiLower lowercases ASCII letters only, so byte offsets are preserved.

## service.go

### `PolicyTTL`

PolicyTTL bounds how long a policy change takes to reach every replica.

### `failureBackoff`

failureBackoff is how long a stale entry is served after a failed reload before the next attempt, so a database outage costs one load per backoff rather than one per request.

### `loadTimeout`

loadTimeout bounds one shared policy load. The load runs detached from the request that started it, so one caller giving up never fails the others.

### `Service`

Service owns guardrail policies, their per-request resolution and events.

### `Service.failClosed`

failClosed remembers each organization's last known fail mode apart from the policy cache, so invalidating a policy never turns a fail-closed organization open while its reload is failing.

### `Service.coldFailures`

coldFailures holds a failed first load (no entry to fall back on) for failureBackoff, so an outage costs one load per backoff, not one per request.

### `NewService`

NewService wires the service. cloakSecret empty disables cloak (rules that ask for it mask instead).

### `Service.CloakAvailable`

CloakAvailable reports whether stand-ins can be generated.

### `Service.Resolve`

Resolve returns the runtime for one request, or nil when no policy applies. The key's explicit binding wins and never falls back: a key bound to a disabled policy is screened by nothing.

### `Service.FailClosed`

FailClosed reports whether the organization refuses requests it could not screen. It reads the last fail mode this replica loaded or saved, which survives cache invalidation; an organization never loaded since the process started (and whose settings cannot be read now) is treated as open.

### `detached`

detached keeps the request's values but not its cancellation, bounded by loadTimeout, for loads shared through singleflight.

### `Service.platformSettings`

- `ps, at = &p.s, at.Add(failureBackoff-PolicyTTL)`: Keep the last known value; retry after the backoff.
- `ps = &PlatformSettings{Enforcement: EnforcementEnforce}`: No row until a platform admin saves one: the default is cached like a stored value, not re-read on every request.

### `Service.orgEntry`

- `kept := *e`: Keep serving the last known policy, and retry after the backoff rather than on every request.

### `Service.Invalidate`

Invalidate marks an organization's cached policy stale (after a write). The next request reloads it; the stale entry stays as the fallback if that reload fails, exactly as an expired entry does.

### `Service.Dropped`

Dropped is the number of events lost to a full buffer (counted, never blocking).

### `Service.ResolveErrors`

ResolveErrors counts policy lookups that failed.

### `Service.Start`

Start runs the event writer and the retention sweep.

### `Service.Stop`

Stop drains the buffer and stops.

### `Service.FlushForTest`

FlushForTest writes buffered events synchronously (tests and the sandbox).

### `Service.List`

List returns the organization's policies.

### `Service.Get`

Get returns one policy.

### `Service.Create`

Create validates and stores a new policy at version 1.

### `Service.Update`

Update replaces a policy's content when expectVersion is current.

### `Service.Delete`

Delete removes a policy (its bindings go with it).

### `Service.SetDefault`

SetDefault makes a policy the organization default (demoting the previous).

### `Service.History`

History lists a policy's versions, newest first.

### `Service.Revert`

Revert writes an old version's content as a new version.

### `Service.Bindings`

Bindings lists key → policy bindings.

### `Service.Bind`

Bind gives an API key its own policy.

### `Service.Unbind`

Unbind returns a key to the organization default.

### `Service.Settings`

Settings returns the organization's settings (defaults when unset).

### `Service.SaveSettings`

SaveSettings validates and stores settings; the cloak key version is kept.

### `Service.RotateCloakKey`

RotateCloakKey moves the organization to a new stand-in key.

### `Service.Platform`

Platform returns the platform-wide switch.

### `Service.SavePlatform`

SavePlatform sets the platform-wide switch.

### `Service.Events`

Events lists matches, newest first.

### `Service.Stats`

Stats summarizes the organization's events.

### `Service.MarkFalsePositive`

MarkFalsePositive marks or unmarks an event.

### `Service.OrgSummaries`

OrgSummaries is the platform overview (counts only).

### `Service.OrgSummary`

OrgSummary is one organization's platform summary.

### `TestResult`

TestResult is what the sandbox shows. Values are returned because the admin pasted them; nothing is recorded, forwarded or charged.

### `TestMatch`

TestMatch is a match with its value (sandbox only).

### `Service.Test`

Test runs a policy over sample input without any side effect.

### `MarshalRules`

MarshalRules is a helper for repositories storing rules as JSON.

## stream.go

block: end the stream the way the dialect already defines

### `holdback`

holdback is how many bytes of model text a stream keeps back per text channel. A match with a shorter maximum length is always whole before any of its bytes leave; longer ones are followed by trackers (live.go).

### `evalStep`

evalStep is how much new text a channel collects before it is screened again, so that a stream of tiny deltas is not screened once per delta. A channel that already holds more waits for a sixteenth of what it holds.

### `leftContext`

leftContext is how much text already sent stays available, because a value is often recognized by what stands before it.

### `maxHeld`

maxHeld is the most text an undecided match may hold back. It is twice the furthest any built-in rule looks (anchoredWindow), so only a customer pattern or an unbroken token without a maximum length gets there; what is held is then masked (or blocked) as if it had matched.

### `OutputPlan`

OutputPlan is what a forward applies to the answer: restore cloaked stand-ins and run the policy's output-stage rules.

### `OutputPlan.failClosed`

failClosed is the organization's fail mode, for answers that cannot be screened at all (see Unfilterable).

### `OutputPlan.onUnscreenable`

onUnscreenable records an answer (or a stream event) that is valid JSON but beyond what the parser reads.

### `OutputPlan.Unfilterable`

Unfilterable is asked when an answer cannot be screened: it is too large to hold, or in an encoding core cannot decode. An organization that fails open gets it relayed as is (refuse false); one that fails closed gets the dialect's 503 guardrail_unavailable instead.

### `OutputPlan.Active`

Active reports whether the plan changes or screens anything.

### `OutputPlan.rewriteText`

rewriteText restores stand-ins and applies output masks to complete text.

### `matchKey`

matchKey tells one finding from another within one text.

### `OutputPlan.recordNew`

recordNew records the matches that are not in known yet. A nil known means that the text was recorded before.

### `OutputPlan.rewriteJSONText`

rewriteJSONText screens a JSON text (a tool call's arguments) twice: as the text it is, like a non-streaming answer, because a name can identify the value beside it; then every string value on its own, decoded. Text that is not JSON is treated as plain text.

- `return js, nil`: a customer pattern matched the JSON syntax itself

### `insideJSON`

insideJSON fits replacements to JSON source: one never splits an escape sequence, and one for a bare number becomes a string.

- `const outside, inside, escape = 0, 1, 2`: escape: a sequence's later bytes

### `OutputPlan.Body`

Body filters a complete non-streaming answer. It returns the status and body to send; a block becomes the dialect's refusal.

### `OutputPlan.Stream`

Stream wraps the client writer of an event-stream answer.

### `textChan`

textChan is one stream of model text: a content block, a choice's field, an output item's part.

### `textChan.raw`

- `raw       string`: received, but may still end in the middle of a stand-in

### `textChan.text`

- `text      string`: restored: context already sent, then what is held back

### `textChan.sent`

- `sent      int`: bytes of text already sent

### `textChan.cutStart`

- `cutStart  bool`: the answer's beginning is no longer in text

### `textChan.screened`

- `screened  int`: len(text) when it was last screened

### `textChan.sum`

- `sum       hash.Hash`: of everything received, to recognize the text in summaries

### `textChan.field`

- `field string`: chat: the delta's field

### `textChan.meta`

- `meta  []byte`: responses: the event's own fields, without the text

### `toolChan.start`

- `start []byte`: held content_block_start event (messages)

### `toolChan.field`

- `field string`: chat: "function" or "custom"

### `streamFilter.chatHead`

chat: the latest chunk's id/created/model, for synthesized chunks

### `streamFilter.recorded`

recorded holds the texts whose matches were recorded: Responses repeats every text in up to four summary events.

### `streamFilter.Write`

- `return len(p), nil`: the rest of the upstream answer is metered, not sent

### `streamFilter.Close`

Close flushes anything still held (a stream that ended without its stop events). An unterminated tail (an upstream that ended without the last blank line) is screened as one final event, in order, not relayed raw.

### `parseEvent`

parseEvent splits an SSE event into its name and single data payload.

### `streamFilter.push`

push appends model text to a channel and returns what may be sent now. With final, everything that is held is decided and returned.

- `m := &Match{RuleID: open.rule.ID, RuleType: open.rule.Type, Entity: open.entity, Action: open.rule.Action,`: Nothing decides this match in time. Treat what is there as matched and leave out the rest of it.
- `m.Start = maxInt(m.Start, from)`: its beginning was already sent

### `beforeMatches`

beforeMatches moves cut back until no match with one of the actions lies across it.

### `textChan.trim`

trim drops the text before keep, but always leaves the text before the unsent part within the context limits.

### `streamFilter.flush`

flush decides and sends what a channel still holds.

### `streamFilter.emitTextDelta`

emitTextDelta writes a synthesized delta carrying out on channel k.

### `streamFilter.messages`

- `f.rewriteSummary(name, data, full, cb)`: a tool's result arrives whole in its start event
- `sname, sdata, _ := parseEvent(bytes.TrimRight(tc.start, "\r\n"))`: the whole input, if any, is in the start event

### `streamFilter.pushText`

pushText adds text to a channel and sends what is decided as its own delta.

### `streamFilter.chat`

- `for _, k := range f.order {`: Text of a field that this chunk does not continue goes out first: always when the choice ends, and when another field takes over (the answer after its reasoning).

### `startsText`

startsText reports whether a chunk carries text of any field.

### `streamFilter.chatDelta`

chatDelta screens one choice's delta: every text field is a channel of its own (content, refusal, a provider's reasoning field), tool arguments are held until the choice ends, and lists are screened as they come.

Text inside an object is removed. Such a field is a provider's own: `x-details.raw_output`, for one, repeats the model's raw text, tool calls included, in pieces no rule can judge.

### `responseTexts`

responseTexts are the event families that stream model text, and the field that repeats it whole in the family's done event.

### `responseInputs`

responseInputs are the families that stream a tool call's input, held until it is complete.

### `streamFilter.inputDone`

inputDone releases a tool call's input: one delta with all of it, then the done event.

### `eventFields`

eventFields is an event's own fields without its type, the text it carries and what belongs to that one event, for the deltas written in its place.

### `retyped`

retyped replaces the leading type of eventFields.

### `streamFilter.rewriteField`

rewriteField screens the complete text of one field. A text whose matches were recorded before is rewritten without recording them again.

### `streamFilter.rewriteSummary`

rewriteSummary rewrites the texts under n in an event that carries complete content: a done or completed event, which repeats what the deltas carried, or content that has no deltas. It reads the fields a non-streaming answer is screened by.

- `f.block()`: Text that only appears in a summary event (no deltas came first) can still match a block rule: end the stream rather than send the restored original.

### `OutputPlan.tools`

Set apart from the text rules: a policy with tool-call rules only must not hold text back.

### `OutputPlan.screenTool`

An allow match is not recorded. It is only the reason the rules below it were skipped.

### `streamFilter.refuseTool`

The Responses API repeats a call in several events. Each is screened, because the last one is what a client may act on, but a call is recorded once by its id.

### `streamFilter.calls`

The name of each Responses item. The event with the finished arguments does not have to repeat it.

### `streamFilter.openCalls`

Also read at `[DONE]`: a provider may end a stream without a finish reason, and a call without arguments has then already been announced.

## toolcall.go

### `Compiled.evaluateTool`

Flag goes on, allow and block stop. With FlagOnly a block still stops, so what is recorded is what would have happened.

### `compiledArgument.find`

strict is for allow rules: every value must match, and a repeated key counts each time, because clients disagree on which one wins. For the others one match is enough.

### `leaves`

A list of words is also joined, so `["rm","-rf"]` is found by a pattern for `rm -rf`. Not for allow, where each word must match by itself.

### `itemToolCall`

One reader for Messages blocks and Responses items. A built-in Responses tool has no name, so its type stands in for it.
