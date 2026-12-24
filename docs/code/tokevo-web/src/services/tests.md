# tokevo-web/src/services: tests

## api-key-binding-service.test.ts

### `fetchJsonWithAuth`

Capture fetchJsonWithAuth so the URL, the method and the BODY are assertable without a network. Mock before importing the service.

### `apiKeyService.bindApiKey`

A BINDING IS PERMANENT: it decides which organization pays for every future request the key makes. These tests exist because the defect of letting the backend infer "the caller's active org" — is invisible to any test that only checks the call happened.

- `await apiKeyService.bindApiKey("key_1");`: The backend then resolves the caller's active org itself and refuses with `organization_required` when that is ambiguous. Callers who KNOW which organization they mean must say so — see api-keys-tab.

## billing-service.test.ts

The acting-organization assertion

The account's purchase history

### `fetchWithAuth`

Mock the shared client so the URL, the method and the body are assertable without a network. Mock before importing the service.

### `jsonResponse`

jsonResponse builds a response with NO acting-organization header, which is the shape a gateway that predates D2 produces. It is the default on purpose: every test that does not care about the assertion is therefore also a test that an absent one changes nothing.

### `actingOrg`

actingOrg builds the header the gateway sets on `/v1/billing/*`.

### `billingService`

- `fetchWithAuth.mockResolvedValue(`: The body is what the backend keys on; the header is what every Stripe-shaped SDK and intermediary expects, so a proxy that retries on our behalf carries it too.
- `fetchWithAuth.mockResolvedValue(`: The org this client believes it is acting as is a CLAIM to check the answer against, never a request parameter: a caller-selectable payer is a spoof (PB-5), and the gateway resolves the subject from the delegation identity regardless.
- `fetchWithAuth.mockResolvedValue(jsonResponse(200, {}));`: A relative URL resolves against the SPA origin and returns index.html, not JSON — the bug this guards against.

### `the acting-organization assertion`

- `fetchWithAuth.mockResolvedValue(`: A response about another tenant is not a degraded answer to our question, it is a confident answer to a different one — and a balance or a purchase history painted onto a screen labelled with the wrong org is actionable and wrong.
- `fetchWithAuth.mockResolvedValue(jsonResponse(200, { available: "1" }));`: FAIL-SOFT ON ABSENCE. An older gateway does not send it, and a deployment that does not expose it cross-origin cannot be read by this app at all. Failing closed there would take the billing screen out for every such deployment — including the org trying to find out why its requests are being refused.
- `for (const value of ["", "  ", "org_00ff", "12.5", "-1", "9007199254740993"]) {`: PRESENT-AND-GARBAGE IS NOT SILENCE. Silence means nobody told us — an older gateway, or a header this origin cannot read — and this app has always worked without being told. A malformed value means the one channel that carries this fact is malfunctioning, which is the moment it is least trustworthy, not the moment to assume the answer is ours. Reading it as absence would let the exact cross-tenant body this check exists to catch through.

  An id past 2^53 is in the list because `Number` cannot compare it for equality — two different organizations could round to one value.
- `fetchWithAuth.mockResolvedValue(`: A caller that MUTATES has to tell "the backend refused, so nothing was created" from "a purchase exists for a tenant nobody can name". Neither is derivable from the error without these.
- `fetchWithAuth.mockResolvedValue(`: A 402 answered for another organization is still an answer to a question this client did not ask; rendering it would tell a funded customer they have no credit. And the body travels so a purchase created for the wrong tenant can still be named to support.

### `listDeposits`

- `fetchWithAuth.mockResolvedValue(`: Dropping both halves is not the safe fallback it looks like: the caller believes it is asking for page four and is handed page one, so rows repeat — and a repeated row in a payment history is indistinguishable from the double charge somebody opened this screen to check for. The service answers 422 to half a keyset; this refuses before the request.
- `await expect(`: An empty string is half a cursor too, not an absent one.
- `for (const bad of [`: THE EMPTY LIST IS THE DANGEROUS VALUE HERE. A shape-tolerant reader turns a 2xx carrying `null` or `{"deposits": null}` into zero rows, and zero rows presented as the account's own answer tells a customer hunting a missing payment that it never happened. A throw routes it where a 503 goes: the honest banner and the labelled local-record fallback.
- `{ deposits: [] },`: `page_size` is required by the contract; a page without one is not a page from the billing service, and inventing a value would let it pass as an authoritative empty history.
- `{ deposits: [], page_size: 25, next: { before: "  ", before_id: "dep_1" } },`: Whitespace is half a cursor too: `listDeposits` trims before deciding "both or neither", so accepting it here would silently restart from the newest page on the follow-up request.
- `fetchWithAuth.mockResolvedValue(`: The distinction only means something if "no purchases" still gets through when the service actually says it.
- `fetchWithAuth.mockResolvedValue(`: A purchase history is the surface where a cross-tenant answer is least obviously wrong and most damaging: it looks exactly like a history.

### `getConfig payment capability`

- `fetchWithAuth.mockResolvedValue(jsonResponse(200, { ...base, default_provider: "", providers: {} }, actingO...`: The billing service mounts no purchase surface (GET /deposits is a 404) exactly when it has no provider, and says so with an empty map.
- `fetchWithAuth.mockResolvedValue(jsonResponse(200, base));`: A legacy Checkout-mode service needs no publishable key, so an absent key there says nothing about whether purchases exist.

### `refusalFrom`

- `const err = refusalFrom(402, {`: The remedy travels WITH the refusal. Dropping these because the envelope happened to nest them delivered a 402 to the customer carrying the reason and not the one link that fixes it.
- `const stated = refusalFrom(402, {`: A retry-after IMPLIES retryable; an explicit `retryable` STATES it. A 402 that carries both a retry-after and `retryable: false` is saying "later, but not by repeating this" — inferring the opposite invites a retry loop against a wallet that has no funds.
- `const err = refusalFrom(503, {`: Reading only one of the two shapes would degrade every differentiated refusal into an opaque failure with no code to act on.

### `checkoutRedirectTarget`

- `expect(checkoutRedirectTarget("https://checkout.stripe.com/c/pay/cs_1", "", "stripe")).toBe(`: Stripe's default origin admits a Stripe URL, but never an Airwallex hand-back (Airwallex's defaults are empty — fail closed).
- `expect(checkoutRedirectTarget("https://checkout.airwallex.com/pay/int_1", "https://checkout.airwallex.com",...`: A bare configured entry applies to Stripe (compatibility) but never to Airwallex, whose origins are Q3-gated and must be named for it explicitly.
- `const both = "stripe=https://checkout.stripe.com,airwallex=https://checkout.airwallex.com";`: A dual-provider deployment naming both origins: neither provider's URL may open on the other's origin.
- `expect(checkoutRedirectTarget("http://localhost:12112/pay/int_1", "airwallex=http://localhost:12112", "airw...`: Loopback http fakes are scoped the same way.
- `expect(checkoutRedirectTarget("https://checkout.airwallex.com/pay/int_1", both)).toBe("https://checkout.air...`: A caller that does not know the provider sees every entry (legacy).
- `for (const bad of [`: This is a TOP-LEVEL NAVIGATION away from an authenticated origin. A `javascript:` URL would execute in this page; a `data:` URL would render attacker markup under a trusted URL bar; `http:` would carry a payment session in plaintext. "The backend sent it" is provenance, not an invariant.
- `for (const bad of [`: Scheme-only checking still leaves an OPEN REDIRECT: one wrong response sends a customer straight from the billing screen to a phishing payment page, wearing the credibility of the click that got them there.

### `canonicalAmount`

- `for (const spelling of ["25", "25.0", "25.00", " 25.000 ", "025.00"]) {`: "25" typed by hand and "25.00" from a preset are the same purchase. Keying idempotency on the raw string made a retry through the other control mint a new key — and charge twice.
- `for (const raw of ["", "abc", "-5", "1e3", "25,00"]) {`: Not a validator. An unparseable amount is refused by the form and by the backend; silently rewriting it here would change what the customer typed.

### `newClientOperationKey`

- `const keys = new Set(Array.from({ length: 32 }, () => newClientOperationKey()));`: One key per INTENT: the caller holds it across retries, so the same key replays the same purchase. A key minted per REQUEST would defeat that.
- `vi.stubGlobal("crypto", {});`: The fallback is for an insecure origin and for the node test env, where `crypto.randomUUID` is undefined. `globalThis.crypto` is a getter-only property in node, so the API is stubbed rather than the whole namespace.

### `checkoutRedirectTarget — the loopback http: exception`

- `const LOOPBACK = "http://localhost:12111/pay/cs_test_1";`: The rule: `http:` is accepted ONLY for a loopback origin that is EXPLICITLY in TOKEVO_CHECKOUT_ORIGINS. A production build — empty list, or the real provider — refuses every http: target exactly as before.
- `expect(checkoutRedirectTarget("https://checkout.stripe.com/c/pay/cs_1", "")).toBe(`: …and the https default still works with the empty list.
- `expect(checkoutRedirectTarget("http://localhost:3001/pay/x", "http://localhost:12111")).toBeNull();`: A different loopback PORT is a different origin, and is not admitted.
- `for (const [bad, list] of [`: The operator can widen the list, but cannot use it to send a payment session in plaintext across a wire.

## byok-service.test.ts

### `byok service requests`

- `expect(notify).not.toHaveBeenCalled();`: A probe writes nothing, so the admin cache is not invalidated.

### `byok service errors`

- `fetchWithAuth.mockResolvedValue(respond(503, { error: { type: "byok_key_unavailable", message: "no key" } }));`: The inference envelope's object form is read, not stringified.

## capture-download.test.ts

### `isServedLink`

- `expect(isServedLink("v1/admin/users")).toBe(false);`: Another v1 endpoint is not a capture download, even same-origin.

## capture-service.test.ts

### `capture service requests`

- `fetchJson.mockResolvedValue({ data: { deleted: 4 } });`: An agent's purge names its backing principal.
- `expect(p.has("max_tokens")).toBe(false);`: A zero cap is "no cap", so it is not sent.

## insights-service.test.ts

### `query`

- `filters: { provider: "openai", agentId: "codex", teamId: "999", userId: "999", model: "opus-5" },`: Stale usage-only filters and an attempt to widen the audience: none may travel.

### `reads the caller's own sessions from the member mount, never sending a user id`

- `const identity = { userId: "92867f7d-cb32-4918-9b40-b00ccbaf24b6", organizationId: 42 };`: The signed-in identity carries the OIDC subject, a UUID; core's user_id filter is numeric and answers 400 to it, so the scope must come from the server, not from a pinned filter.
- `expect(source.members).toBeUndefined();`: The member mount has no roster, series or advanced insights.

### `reads a team through the admin surface pinned to the team`

- `expect(url().searchParams.get("team_id")).toBe("7");`: The pin wins over the stale team filter in the view state.

### `always uses the admin surface for the organization and pins a member for the member page`

- `expect(url().searchParams.get("user_id")).toBe("999");`: The organization view honours a member narrowing from the view state.

## mcp-service.test.ts

### `binds approval to the chosen organization`

- `await expect(mcpService.decide(request, 43, true, ["tokevo.usage.read"], configuration)).rejects.toThrow("I...`: The configuration must be the chosen organization's.
- `const pinned = parseMcpAuthorization(query().toString())!;`: A client that named an organization cannot be approved for another.

## provider-setup-service.test.ts

### `server`

The parts of the admin API the service uses, with the list's real default page of 20.

## usage-limits-service.test.ts

### `preserves exact amounts and advanced filters across standard review`

- `expect(`: Only a fixed duration uses window_seconds and shows its input, so only then is an out-of-range value refused; on a calendar kind a leftover value is replaced by the default rather than sent.
