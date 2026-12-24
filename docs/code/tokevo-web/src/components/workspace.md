# tokevo-web/src/components/workspace

## app-shell.tsx

### `AppShell`

AppShell is the customer console's one frame: the Tokevo workspace shell (collapsible rail with the account menu at its foot, navbar with breadcrumbs, ⌘K palette) fed by the navigation model in nav-model.tsx.

Every signed-in route renders inside it — /admin, /settings, /account and /cli used to each instantiate their own SidebarProvider, so collapsing the rail on one area and crossing into another reset it. Now there is one shell and one state (persisted by the design system in the sidebar cookie).

- `const externalHrefs = useMemo(`: Destinations served outside the app (the docs site) open in a new tab rather than through the router, from the rail and from ⌘K alike.
- `const href = item.search`: The item's search rides ON the href string so the shell's plain renderLink can carry it; renderLink splits it back off below.
- `const account: CommandPaletteItem[] = visibleAccountSections(orgFeatures.features).map((section) => {`: The Account area is not in the rail, so its sections are searchable here: "keys" or "preferences" lands directly on the page.

### `AccountMenu`

The signed-in person at the foot of the rail: who they are, their own pages (the Account area), the theme, and the exit. The organization switcher at the top of the rail owns "which org am I acting in" — Create organization lives there — and this owns "who am I". The row reads as the current place while one of those pages is open, since no rail item does.

- `{ id: "applications", label: "Connected applications", icon: <Plug />, onSelect: () => void router.navigate...`: A member's own consent to applications (example-app): the one place a member without org.admin reaches it from the shell.

## customer-home.tsx

Home answers one question: where do I stand right now? What I can still spend, what I worked on today, what needs me. Analytics keeps the totals, Insights keeps who worked on what, People keeps who is here. Nothing on this page is a report: every number is present tense and second person, and every item in "Needs you" has a button.

### `ScopedHome`

- `const billingAvailable = useBillingAvailability() === true;`: The wallet needs both the permission and a deployment that ships billing (not Tokevo Lite); nothing reads it until the deployment has answered.
- `const featuresKnown = orgFeatures.features !== undefined;`: Unknown is not off: while the switches load (or if the read failed) the Insights blocks show a loading state, never "switched off".
- `d14: { start: windowForPreset("7d", new Date(now.getTime() - 7 * 86_400_000)).start, end: d7.end },`: The 14 days ending today: the team card's spend trend, halved for "vs prior 7".
- `const me = useMemo(() => meAnalyticsSource(identity), [identity]);`: the caller's usage (metered, from the me analytics surface)
- `const limits = useLoaded(() => usageLimitService.getCurrentStatus(), [orgId, userId]);`: the budgets that apply to my requests
- `const wallet = useWallet(orgId, identity, owner && canBill, windows.d7);`: the organization's wallet (owners who may see billing)
- `const my = useMemo(() => myInsightsSource(identity), [identity]);`: my sessions (Insights, the member-facing mount)

### `BudgetTile`

- `return <GlanceTile testId="home-spent" label="Spent" aside="last 30 days" value={spent30 != null ? formatCu...`: An unreadable figure is "Unavailable", never zero and never a dash that could pass for "nothing spent".

### `useWallet`

The organization's wallet and its 7-day burn, for the runway figure. Hooks are unconditional; `enabled` gates the reads.

### `YourDay`

Today's digest and sessions from the member-facing Insights mount; Details opens the session sheet.

### `TeamCard`

Usage only, for a team owner or admin: budget, 14-day spend trend, requests and errors. Who worked on what stays in Insights.

- `const points = useMemo(() => (series.data ? fillSeries(series.data.points, trendWindow, "day") : []), [seri...`: Zero-filled against the 14-day window, so a quiet day is a zero bar and the halves really are the last 7 days and the 7 before.

## detail-mode-toggle.tsx

### `DetailModeToggle`

The Simple / Advanced switch sits in the page header of each view that reads it (Analytics, Insights, People, Agents) — not in the shared navbar, where it would show on pages it does nothing for. Settings → Preferences sets it too. It changes information depth only: selection, dates, filters and roster expansion survive a switch because they live in the URL, and it grants nothing — a metric that is unavailable stays unavailable in Advanced.

## home-v2-model.ts

Home v2: the few numbers Home shows, and the things it asks you to do.

Home answers "where do I stand right now?": what I can still spend, what I worked on today, what needs me. Everything here is pure so it can be tested without a DOM; the page only renders these results. Analytics keeps the totals, Insights keeps who worked on what.

### `HomeRoute`

The pages Home links to; a literal union so the router can type-check every button.

### `HomeMeter.used`

USD figures as numbers for the bar; the page formats them.

### `budgetMeters`

The cost budgets that apply to the caller's requests right now, tightest first. Only policies with a USD limit become meters: a request cap is a control, not headroom you can spend.

### `daysUntil`

Whole days from now until an ISO instant; 0 when it has passed or is unreadable.

### `runwayDays`

Credit ÷ daily burn; null when there is no burn to divide by.

### `HomeAction.to`

Where the button goes.

### `NeedsYouInput.wallet`

The organization's wallet, when the caller may see billing and billing is enforced.

### `NeedsYouInput.unattributedShare`

Share (0..1) of the caller's usage cost with no agent attributed, when known.

### `needsYou`

Only things the reader can act on, most urgent first, at most four. A meter past 85% is a warning; past 95% and blocking, it is critical because the next request may be refused. A wallet under 30 days of runway warns, under 14 is critical. Nothing here is a report.

### `homeNotice`

The one thing worth a banner: the most urgent warning or critical item, if any.

### `SetupFacts.requests`

Requests the caller made in the last 30 days; null while unknown.

### `SetupFacts.sessions`

Coding sessions seen in the last 90 days; null while unknown.

### `SetupFacts.insights`

Whether the organization has Insights on; false drops the launch step (it could never complete), null while unknown keeps it undone.

### `SetupFacts.budgets`

Cost budgets applying to the caller; null while unknown.

### `SetupFacts.members`

Members of the organization (owner only); null while unknown.

### `SetupFacts.orgPolicies`

Enabled budget policies in the organization (owner only); null while unknown.

### `setupSteps`

The checklist; an unknown fact is an undone step, never a done one.

### `resetText`

"resets in 8 days", "resets in 1 day", or "" once the window has passed.

### `dailyBurn`

Average USD per day over a series of daily points (the last-7-day burn).

### `formatHours`

- `const total = Math.round(seconds / 60);`: Round to whole minutes first so 3570 s is "1h 00m", never "60m".

### `unattributedShare`

Share of a breakdown's cost carried by the "unassigned" agent row, or null when there is no cost.

## nav-model.tsx

### `BILLING_HREF`

/settings/billing is also the return address handed to the payment providers, so it stays where it is.

### `SettingsTab.feature`

Organization feature that has to resolve ON for the tab to show.

### `ORGANIZATION_SETTINGS_TABS`

The Organization settings pages, joined by tabs under the page header.

### `visibleSettingsTabs`

The settings tabs the organization's resolved features allow; an unknown map hides gated tabs.

### `NavItem.feature`

Organization feature that has to resolve ON for the destination to show.

### `NavItem.aliases`

Other paths this destination is considered active for (legacy hosts).

### `NavItem.external`

Served outside the app (the docs site): opens in a new tab, never routed.

### `NavItem.billing`

Needs the deployment's billing service; hidden where it is absent (Tokevo Lite).

### `navSections`

The rail, breadcrumbs and command search share these. Permissions always come from the active org's bucket, never the flattened RBAC snapshot.

The rail follows ownership. Workspace is the organization's activity (Home → Analytics → People → Agents). Organization is its configuration — budgets, credit and its own settings — each a destination of its own. The person's own pages are not in the rail at all: they are the Account area (accountSections), opened from the account menu at the rail's foot, because a key or a theme belongs to the person in every organization they join.

- `id: "organization", label: "Organization", items: [`: Budgets & limits points at the caller's own limits and is retargeted to the organization limits page for delegated administrators (visibleSections). Workload efficiency and its run reports are reached from it.
- `{ id: "providers", title: "Providers", href: PROVIDERS_HREF, icon: KeyRound, hint: "Your own provider keys,...`: Every member of an organization that switched BYOK on may see which models its keys serve; the page itself degrades to that read-only view without org.providers.manage.

### `AccountSection.feature`

Shown only while the active organization has this feature on.

### `accountSections`

Sections of the Account area. They belong to the signed-in person, so none of them is permission-gated. Captured data is the person's own requests in the active organization, shown only where that organization records.

### `featureOn`

A feature-gated destination shows only once the organization's resolved feature map says ON; while the map is unknown it stays hidden, so a switch a platform administrator turned off never flashes into the rail.

### `visibleSections`

billingEnabled is the deployment's answer (auth-config `billing_enabled`), and it only ever removes: the billing destination still needs org.billing.view in the active organization. Unknown counts as on.

### `INSIGHTS_SCOPES`

Breadcrumbs: organization › destination › section. People and Analytics carry their selected section as the last crumb so a deep link reads correctly. The Account area is rooted at Account, not at the organization: nothing on it belongs to the organization.

### `breadcrumbsFor`

- `const parts = pathname.replace(/\/+$/, "").split("/");`: Captured data and its sessions and exports live under /insights.
- `const last = crumbs[crumbs.length - 1];`: The final crumb is the current page and carries no link.

## organization-settings-tabs.tsx

### `OrganizationSettingsTabs`

The General | MCP | … | Guardrails tabs under every Organization settings page. A feature-gated tab (Guardrails) shows only once the active organization's resolved feature map says ON.

## url-analytics-workspace.tsx

### `UrlAnalyticsWorkspace`

UrlAnalyticsWorkspace renders the shared analytics workspace with its view state in the CURRENT route's URL. Keys the workspace does not own (a team id, a scope, the People expansion list) are carried along untouched, so a detail page keeps its context while the user changes range, tab or filter.

### `preserve`

Search keys outside the workspace's vocabulary to keep on every change.
