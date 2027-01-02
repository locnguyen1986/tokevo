# Software architecture document

How Tokevo is built, why it is built that way, and what must stay true. Read this first; the linked documents have the detail.
The structure follows [arc42](https://arc42.org).

## 1. Purpose and goals

Tokevo puts one API in front of many AI model providers. A client sends an OpenAI or Anthropic request with a Tokevo key.
Tokevo checks who is asking and what they may spend, forwards the request to a provider, and records what it cost.

| Goal | What it means here |
|---|---|
| Fidelity | A provider sees the client's request, and the client sees the provider's answer. Tokevo changes only what [ADR-0009](adr/0009-forward-requests-unchanged.md) names. |
| Correct accounts | Every request has one usage record with exact decimal money. A retry never charges twice. |
| Isolation | One organization never sees another's data. Running the platform gives no access inside an organization. |
| Easy to run | Tokevo Lite starts with one command and needs only PostgreSQL. |
| Usable by agents | Every setup step works without questions and answers in JSON. |

Not goals: project management, running agents on the server, executing model tool calls, and storing conversations unless an
organization turns on data capture.

## 2. Constraints

- The three inference API families are [frozen](../tokevo-services/docs/architecture/url-pattern.md): paths, authentication, bodies and event names do not change.
- The root is MIT-licensed Tokevo Lite. Nothing outside `ee/` imports from `ee/`.
- PostgreSQL is the only required dependency. Redis, S3, Keycloak and observability are optional.
- Migrations only move forward. Production never depends on a down-migration.

## 3. Context

```mermaid
flowchart LR
  people[People in a browser] --> tokevo
  tools[Coding tools and SDKs] --> tokevo
  cli[tokevo CLI] --> tokevo
  tokevo[Tokevo] --> providers[Model providers]
  tokevo --> db[(PostgreSQL)]
  tokevo -. optional .-> idp[Google or an OIDC/SAML identity provider]
  tokevo -. optional .-> store[S3 storage, Redis, mail, webhooks]
  pay[Payment providers] <-. with billing .-> tokevo
```

## 4. Building blocks

```mermaid
flowchart TB
  web[tokevo-web<br/>customer app] --> gw
  admin[tokevo-admin<br/>platform console] --> gw
  client[CLI, tools, SDKs] --> gw
  gw[gateway<br/>only public API] -->|identity, authorize| auth
  gw -->|60 s signed token| core
  gw -->|60 s signed token| billing
  core -->|access snapshots, membership changes| auth
  core -->|credit holds and charges| billing
  core --> providers[Model providers]
  auth --- adb[(tokevo_auth)]
  core --- cdb[(llm_api)]
  billing[billing<br/>when switched on] --- bdb[(tokevo_billing)]
```

| Block | Technology | Owns | Does not do |
|---|---|---|---|
| [gateway](../tokevo-services/services/gateway) | Go | The public API, credential checks, route permissions, signed tokens | Touch a database |
| [auth](../tokevo-services/services/auth) | Go | People, sessions, API keys, invitations, roles and permissions | Handle model requests |
| [core](../tokevo-services/services/core) | Go | Models, prices, routing, forwarding, usage, limits, guardrails, background jobs | Decide roles, or hold money |
| [billing](../ee/services/billing) | Go | Prepaid credit, the ledger, payment providers | Contact a model provider |
| [lite](../tokevo-services/services/lite) | Go | Starting gateway, auth and core together, and serving the web apps | Contain business rules |
| [contract](../tokevo-services/services/contract) | Go library | Types and rules shared between services | Depend on a service |
| [tokevo-web](../tokevo-web), [tokevo-admin](../tokevo-admin) | React | The customer app; the platform console | Replace backend checks: hiding a button is not authorization |
| [tokevo-cli](../tokevo-cli) | Rust | Sign-in, starting coding tools, `tokevo up`, administration from a terminal | Hold provider keys |
| [packages](../packages) | TypeScript | Shared interface components and analytics views | |

Inside a Go service, handlers call domain packages and infrastructure implements the interfaces the domain defines. Import checks
(`tokevo-services/services/tools/depguard`) fail the build when a package crosses a boundary.

## 5. How a request runs

```mermaid
sequenceDiagram
  participant C as Client
  participant G as Gateway
  participant A as Auth
  participant K as Core
  participant P as Provider
  C->>G: POST /v1/messages with an API key
  G->>A: Who is this? Is the route allowed?
  A-->>G: Identity, organization, permissions
  Note over G: Drops the key, signs a 60-second token
  G->>K: Same body, signed token
  Note over K: Model and price, guardrails, limits, credit hold
  K->>P: Same body, provider's model name and key
  P-->>K: Answer or stream
  K-->>C: Answer or stream, through the gateway
  Note over K: Counts tokens, records usage, settles the hold
```

Three details that surprise people:

- A client that disconnects does not cancel the accounting. The provider already did the work.
- With `stream: true`, core starts the answer itself if the provider is silent for 30 seconds, so proxies keep the connection open.
- Credit holds happen only when billing is switched on, and only for organizations where it is enforced.

Other flows: [sign-in and tokens](../tokevo-services/docs/architecture/auth.md), [membership changes](../tokevo-services/docs/architecture/auth-single-source-of-truth.md),
[credit authorization](../ee/docs/adr/0001-credit-authorization-protocol.md), [settlement](../ee/docs/adr/0002-attempt-admission-settlement.md).

## 6. Deployment

| | Tokevo Lite | Multi-container stack |
|---|---|---|
| Start | `tokevo up`, or `make start` with Docker | `make ee-start` |
| Processes | One launcher with gateway, auth, core and optionally billing as child processes | One container per service and app |
| Database | PostgreSQL, bundled by `tokevo up` | PostgreSQL |
| Billing | `tokevo up --billing` or `make billing` | Always runs |
| Also runs | Nothing else | Redis; optional Keycloak and observability |
| Public ports | 8080 app and API, 8081 console | 8080 API, 3001 app, 3003 console, 3000 docs |

Both run the same programs. Start with Lite; the stack is for installs that outgrow one machine
([ADR-0014](adr/0014-billing-is-a-switch.md)). See the [deployment guide](deployment.md).

## 7. Rules that hold everywhere

**Identity and access.** Only the gateway accepts a caller's credential. Services behind it accept only its signed token. Auth is the one
place that stores roles. Permissions exist at platform, organization and team level, and a platform role never satisfies an
organization check ([ADR-0010](adr/0010-one-access-store-and-a-platform-wall.md)).

**Money.** Amounts are exact decimals, never floating point. Usage cost, spending limits and prepaid credit are three separate
systems: a limit can stop a request, but only the ledger moves credit.

**Data ownership.** Each service has its own schema and is its only writer. Services exchange data over HTTP or through durable
outbox tables, never through each other's tables.

**Secrets.** Provider keys are encrypted at rest and never returned by an API. API keys are stored as SHA-256 hashes and passwords as argon2id.

**Addresses.** An API key can carry a list of the addresses it may be used from. The gateway tells auth where a request comes from, and auth
refuses the key anywhere else ([ADR-0024](adr/0024-api-keys-limited-by-address.md)).

**Administration.** An inference key calls models and never administers, whoever owns it. Administration needs a signed-in session or a
management key ([ADR-0027](adr/0027-model-keys-do-not-administer.md)).

**Sessions.** Auth accepts an access token only while its session lives, so signing out ends access at once. Where Tokevo checks the
password, a person can add an authenticator code to it ([ADR-0030](adr/0030-authenticator-codes.md)).

**Command line.** The CLI is always installed as `tokevo`. A deployment can add a name of its own, which starts the same program
([ADR-0036](adr/0036-a-command-name-is-added-never-replaced.md)).

**Insights.** Insights opens with one completed week for the whole organization: cost, results and what the work was for. Its costs need
an organization administrator and no switch; its activity needs the organization's `insights` feature
([ADR-0037](adr/0037-insights-opens-with-the-week.md)).

**Software factories.** Tokevo does not run one. `tokevo run` puts every agent that a command starts into one server run, and core
refuses the run's next request once its metered cost has reached its budget
([ADR-0038](adr/0038-a-factory-run-has-one-budget.md)).

**Evidence.** Captured content, request tags, guardrail events and client telemetry never grant access and never set a price
([ADR-0013](adr/0013-labels-are-not-evidence.md)). Calls imported from Langfuse are history: they never enter usage, limits or billing ([ADR-0029](adr/0029-import-from-langfuse-as-history.md)). Which calls are captured follows the organization's rules and storage limit ([ADR-0040](adr/0040-capture-rules-only-record-less.md)). An organization can also have its captured calls copied to a Langfuse project ([ADR-0039](adr/0039-captured-calls-go-to-langfuse-as-a-copy.md)).

**Agent tools.** A client runs the tools a model asks for; Tokevo never does. An organization's guardrail policy can record or stop
such a call in the answer ([ADR-0018](adr/0018-tool-call-rules.md)).

**Evaluations.** `tokevo admin eval` scores models and unsaved routing policies on a test set. It is a client: its requests are metered,
limited and charged like any other, and a saved score never changes a policy ([ADR-0019](adr/0019-evals-are-ordinary-requests.md)).

**Routing suggestions.** Core reads saved evaluations and routed traffic and proposes single changes to a routing policy, with the numbers
behind each. It never applies one: an administrator reviews it and saves the policy ([ADR-0021](adr/0021-routing-suggestions.md)).

A **fusion model** is a virtual model with a judge. Two to four models answer the same request, and the judge writes the
reply from their answers. Each of these is an ordinary request inside core, with its own admission, price, limits and usage
record, and a shared id adds them up ([ADR-0022](adr/0022-fusion-models.md)).

**Prompts.** An organization keeps versioned prompts under a name, with one live version. An application reads the prompt and sends it in
its own request; Tokevo never inserts it ([ADR-0023](adr/0023-prompt-registry.md)).

**Metrics.** An organization can scrape its own usage in the Prometheus format. The answer comes from the records behind Analytics and names no
person ([ADR-0025](adr/0025-metrics-per-organization.md)).

**Projects.** An organization names a set of request tags and API keys. Core adds up their cost from the usage records and compares weeks;
a project never stops a request and shows no one's name ([ADR-0028](adr/0028-projects-are-names-for-tags-and-keys.md)).

**What the spending bought.** Core computes these from the usage records when they are asked for: the cost of a result, with failed work in it
([ADR-0032](adr/0032-failed-work-is-part-of-the-cost-of-a-result.md)); what prompt caching saved after its own cost
([ADR-0033](adr/0033-a-saving-needs-a-price-that-explains-the-cost.md)); and what the month will cost, with the days that were unusual
([ADR-0034](adr/0034-a-forecast-repeats-the-last-four-weeks.md)). The same records leave as a FOCUS 1.5 file, with a row for each kind of
token ([ADR-0035](adr/0035-the-focus-export-splits-a-cost-only-at-a-known-price.md)). None of them stops a request.

**Invitations.** Where people sign in with a password, the link of a platform administrator's invitation creates the account for the
invited address ([ADR-0026](adr/0026-an-administrators-invitation-creates-the-account.md)).

**Connected computers.** `tokevo connect` shares a model that runs on a computer Tokevo cannot reach. The computer calls out and waits
for work; core relays requests to it as to any provider, once an administrator adds it ([ADR-0020](adr/0020-connected-computers.md)).

**Errors.** Backend errors carry a unique id made where they happen, so a report leads to one line of code. A credit refusal is `402`;
an outage is `503`. They are never swapped.

**Configuration.** Every setting is named `TOKEVO_<SERVICE>_<SETTING>`. Unknown names and conflicting values stop startup
([contract](../tokevo-services/docs/reference/configuration-contract.md)).

**Observability.** Services write structured logs, Prometheus metrics on a private port, and OpenTelemetry traces.
`GET /v1/status` gives a public summary ([platform status](../tokevo-services/docs/reference/platform-status.md)).

## 8. Quality scenarios

| Situation | Expected result | Checked by |
|---|---|---|
| A fresh machine runs `tokevo up` | A working key and one real metered request, no questions | `.github/scripts/up-smoke.sh` |
| A handler changes a frozen route | The build fails | `verify-frozen-api-handlers.sh`, `frozen_api_pin_test.go` |
| A package crosses a boundary | The build fails | `depguard`, `scripts/ci/verify-*.sh` |
| A payment or charge message arrives twice | One effect | Unique ledger keys, billing database tests |
| Every administrator tries to leave | The last owner is refused with `owner_floor` | Auth database tests |
| A platform operator opens an organization's data | Refused | Auth and gateway policy tests |

## 9. Decisions

The [decision records](adr/README.md) say what was decided, why, and what was rejected.

## 10. Risks and limits

| Risk or limit | Effect | Handling |
|---|---|---|
| Two price sources exist (`legacy` and `offerings`) | Two code paths until the move is complete | `shadow` compares them before switching ([ADR-0011](adr/0011-prices-are-confirmed-and-versioned.md)) |
| Realtime voice reads legacy prices only | It does not follow a switch to `offerings` | Documented in [voice](../tokevo-services/docs/reference/voice.md) |
| A routing rule can send work to a model that does it badly | Worse answers, or a higher cost | Rules start in shadow, then a canary with a control group; they only choose among the policy's models ([ADR-0016](adr/0016-routing-rules.md)) |
| A turn whose tools keep failing moves to a dearer model | Higher cost | Capped by turns per conversation and by share of spend; a usage limit still applies ([ADR-0017](adr/0017-escalate-on-tool-failures.md)) |
| A test set covers only what someone thought of | A better score can still be worse for people | Scores advise and a person decides; start a rule in shadow, then a canary ([ADR-0019](adr/0019-evals-are-ordinary-requests.md)) |
| A routing suggestion rests on few cases, or on models that answered different questions | A change that does not help | Strict tests, the numbers beside each suggestion, and a person who decides ([ADR-0021](adr/0021-routing-suggestions.md)) |
| A fusion answer is three to five requests | A bill several times that of one answer, and more requests against each limit | An administrator defines it, a caller names it, and Usage shows the sum ([ADR-0022](adr/0022-fusion-models.md)) |
| An application that reads its prompt from Tokevo depends on one more call | It cannot start a request while Tokevo is away | The guide says to keep the last answer ([ADR-0023](adr/0023-prompt-registry.md)) |
| Behind a proxy that Tokevo was not told about, every caller has the proxy's address | A key limited by address refuses everyone, or accepts everyone | Name the proxy in `TOKEVO_LITE_TRUSTED_PROXIES` or `TOKEVO_GATEWAY_TRUSTED_PROXIES`; the page shows the address Tokevo sees ([ADR-0024](adr/0024-api-keys-limited-by-address.md)) |
| Fallback happens only before an answer starts | A failure inside a started stream reaches the client | [ADR-0015](adr/0015-fallback-for-any-request.md) |
| A connected computer is reached through one core process, and its owner can read the prompts it serves | No sharing across several core processes; a trust decision | Only an administrator adds one, and both the command and the console say what it means ([ADR-0020](adr/0020-connected-computers.md)) |
| Tool-call rules match patterns | A command written another way passes | Allow a short list and block the rest; keep the agent's own machine locked down ([ADR-0018](adr/0018-tool-call-rules.md)) |
| Lite runs on one machine | No failover | Back up the database and data volume; use the multi-container stack to scale |
| Suggested prices come from a public list | They can differ from a contract price | An administrator confirms every price |
| "Strongest" in automatic setup is a rule about model families | `tokevo/best` can start with a model that is not the best for a team | The groups are edited in the console, and evals measure models ([ADR-0031](adr/0031-one-confirmation-sets-up-the-rest.md)) |

## 11. Words used in this repository

| Term | Meaning |
|---|---|
| Provider | A service that runs models, such as OpenAI, or your own server |
| Offering | One model at one provider, with its own cost and price |
| Model id | The name a client sends |
| Virtual model | A name that stands for an ordered list of models, or for several that answer together with a judge (fusion) |
| Usage limit | A budget that stops requests |
| Wallet | An organization's prepaid credit, when billing is on |
| Delegation token | The gateway's signed, 60-second statement of who is asking and what is allowed |
| Bring your own key | An organization's own provider key: metered, never charged |
