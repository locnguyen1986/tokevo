# tokevo-web/src/lib: tests

## admin-route-guard.test.ts

### `organization route permissions`

- `state.scopedPermissions = {};`: The page fails closed on org.admin of the active organization and the feature switch; a cold deep link must not be bounced before the permission store has loaded.
- `loadPlatformAccess.mockClear();`: No permissions at all: a page that does not exist must not turn into a permission notice, and an admin must not see a different answer.
- `expect(loadPlatformAccess).not.toHaveBeenCalled();`: …and no permission snapshot is even loaded for them.
- `await expect(requireCustomerRouteBeforeLoad({ location: { pathname: "/admin/organization/limits", href: "/a...`: The router's href keeps the query, so a deep link survives sign-in whole.

## api-origin.test.ts

### `apiOrigin`

vitest.config.ts stubs TOKEVO_API_BASE_URL to "/", the same-origin shape the dev workflow ships, so these tests exercise the relative case that a bare `${TOKEVO_API_BASE_URL}v1/models` gets wrong ("/v1/models" is not a URL a user can paste into curl).

- `expect(origin).toBe("http://localhost/");`: These tests run without a DOM, so the placeholder page stands in for window.location.origin; in a browser the same code yields the page's own origin, which is the whole point.
- `expect(apiOrigin()).not.toContain("api.example.com");`: The page under test is not api.example.com, so neither may the answer be.

## cli-command.test.ts

### `cliCommandName`

- `expect(cliCommandName()).toBe("tokevo");`: vitest stubs TOKEVO_API_BASE_URL to "/" against a localhost page.

## external-redirect.test.ts

### `isAllowedExternalRedirect`

- `expect(isAllowedExternalRedirect("http://localhost:1234@evil.com/steal")).toBe(false);`: Host is evil.com; "localhost:1234" is userinfo. The old regex /^http:\/\/localhost:\d+/ accepted this.

## payment-adapter-airwallex.test.ts

The Airwallex adapter against a scripted SDK. The synthetic payloads model @airwallex/components-sdk 1.35.1's `success` and `error` events (`SuccessEvent = { detail: { intent?, consent? } }`, `error: { detail: { error: { code, message } } }`); the adapter reads only what they carry. Real sandbox validation is still required to check the provider's lifecycle and behavior beyond these scripted fixtures.

### `scriptedElement`

scriptedElement is a drop-in whose events the test fires.

### `on`

- `if (requireMount && !element.mounted) return;`: The real SDK has no event target before mount and drops these listeners.

### `handleFor`

- `const success = new Promise<SuccessDetail>((resolve, reject) => {`: What AirwallexCardForm hands back once the element is ready (see the form).

### `airwallex adapter`

- `await vi.waitFor(() => expect(element.mounted).not.toBeNull());`: The element is mounted into an overlay on the page before the customer acts.
- `release!();`: The element that arrives afterwards is torn down, never mounted.
- `const refusedNavigate = vi.fn();`: Nothing configured: Airwallex's default origins are empty, so a handed-back URL is REFUSED and nothing navigates.
- `const navigate = vi.fn();`: The origin configured: parsed and opened; a malformed or non-https string is refused by the same check.

## payment-adapter.test.ts

### `stubHandle`

stubHandle is what the stub's card form hands back once mounted, for one provider.

### `payment adapter selection`

- `const keys = (a: PaymentAdapter) => Object.keys(a).sort();`: Three implementations written against one interface; this pins that none grows a method the others lack, which is what would let the billing screen start depending on one of them.

### `stub adapter against fakestripe`

- `const [url1, init1] = fetchImpl.mock.calls[0];`: Call 1: POST /v1/payment_methods, form-encoded, card[...] fields.
- `const [url2, init2] = fetchImpl.mock.calls[1];`: Call 2: POST /_control/confirm?intent=\<seti>&payment_method=\<pm>.

### `stripe adapter hosted launch`

@vitest-environment jsdom is not needed here: the Stripe adapter's hosted launch is a pure validation followed by a navigation, and the navigation is stubbed.

- `(globalThis as { window: unknown }).window = { location: { assign: (u: string) => assigned.push(u) } };`: A minimal window: location.assign records, nothing else is touched.

## post-login-memory.test.ts

### `bootstrap memory`

- `request.mockResolvedValueOnce(response({ active_organization_id: 9 }))`: Provisioning just finished after a pending answer: the known list predates it.

## team-tree.test.ts

### `fixture`

Engineering (1) ├── Platform (2) │   ├── Field Tools (3) │   └── Basalt (4) └── Product (5)

```text
└── Jan (6)
```

Business (7) Overall (8)

### `rollUpUsage`

- `2: { requests: 1, tokens: 1, cost: 0.25 },`: a key attributed to the sub-department itself

### `validMoveTargets and canAddChild`

- `const tree = buildTeamTree([team(10, "a"), team(11, "b", 10), team(12, "c", 11), team(13, "d", 12), team(20...`: Chain 10 -> 11 -> 12 -> 13 and a two-level subtree 20 -> 21.
- `expect(targets.has(13)).toBe(false);`: would be six levels
- `expect(canAddChild(tree, 13)).toBe(true);`: 13 is at depth 3; a child sits at depth 4 (fifth level)
