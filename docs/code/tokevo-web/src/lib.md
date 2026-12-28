# tokevo-web/src/lib

## admin-route-guard.ts

### `accessAfterFailure`

What a failed account read means for the page on screen. Only 401 and 403 refuse the account; anything else keeps an earlier positive answer for the same person, so that a short outage does not throw away an open form.

### `GuardLocation`

Where the guard was asked to go: the router's location for the route.

### `requireSignedInBeforeLoad`

Sends a signed-out visitor to sign in, carrying the page they asked for so that signing in returns them to it.

### `requireOrgPermissionBeforeLoad`

- `requireSignedInBeforeLoad({ location });`: A signed-out visitor has no permissions to judge, so sign-in comes before any permission notice.
- `await Promise.all([`: Independent reads, so in parallel: awaiting one before starting the other put a full round trip in front of every guarded page's first render.
- `if (access.lastError || (!active && organizationsError)) throw new Error("Your permissions could not be loa...`: An answer that never came is not a refusal: the error page offers a retry.

### `requirePeopleBeforeLoad`

People (teams, members, invitations) is the member-readable directory. Usage columns and administration are gated separately inside the page.

### `requireCustomerRouteBeforeLoad`

/admin/organization holds both member-readable and administrator pages. Authorize the destination, rather than requiring org administration everywhere.

- `if (path === "/admin/organization/providers") return;`: Providers (BYOK) is readable by every member: without org.providers.manage the page shows which models the organization's keys serve and nothing else, and the gateway authorizes each management call.
- `if (path === "/admin/organization/mcp") return;`: MCP is every member's: their own connections (an old consent link forwards to the standalone /mcp/authorize). The organization switch, organization tokens and organization activity show only for org.admin, and auth authorizes each call.
- `if (path === "/admin/organization/guardrails" || path.startsWith("/admin/organization/guardrails/")) return;`: Guardrails (/admin/organization/guardrails and its policy editor) gate in the page, like data capture: the page's access check fails closed against the active organization's org.admin and the feature switch, and a cold deep link is not bounced before the permission store has loaded.
- `}`: Anything else under /admin is not a page of this application: the platform console lives at its own origin and the legacy /admin/members, /admin/models and /admin/platform trees are gone. Let the router answer not-found for every caller rather than sending a member to a permission notice about a page that does not exist while an admin sees "Not Found".

## api-origin.ts

### `apiOrigin`

apiOrigin resolves the API base to an absolute URL with a trailing slash.

TOKEVO_API_BASE_URL is a build-time define and is legitimately relative on some deployments ("/" where nginx proxies the API same-origin), so it is resolved against the page — and against a placeholder when there is no page, so pure presenters stay callable from node-environment tests.

Anything shown to a user as "the API URL" must come from here rather than from a literal: the create-key dialog once printed the production origin on every deployment, so a key minted on dev came with an example command that sent it to production.

### `apiUrl`

apiUrl joins a path onto apiOrigin() without doubling or dropping the slash, so callers can write apiUrl("v1/models") or apiUrl("/v1/models") alike.

## boot-prefetch.ts

Workspace pages read the organization list, the RBAC snapshot and the active organization's feature switches before they can render anything scoped. Left to the components, those reads start only once the route's code has downloaded and rendered, and the organization list waited for the profile read as well: three round trips in a row before Home could show its first organization-scoped block. Started here — while the route chunks download — they are in flight a round trip or more earlier, and the stores' own single-flighting makes the components' later calls join them.

Nothing here decides access. Every read is the same request the page would make, under the same session, authorized by the gateway as before; the root's profile check and the post-login bootstrap are untouched.

### `EXPIRY_MARGIN_MS`

A token this close to expiry is refreshed at boot (auth-store), so a read started now would race the refresh; the components' own reads follow it.

### `prefetchSignedInWorkspace`

Starts the signed-in workspace's first reads; returns whether it did.

## cli-approval.ts

### `approvalOrganization`

A browser's active organization is deliberately not an approval input.

## cli-command.ts

### `BAND_HOSTS`

The CLI ships as one binary under three names — `tokevo` (prod), `tokevo-dev` and `tokevo-stag` — each bound to its own API host and its own ~/.tokevo-\<band> config dir (tokevo-cli/src/band.rs). Every command the web app tells a user to type must therefore name the binary that talks to THIS deployment: a staging page that says `tokevo auth` sends the user to the prod binary, whose config dir and default endpoint are prod's.

The band is read off the deployment's API origin, the same way the CLI maps a URL back to a band, so the two can never disagree. Anything that is not a known band host (a custom gateway, a local stack) is the plain `tokevo` binary pointed at that host with --api-url.

### `cliCommandName`

The CLI binary name for a deployment, from its API origin (defaults to this page's).

### `useCliCommand`

The deployment's own name from `/v1/auth-config`, or the usual one. `custom` is null when there is none. Use it only where the install command is shown as well: elsewhere the reader may not have the name, and `tokevo` always works.

## external-redirect.ts

### `isAllowedExternalRedirect`

Loopback-redirect validation for the CLI approval page, which wakes a waiting `tokevo auth` on this computer. No token is ever sent to such an address.

Only plain-HTTP loopback origins with an explicit port qualify — the shape a local CLI listener uses. Parsing with URL (instead of a regex) closes the userinfo bypass where `http://localhost:1234@evil.com` reads as host `evil.com` with userinfo `localhost:1234`.

## legacy-redirects.ts

### `MOVED`

Every address this app has moved, in one place. A target without a query keeps the visitor's own query and hash.

### `legacyRedirect`

Where an old address lands today, or null for an address that has not moved.

## mcp-consent-redirect.ts

### `mcpConsentRedirect`

mcpConsentRedirect returns where an old MCP consent link (/settings/integrations/mcp?client_id=… or /admin/organization/mcp?client_id=…) now lands: the standalone consent page with the query string byte for byte. The raw string is kept because the router's parsed search would turn a numeric-looking OAuth state into a number. Null when the link carries no authorization request.

### `loginReturnTarget`

loginReturnTarget is where the login gate sends a signed-out visitor back to. The MCP consent page always returns to its whole link: its query belongs to the OAuth client, so a `redirect` key in it is the client's parameter, never a return target. Elsewhere an internal `redirect` wins.

## organization-welcome-memory.ts

### `STORAGE_KEY`

Remembers, per user on this device, that the post-login organization popup has been answered. The active organization itself is remembered by auth and restored by the login bootstrap, so a returning user lands in it directly and changes it from the organization switcher. Kept outside auth-storage so signing out does not forget it.

### `rememberOrganizationWelcome`

- `}`: Storage unavailable (private mode, quota): the popup shows again next login.

## payment-adapter-airwallex.tsx

The Airwallex adapter: @airwallex/components-sdk and its drop-in element.

Everything Airwallex-specific lives here. The SDK is initialised ONCE per environment with `init({ env, enabledElements: ['payments'] })`; the `env` is the ONLY thing the config route publishes for this provider, because the credential the drop-in uses is the per-intent / per-customer client secret the billing service hands back. A payment mounts the drop-in in `payment` mode against the intent; a card setup mounts it in `recurring` mode against the CUSTOMER's client secret and resolves the consent id from the SDK's `success` event; a hosted purchase is launched by the SDK from the intent id and client secret, because Airwallex mints no URL.

The SDK's event payload shapes are pinned in payment-adapter-airwallex.test.ts against synthetic fixtures; real sandbox tests verify the provider behavior.

### `AirwallexEnv`

AirwallexEnv is what `providers.airwallex.env` may say.

### `SuccessDetail`

SuccessDetail is the slice of the SDK's `success` event this adapter reads.

### `ErrorDetail`

ErrorDetail is the slice of the SDK's `error` event this adapter reads.

### `DropInLike`

DropInLike is the part of the SDK's drop-in element this adapter drives. It is an interface rather than the SDK's own type so a test can hand the form a fake element and drive its events.

### `Sdk`

Sdk is the surface of @airwallex/components-sdk this adapter uses; injectable for tests.

### `AirwallexHandle.success`

The first `success` the element emits, however it was triggered.

### `realSdk`

- `init: async (options) => {`: `InitResult.payments` is the SDK's `Payment.Airwallex` surface, whose `redirectToCheckout(HostPaymentPage)` is what `Payments` declares; the two interfaces here are its subset.

### `CancelledError`

successOf wires a one-shot promise to an element's `success` and `error` events. An `error` that arrives BEFORE any success is the answer: the drop-in reports issuer declines and validation failures through it. Rejections carry the SDK's message so the screen can show the provider's words.

### `successOf`

- `element.on("cancel", () => reject(new CancelledError()));`: A cancelled challenge or consent is an answer too: the wait ends, the caller reports it, and the deposit's own re-read says what is true.

### `dropInOptions`

- `showConfirmButton: true,`: The drop-in carries its own confirm button in recurring mode; the caller waits for `success` (see `providerConfirms` on the handle).
- `recurringOptions: { next_triggered_by: "merchant", merchant_trigger_reason: "unscheduled", currency: props....`: The consent-only flow uses recurringOptions. payment_consent selects the newer PaymentIntent-based flow, which requires an intent_id.
- `showConfirmButton: false,`: The screen's own Pay button confirms through `element.confirm()`.
- `savedPaymentMethod: { displayMode: "never", saveMode: "disable" },`: Card saving is a separate verified-consent setup flow in Tokevo.

### `navigateTo`

navigateTo is the top-level navigation launchHosted performs when the SDK hands back a URL instead of going itself.

### `redirectTargetFor`

redirectTargetFor validates a hosted-page URL the SDK hands back against the Airwallex origin allow-list.

### `ensureInit`

- `if (initPromise !== attempt) {`: Only the CURRENT attempt publishes its payments surface and resolves: a slower attempt for another environment, superseded by a later `load`, REJECTS its awaiters rather than letting them proceed against the newer environment's SDK surface with their own intent (the failure path applies the same guard).
- `if (initPromise === attempt) {`: A failed initialisation is NOT cached: the next ask retries, so a transient SDK or network failure does not disable Airwallex until reload.

### `AirwallexCardForm`

- `return;`: `load` was not awaited before mounting; the placeholder below says so.
- `el.mount(container.current);`: The SDK creates its event target during mount. Listeners registered beforehand are discarded, leaving the form permanently unready.
- `success.catch(() => undefined);`: The rejection is observed by the confirm path; an unobserved one here must not surface as an unhandled rejection.

### `confirmSetup`

- `try {`: Recurring mode: the drop-in's own button verifies the consent; the `success` event names it, and the consent id IS the chargeable handle the billing service stores.

### `confirmPayment`

- `const intent = await form.element.confirm({});`: `confirm()` resolves when the SDK has confirmed the intent — including a 3DS challenge it ran inside the element — and rejects on a decline.

### `handleNextAction`

- `if (!initPromise) return { error: "The Airwallex SDK is not loaded." };`: A service-confirmed saved-card charge the issuer parked in REQUIRES_CUSTOMER_ACTION: the drop-in is re-mounted for the intent in an overlay so the customer can complete the challenge, and the intent's `success` event is the answer. The overlay is torn down either way.
- `return { error: "The billing service returned no payment intent to complete the card check for." };`: Validated here, as launchHosted validates its launch: a response with no intent to challenge is the billing service's refusal to report, not an opaque SDK error inside the overlay.
- `const close = document.createElement("button");`: A visible way out: closing the challenge settles the wait as a cancellation, so nothing is left pending behind an overlay.
- `let cancelChallenge: (() => void) | null = null;`: The way out is armed BEFORE any SDK work is awaited, and raced against the element's creation as well as the challenge itself: a hung SDK call must not leave the overlay inescapable.
- `creating.then((late) => { if (wasCancelled) late.destroy(); }, () => undefined);`: An element that arrives after the customer left is torn down on arrival.

### `launchHosted`

- `const handed = payments.redirectToCheckout({`: The SDK normally performs the navigation itself; its signature also allows it to hand back the hosted page's URL (`void | string`), in which case the browser is sent there here — "launched" is only ever reported once the navigation has been issued. The return URLs are ours (billingReturnUrl), so the landing is the same code path as every other leg. `failUrl` is deliberately NOT set: Airwallex advises against it and the intent stays payable at the provider until it is cancelled.
- `const target = redirectTarget(handed);`: VALIDATED like every other hosted URL this app opens (the Stripe and stub adapters route through the same check): parsed, https or a configured loopback, origin on the allow-list. Airwallex's default origins are deliberately empty, so this fails closed until TOKEVO_CHECKOUT_ORIGINS names the origin.

## payment-adapter-stripe.tsx

The Stripe adapter: Stripe.js and the Payment Element.

Everything Stripe-specific lives here so the billing screen can be written — and tested — against the interface in payment-adapter.ts. `redirect: "if_required"` everywhere: a card that needs no redirect settles in place and the caller navigates to the return URL itself; one that does redirect comes back to the same URL, so the return leg is one code path either way.

### `intentIdFromClientSecret`

intentIdFromClientSecret recovers `pi_…` / `seti_…` from a Stripe client secret, whose shape is `<intent id>_secret_<random>`. Answers "" for anything else rather than guessing at a prefix. Stripe-specific: an Airwallex client secret is opaque, which is why `IntentRef` carries the id separately.

### `stripePromise`

Stripe.js is loaded ONCE, with the deployment's publishable key, and the promise is shared by every form that mounts afterwards. `Elements` accepts the promise directly, so a form can mount before the script has finished arriving.

### `StripeCardForm`

- `return (`: `load` was not awaited before mounting. Saying so beats a blank box.
- `return (`: `options.clientSecret` cannot change after mount, so the group is KEYED on it — a new intent gets a new Elements instance rather than a warning.

### `load`

- `stripePromise = null;`: No key, no Stripe.js — and no failure either: a checkout-only deployment launches a server-minted URL and never mounts the Payment Element. The card form says so if it is ever asked to mount, and a confirm refuses.

### `confirmSetup`

- `const pm = setupIntent?.payment_method;`: The payment method is what the caller waits for in the saved-card list.

### `launchHosted`

- `const target = checkoutRedirectTarget(launch.url, undefined, "stripe");`: A REDIRECT, not a fetch: the customer must see Stripe's own origin in the address bar before typing a card number. The URL is VALIDATED first — "the backend sent it" is provenance, not an invariant.

## payment-adapter-stub.tsx

The DEV/CI adapter. It is compiled in only when `TOKEVO_STRIPE_ADAPTER=stub` (see getPaymentAdapter) and talks to the fake provider the local stack runs for its provider:

```text
stripe    (ee/devtools/fakestripe)
  POST <fake>/v1/payment_methods          form-encoded, `type=card&card[number]=…`
                                          → {"id": "pm_…"}
  POST <fake>/_control/confirm?intent=<pi_|seti_>&payment_method=<pm_>
                                          → succeeds the intent, emits the webhook
airwallex (ee/devtools/fakeairwallex)
  POST <fake>/_control/pay?intent=<int_>&card=<number>
                                          → settles the intent, emits the webhook
  POST <fake>/_control/verify?consent=<cst_>&card=<number>
                                          → verifies the consent; the consent id
                                            IS the saved card's provider id
```

Everything a real card would do in a 3DS modal, the fake does on that call. What it produces is the SAME result shapes as the real adapters, so the billing screen cannot tell them apart — which is the point.

### `isStubHandle`

isStubHandle: minted by THIS provider's stub — a stale form from the other fake is refused.

### `StubCardForm`

StubCardForm is a plain card form. No iframe, no SDK — three inputs with stable test ids so the browser e2e can type into them.

- `const latest = useRef(card);`: The handle reads the LATEST values through a ref, so the caller can keep one handle for the life of the form instead of being handed a new one on every keystroke.

### `createStubPaymentAdapter`

createStubPaymentAdapter builds the stub for ONE provider against its fake's base URL.

`fetchImpl` is injectable so the contract — which URLs, which encoding, which result shapes — is unit-testable without a server. The default is the browser's fetch.

### `createPaymentMethod`

createPaymentMethod mints a `pm_…` from the card, Stripe-shaped.

### `stripeConfirm`

stripeConfirm succeeds an intent, optionally naming the card that paid it.

### `confirmSetup`

- `return { payment_method_id: ref.intentId };`: The consent id IS the saved card's provider id.

### `launchHosted`

- `if (!launch.intent_id) return { error: "The billing service returned no intent to launch the hosted page fr...`: The fake's /pay/\<intent> page stands in for Airwallex's hosted page. It is a loopback http origin, so it must be allow-listed verbatim in TOKEVO_CHECKOUT_ORIGINS exactly as fakestripe's is.

## payment-adapter.ts

The card-entry seam.

The billing screen never talks to a payment provider's SDK directly. It talks to ONE interface, `PaymentAdapter`, which has three implementations:

```text
stripe    — Stripe.js + react-stripe-js. The Payment Element mounts inside
            this app; confirmation goes through `stripe.confirmPayment` /
            `stripe.confirmSetup` with `redirect: "if_required"`.
airwallex — @airwallex/components-sdk. The drop-in element mounts inside
            this app against the intent's (or the customer's) client
            secret; a hosted purchase is launched by the SDK itself from the
            intent id and client secret, because Airwallex mints no URL.
stub      — dev/CI only. A plain card form whose "confirm" is a call to the
            fake provider the local stack runs (fakestripe or
            fakeairwallex), producing the SAME result shapes. It is compiled
            in ONLY by a build that set `TOKEVO_STRIPE_ADAPTER=stub`.
```

WHICH ADAPTER IS CHOSEN BY THE SERVICE'S ANSWER, never by this build's belief about the deployment: a purchase's adapter is the deposit response's `provider`, a card setup's is the setup response's, and the config route's `providers` map supplies each adapter's client configuration (MP-11). The types live here, in one place, so the implementations cannot drift apart without the compiler noticing.

### `PaymentProvider`

PaymentProvider is the service's vocabulary for `provider` (MP-2).

### `isPaymentProvider`

isPaymentProvider narrows a wire string; anything else is refused by callers.

### `IntentRef`

IntentRef names the provider object a form confirms against: the intent (or consent) and its client secret, with the provider that minted them and the currency the drop-in needs at mount. Airwallex client secrets are OPAQUE, so the intent id travels beside the secret rather than being recovered from it. `customerId` is set for an Airwallex card setup, whose drop-in mounts in recurring mode against the CUSTOMER's secret.

### `NextActionInput`

NextActionInput is what finishes a service-confirmed intent parked in 3DS.

### `CardFormHandle`

CardFormHandle is what a mounted card form hands back once it can be confirmed. It is OPAQUE to callers: each adapter extends it with whatever it needs, and a handle is only meaningful to the adapter that minted it. `adapter` is there so the wrong pairing is refused with a message rather than a TypeError. `providerConfirms` says the provider's own UI carries the confirm button (the Airwallex drop-in in recurring mode), so the caller hides its own and waits for the provider instead.

### `CardFormProps.mode`

Which kind of object the form confirms: a payment or a card setup.

### `CardFormProps.onReady`

Called with a handle once the form can be confirmed, and with null while it is mounting or after it unmounts. Callers gate their confirm button on it being non-null.

### `ConfirmSetupResult`

ConfirmSetupResult: the card was saved, or why it was not.

### `ConfirmPaymentResult`

ConfirmPaymentResult carries the PROVIDER'S status word, not a verdict.

"succeeded" from the browser is a hint, never the fact: the billing service learns the outcome from the provider's webhook, and the screen learns it by re-reading the deposit. Callers navigate to `?deposit=<id>` on any non-error result and let the return leg decide what to say.

### `HostedLaunch`

HostedLaunch is the service's `hosted_launch`: either a server-minted URL (Stripe) or the intent id and client secret the browser launches the provider's hosted page from itself (Airwallex).

### `LaunchResult`

LaunchResult: the browser is on its way, or why it was not sent.

### `PaymentAdapter.provider`

The provider this adapter drives; a stub is built per provider.

### `PaymentAdapter.load`

load makes the adapter ready for `CardForm` to mount, from the client configuration the config route published for its provider (Stripe's `publishable_key`, Airwallex's `env`) — never from this build. Idempotent.

### `PaymentAdapter.CardForm`

The card-entry UI. Mount it with the intent's reference.

### `PaymentAdapter.confirmSetup`

Confirm a card setup with the card in `form`; answers the provider's card id.

### `PaymentAdapter.confirmPayment`

Confirm a payment with the card in `form`.

### `PaymentAdapter.handleNextAction`

handleNextAction finishes a payment the SERVICE already confirmed with a saved card and the issuer parked in `requires_action` (3DS). The deposit response says so with `requires_action: true`.

### `PaymentAdapter.launchHosted`

launchHosted sends the browser to the provider's hosted page for a checkout-mode purchase: Stripe's from a validated server-minted URL, Airwallex's through its SDK from the intent id and client secret.

### `billingReturnUrl`

billingReturnUrl is where the provider sends the browser back after a redirect-based confirmation, and where this app navigates itself after an in-place one — the SAME URL either way, so the return leg is one code path.

The id is a POINTER the landing re-reads under the active organization's scope (see `checkoutLanding`); nothing about the outcome travels in it.

### `FakeProviderUrls`

FakeProviderUrls are the stub's targets, one per provider.

### `selectPaymentAdapter`

selectPaymentAdapter is the selection rule, as a pure function.

"stub" ONLY when the build named it; anything else — including an unset define, a typo, or an operator who thought "fake" would work — is the real adapter for the provider. Failing towards the real SDK is the safe direction: the worst case is a dev stack that tries to load js.stripe.com, which is visible immediately, where a production build that silently took the stub would confirm purchases against nothing.

### `getPaymentAdapter`

getPaymentAdapter is the build's adapter for one provider, created once.

The comparison is against a Vite define, which the bundler replaces with a string literal, so in a production build (`TOKEVO_STRIPE_ADAPTER` unset → "real") the stub branch is `"real" === "stub"` — constant false — and the stub module behind it is unreferenced and dropped. A build made with the stub is a build made deliberately, by setting the variable.

### `PaymentAdapterRegistry`

PaymentAdapterRegistry hands the screen a LOADED adapter for whichever provider a service response named, loading each at most once from the config route's `providers` map. A provider the deployment did not publish is refused: the browser cannot drive a provider it has no client configuration for, and inventing one would be guessing at a credential.

### `PaymentAdapterRegistry.get`

The adapter for `provider`, loaded. Rejects when the deployment has no such provider.

### `PaymentAdapterRegistry.loaded`

The adapter for `provider` if it has finished loading; null otherwise.

### `PaymentAdapterRegistry.providers`

The providers the deployment published.

### `get`

- `loads.delete(provider);`: A failed load is retried on the next ask rather than cached forever.

## post-login.ts

### `completedRestored`

True when the completed state above was adopted from memory rather than run.

### `BootstrapResult.organizations`

Only for a caller that passed knownOrganizations: the memberships as the bootstrap left them, when it changed no selection, so the caller can keep them instead of reading the list again. Absent means "read it again".

### `BootstrapOptions.knownOrganizations`

The caller's memberships as just read from GET /v1/me/organizations, when the caller already holds them; saves re-reading the same list first.

### `BOOTSTRAP_MEMORY_KEY`

Completed bootstraps are remembered per identity for a short window so a reload, a second tab or a token refresh does not replay the whole post-login sequence (an organization read, POST /v1/me/bootstrap and two more reads). The window matches core's login-history de-duplication window (persondirectory.DedupeWindow, 30 minutes): a bootstrap skipped inside it would have been folded into the previous login anyway, and the periodic re-run keeps domain enrollment and the personal-organization check current. Only a clean outcome, or the stable "not eligible" answer, is remembered; a recovery warning keeps retrying on the next load as before. The record holds no token and no organization data.

### `rememberBootstrap`

Records that `accessToken`'s bootstrap finished for `identity`, when its outcome is worth keeping. A no-op for an outcome adopted from memory, so the window is measured from the last bootstrap that actually ran and does not slide forward on every reload.

- `}`: Storage unavailable: the next load bootstraps again, as it always did.

### `recallBootstrap`

The bootstrap `identity` finished within the memory window, if any.

### `adoptBootstrap`

Adopts a recalled outcome as `accessToken`'s, so hasCompletedBootstrap, bootstrapWarning and isExcludedBootstrap answer as if it had just run.

### `forgetBootstrap`

Forgets any remembered bootstrap: every sign-in, sign-out and impersonation switch.

- `}`: Nothing to forget when storage is unavailable.

### `bootstrapLogin`

- `await throwIfSSORefused(beforeResponse);`: A restricted account is a 403 the setup below explains; a single sign-on refusal is final and says why.
- `if (onboardingExcluded || attempt === 6) {`: Domain enrollment can become visible asynchronously in auth's mirror.
- `const known = attempt === 0 && !beforeSelected ? options.knownOrganizations : undefined;`: A caller-supplied list that already holds the personal organization is still the server's state when the very first bootstrap answer is "active": an enrollment made by this call would have answered "pending" instead, and no selection was written above.

### `throwIfSSORefused`

The account's organization single sign-on refused this sign-in: either the domain requires the organization's provider and another method was used, or the organization's provider asserted an address outside its verified domains. The message is fixed text, safe to show.

## search-record.ts

### `SearchRecord`

Permissive search-param records for the workspace pages (People, Agents, Analytics). Every control on these pages lives in the URL so a drilled-in view is a link and survives back navigation and a Simple/Advanced switch.

Numbers stay numbers so the router writes `team=1` rather than the JSON-quoted `team=%221%22` it uses to preserve a string's type; every reader stringifies.

### `tidySearch`

Numeric-looking strings become numbers so the URL reads `team=1`.

### `searchAsStrings`

The record as strings, for everything that reads it.

### `parseIdList`

Comma-separated positive ids, deduplicated, in order.

## team-tree.ts

Pure hierarchy helpers for the People pages.

The server sends every team with its parent_id, depth and path; what the page needs on top is the questions a TREE answers — children, descendants, roll-ups, valid move targets — and those are cheap to compute once per render from the flat list. Nothing here fetches.

### `MAX_TEAM_DEPTH`

Five levels: a root plus at most four ancestors (core ck_teams_max_depth).

### `TeamTree.children`

Direct children per team id, sorted by name; roots under key 0.

### `sortSiblings`

Sort siblings by name, case-insensitively, stable on id.

### `buildTeamTree`

Index a flat team list. A team whose parent is not in the list (archived, or filtered out) is treated as a root so no team disappears from the page.

### `descendantsOf`

Every team beneath teamId, depth-first, EXCLUDING teamId itself.

### `subtreeIds`

teamId followed by every descendant id — the "team and its sub-teams" set.

### `ancestorsOf`

Root-first chain of ancestors, computed from the tree (not the stored path).

### `pathOf`

Names from the root to the team inclusive; the team alone when it is a root.

### `subtreeHeight`

Levels in the subtree counting the team itself: 1 for a leaf.

### `flattenTree`

The tree in reading order (each parent followed by its subtree), for a table that indents rows. `open` decides which subtrees are shown; a closed node hides its descendants. `sortChildren` orders siblings; defaults to name.

### `rollUpUsage`

Fold per-team usage up the tree: each team's total is its own figures plus every descendant's. Attribution itself never moves — a row is recorded against exactly one team — so this is a read-time sum, and a team with no row of its own still gets its children's total.

### `suggestedKindKey`

The kind the New team dialog proposes under a parent of the given kind.

### `validMoveTargets`

Where a team may be moved: any team that is not itself, not one of its own descendants, and whose depth leaves room for the moved subtree within MAX_TEAM_DEPTH. The root (parent null) is always valid.

### `canAddChild`

Whether a new team can be created under this parent without breaking the depth cap.

### `kindOf`

Resolve a kind by id, else by key, else null.

## usage-authority.ts

### `useOrgUsageAuthority`

Usage authority is separate from directory visibility (design: "usage authority remains separate from directory visibility"). The organization usage analytics surface is gated on org.usage_limits.manage AT the active organization; billing administrators hold it too. The RBAC store stamps lastCheckedAt on failure as well, so a usable snapshot is one that ran and did not error — a failed one is unknown, never "member".

- `canViewInsights: canAdminister,`: Insights and Activities name people and what they worked on, so they are an organization-administrator view (org.admin: owners and admins), not a usage one — a billing administrator reads spend, not sessions. The gateway requires the same permission on the session routes.

## usage-utils.ts

Date ranges for the personal usage pages. @tokevo/analytics has its own.
