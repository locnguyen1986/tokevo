# tokevo-web/src/components/setup

## command-name.tsx

Sets the deployment's command name. Shown only with `admin.settings.manage` at platform scope. The server checks the name and its message is shown as it is. Saving `tokevo` stores that name, so it also overrides one from the environment.

## models-step.tsx

### `AddProvider`

- `const [presetId, setPresetId] = useState("");`: In the simple form, empty until the person corrects or fills in the provider.

### `Field`

- `autoComplete={secret ? "new-password" : "off"}`: "new-password" keeps password managers from filling a sign-in here.

## price-list.tsx

### `PriceList`

The one confirmation of a setup. The models are saved first. A failure after that is reported in the result and does not undo them.

- `const [summaries, setSummaries] = useState(insights?.personal === true);`: A team has to choose this itself: the writer reads what its people type.

## finish-panel.tsx

### `outcomeLines`

`tokevo/auto` is left out when it is not possible: most installs have no classifier, and nothing is wrong.

## people-step.tsx

### `PeopleStep`

- `const lite = useBillingAvailability() === false;`: Tokevo Lite has no self-service sign-up, so an invited person needs an account first.
- `if (canLimit) loadLimit().catch(() => undefined);`: Without an answer the page offers a limit; sending checks again first.

### `send`

- `if (canLimit && limit && !(await loadLimit())) {`: The limit goes first, so nobody starts without it.

## receipt-panel.tsx

### `ReceiptPanel`

Waits for the first request, then shows it as a receipt with its cost.

## setup-model.ts

The rules behind the setup page (/setup), kept free of React and network so they can be tested on their own.

Money Prices are typed in USD per 1M tokens and stored in micro-USD per 1K, so one stored unit is $0.001 per 1M. The conversion is exact text to integer; a price that does not fit is refused, never rounded.

The order of the list

### `FoundModel`

One model a provider answered with, before anything is saved.

### `FoundModel.lines`

The provider's price, or a suggestion to confirm. Null when unknown.

### `FoundModel.suggested`

The server recommends starting with it.

### `FoundModel.leftOut`

Why the server does not recommend it.

### `FoundModel.listed`

For a model in use, what the list says now.

### `startingModels`

The models ticked at first: everything in use, and what is recommended with a price. With no price known at all, only the few suggested ones, because someone has to type each price.

### `microPer1K`

"3" or "0.075" (USD per 1M tokens) to micro-USD per 1K tokens, or null.

### `usdPerMillion`

Micro-USD per 1K tokens to USD per 1M tokens: 3000 is "3.00", 75 is "0.075".

### `typedPrice`

The input and output price as typed text, or empty when unknown.

### `priceLines`

The lines to save for a typed price. An unchanged suggestion keeps all its lines. A changed input price moves the cached-input prices by the same ratio, and a model with no known cached-input price counts cached input at the input price: without a line it would be counted as free, and coding tools read most of their input from cache. Charges the page does not show (per request, per search, images, audio) stay as they are.

### `samePrice`

Whether two prices bill the same, whatever the order of their lines.

### `ProviderPreset.unlisted`

Model ids this provider serves but does not list.

### `ProviderPreset.key`

How this provider's keys start, when that names it and nobody else.

### `presetOfKey`

The provider a key belongs to, or null when its form does not say. A guess would send the key to the wrong company, so the person chooses instead.

### `normalizeAddress`

An http(s) address without credentials, trailing slash or query; null when it is not one.

### `parseModelIds`

Model ids typed with commas, spaces or line breaks between them.

### `orderModels`

Ticked first, then priced, then by name; chat models before the rest.

### `defaultTool`

The tool that works with these models as they are.

### `toolWarning`

Tokevo forwards a tool's request in the tool's own API format, so a tool needs a model whose provider speaks it. Null when the choice should work.

### `launchCommand`

One paste that installs the CLI, signs in and opens the tool.

### `parseEmails`

Emails out of pasted text, and what was left over. "Maya \<maya@x.io>" works.

### `suggestedTeamName`

"sam@acme-labs.com" suggests "Acme Labs"; a personal mailbox suggests nothing.

### `perPersonLimit`

The budget that stops each person's requests at a monthly amount, if there is one.

### `providerProblem`

A provider error in words an administrator can act on.

- `if (/^failed to preview|no such host|connection refused|dial tcp|timeout|deadline|i\/o|network|unreachable|...`: The server answers "Failed to preview…" without a cause when it got no HTTP answer.

### `isDemoModel`

The fixed-text model a demo install starts with.

### `requestCost`

A single request often costs less than a cent, so small amounts keep their digits.

## setup-page.tsx

### `SetupPage`

Everything a team needs to start, on one page: a team, a model provider with prices, one connected tool and the first invitations. Each part shows only to someone who may do it, so an invited member sees just the tool.

### `Setup`

- `const canAddModels = usePlatformRbacStore((s) => s.scopedPermissions["platform:"]?.has(PlatformPermissions....`: Model providers belong to the whole deployment: only a platform administrator adds them, whatever their role in this organization.
- `const waitingForModels = catalog !== null && catalog.length === 0 && !canAddModels;`: Someone else may add the first model while this page is open.

## setup-ui.tsx

### `Step`

One section of the setup page: a heading, its state on the right, and the content.

### `Choice`

One option of a pressed-button group.

## team-step.tsx

### `TeamStep`

Creates the shared organization and reopens this page inside it.

### `submit`

- `await switchOrganization(id, { retryOnPendingMembership: true, returnTo: "/setup" });`: A full reload drops everything loaded for the previous organization.

## use-latest-request.ts

### `LatestRequest.request`

The caller's newest answered request, once there is one.

### `LatestRequest.failure`

A newer request that failed, so a wrong key or model is not silent.

### `hasStarted`

Whether the caller has made a request yet, beyond the demo's own.

### `useLatestRequest`

Follows the caller's own newest requests while the page is visible. A demo request made before the page opened (`tokevo up` proves itself with one) is not the team's first request.

- `}`: The next check tries again; the page works without this panel.
