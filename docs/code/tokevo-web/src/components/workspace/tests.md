# tokevo-web/src/components/workspace: tests

## home-v2-model.test.ts

### `needsYou`

- `expect(out[3]).toMatchObject({ key: "wallet:runway", severity: "warn", title: "Wallet runway is 19 days", t...`: Three budget warnings first (insertion order within a severity), then the wallet; the info item falls off the cap.

### `setupSteps`

- `expect(setupSteps({ requests: 1, sessions: null, budgets: 1, insights: null, owner: false, members: null, o...`: Insights unknown keeps the launch step undone; Insights off drops it, since it could never complete.

## nav-model.test.ts

### `customer navigation authority`

- `expect(on.find((i) => i.id === "activities")?.href).toBe("/activities");`: Activities is the sessions list of the same surface, behind the same gate.
- `const billing = visibleSections({ permissions: new Set(["org.billing.view", "org.billing.manage", "org.usag...`: A billing administrator reads spend (org.usage_limits.manage) but not who worked on what.
- `expect(organization([], { byok: true }).find((i) => i.id === "providers")?.href).toBe(PROVIDERS_HREF);`: A plain member: no management permission, the page degrades to read-only.
- `expect(organization(["org.admin"], { byok: false }).some((i) => i.id === "providers")).toBe(false);`: Off, or not yet known: hidden, so a switched-off feature never flashes into the rail.
- `expect(billing()).toBe(true);`: Unknown (omitted) counts as on, so existing deployments are unchanged.
- `expect(visibleSections({ permissions: new Set(["org.usage_limits.manage"]), billingEnabled: true }).flatMap...`: The deployment flag only removes: it never stands in for org.billing.view.
- `expect(visibleSections({ permissions: perms, billingEnabled: false }).find((s) => s.id === "organization")?...`: Everything else in the Organization group is unaffected.
- `expect(items(["org.members.view"]).some((i) => i.id === "organization-settings")).toBe(false);`: Organization settings (enablement, directory tokens) stay admin-only; the consent is the person's, so it is an ungated Account destination.
