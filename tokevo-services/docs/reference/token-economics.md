# Runs, verified outcomes and workload comparisons

How Tokevo records the basis of a cost, groups requests into a run, verifies an outcome, and decides
whether a cheaper provider may serve a workload. To report an outcome and read the Value view, start with
[value-outcomes.md](value-outcomes.md).

## Cost evidence and provider selection

Each usage row carries `cost_basis`, `pricing_version` and a routing decision. Rows without that evidence
have the basis `unknown`; sealed amounts are never rewritten. Committed charges are kept apart from shadow
observations, and a bypassed request keeps an estimate labelled `not_billed_bypass`.

The cost-to-serve panel computes contribution only for committed charges with complete supplier prices in
the catalog. It reports estimates, unbilled amounts, unknown bases and supplier estimates separately.
Supplier estimates are not invoices, and usage costs are not wallet debits.

Provider selection records a USD quote for each provider of the **same** model; it never substitutes
another model.

- The input estimate is the request JSON length divided by four. Expected output is
  1,000 tokens. Both are stored with the quotes.
- A quote with missing dimensions, a non-USD rate, duplicate rates or a negative price cannot win. With no
  complete quote, the configured candidate order is kept.
- Quotes are observations only, and the decision records both the recommended and the actual provider.
  They decide the provider only for a workload with an approved comparison ([below](#workload-comparisons)).
- At most 32 candidate quotes are stored per request, with the total count and whether the list was cut.
  Selection still considers every candidate.

## Runs

A run groups the requests that worked on one task, failed attempts included.

| Route | Needs | Use |
|---|---|---|
| `POST /v1/workload-runs` | `org.outcomes.report` | Body `external_id`, `workload`, `acceptance`, optional `budget_usd`. A repeated external id returns the same run, and `409` with other values |
| `GET /v1/workload-runs/{runId}` | the reporter | Costs by basis, metered quantities, coverage and provider attempts |
| `POST /v1/workload-runs/{runId}/end` | `org.outcomes.report` | `state`: `completed` or `failed` |
| `GET /v1/admin/active-org/workload-runs` | `org.admin` | Every run of the organization that started in the period (`start_date`, `end_date`, at most 92 days; `limit`, `offset`), with its cost, budget, models, repository and result |

- Under one reporter, a workload name always has the same acceptance definition. Give the name a new
  version when the definition changes.
- Send `X-Tokevo-Run-Id` on inference. Core checks that the caller owns the run and that it is open before
  any upstream work. The header never grants access to another organization.
- `budget_usd` refuses the run's next request once the metered cost of its requests has reached it: status `400`, code
  `run_budget_reached`. The budget is fixed when the run begins. Requests under way still finish, and every other limit
  still applies.
- A run takes new requests for 31 days. Work already admitted may settle after the run ends.
- Provider attempt amounts are evidence, not extra customer charges. Original provider usage bodies are not
  kept; `tokevo.run.v1` exposes the normalized quantities.

```bash
tokevo run --budget 5 -- ./factory.sh   # begin, run, print the cost, end

tokevo run begin --external-id ci:123 --workload code-v1 --acceptance "CI passes"
tokevo run show --id <uuid>
tokevo run end --id <uuid> --state completed
tokevo outcome record --file report.json
```

Orchestration through the Tokevo router opens a run itself, sends the header, keeps the id in the local run
folder and adds a `Tokevo-Run` trailer to the commits it makes. If ending the run fails, it prints the run id
so you can end it later. Profiles that use an external provider are outside router metering.

## Verifying an outcome

Reporting an outcome never accepts it. `POST /v1/outcomes/{outcomeId}/verify` needs `org.outcomes.verify`
and a session or management key. The body has `expected_revision`, `status` (`accepted`, `rejected`,
`pending` or `reverted`), `rubric_version` and `reason`. Verifications are appended, never edited, and
amending the outcome's report resets them.

## GitHub evidence

The [GitHub evidence adapter](../../../docs/adr/0004-github-economic-evidence.md) is optional and off by
default. It reads GitHub and writes one neutral check; it is not a bot.

**1. The operator** creates a GitHub App and sets:

| Variable | Value |
|---|---|
| `TOKEVO_GITHUB_APP_ID`, `TOKEVO_GITHUB_PRIVATE_KEY` | the App |
| `TOKEVO_GITHUB_WEBHOOK_SECRET` | at least 32 bytes |
| `TOKEVO_GITHUB_APPROVED_BINDINGS` | JSON map of installation id to organization id. Verify who owns the installation before adding it |

The App needs read access to pull requests, contents metadata and commit statuses, and write access to
checks. Subscribe it to `pull_request`, `pull_request_review`, `check_suite`, `workflow_run`, `push` and
`installation`, with the webhook `POST /v1/integrations/github/webhook` (HMAC SHA-256).

**2. An organization administrator** approves it under Organization settings or with
`POST /v1/integrations/github`, naming the installation, the permitted reporter namespace and the exact CI
checks required. Approvals cannot be edited; uninstalling or suspending the App deletes the binding and stops
ingestion. These routes need `org.admin` at the active organization; a platform role is not enough. Read the
evidence with `GET /v1/integrations/github/evidence`.

The worker reads current pull request metadata instead of trusting event order. It takes run ids from commit
trailers and pull request markers (`<!-- tokevo-run: UUID -->`), allocates only the approved reporter's
unallocated runs, and keeps one `Tokevo cost` check up to date. Evidence and costs refresh hourly until
the pull request is closed without a merge, reverted, or merged for 14 days. After that only a webhook refreshes
it. Failures retry with backoff. Work of an installation that `TOKEVO_GITHUB_APPROVED_BINDINGS` does not name waits. Installation tokens stay in memory, and pull request and commit bodies are never
stored. A response that is too large or has more pages leaves acceptance pending; an operator must
investigate it.

The default rubric needs the merge, every configured check green on the same head, and 14 days without a
`This reverts commit SHA` trailer on the default branch. A missed webhook or an unusual revert is not seen,
so this does not prove that nothing was reverted. Review counts only indicate rework.

Run ids are identifiers, not secrets or proof of authorship. Approve only repositories whose writers you
trust for that reporter namespace.

## Workload comparisons

`/settings/economics` compares two workloads; a user session compares its own runs and keys in the active
organization. Declare the baseline, the candidate, the cost basis and the
latency target with `POST /v1/workload-experiments` **before** collecting runs.
`GET /v1/workload-experiments/{experimentId}` counts every cohort cost, failed attempts included, and each
accepted outcome once. With no accepted outcome, cost per accepted outcome is undefined.

`POST /v1/workload-experiments/{experimentId}/promote` needs `org.outcomes.verify`, a user session and all of:

- at least 30 distinct outcomes per cohort, with the same models and acceptance definition;
- complete prices in the declared basis, and no pending or overlapping outcomes;
- a 95% lower bound on the quality difference above −2 percentage points (Wilson intervals with a Bonferroni
  correction, so 30 perfect outcomes are usually not enough);
- a cost at least 10% lower, and the declared p95 latency met.

The gates do not show that the samples were random or independent; your own protocol must.

Core checks the evidence again under lock before approving. An approval lasts 30 days, covers only the
candidate workload's runs and the measured models, and is revoked when an included acceptance or a late cost
changes. Collection is bounded to 90 days and 10,000 runs per cohort.

## Retention

**Workload labels.** The dictionary keeps up to 200 labels per organization per UTC day for as long as the
usage rows exist. Removing a label while its usage can still be replayed could change how the replay is
normalized and break the identity check.

**GitHub deliveries.** Delivery ids and body digests protect against replays; they are not queue entries to
clean up. Keep them while the webhook secret that accepted them can still be used. Nothing prunes them, so
check the table's size monthly.

If you must archive them, use a maintenance window:

1. Pause webhook intake and drain the handlers in flight.
2. Archive the rows in restricted storage and verify the archive.
3. Rotate the webhook secret in GitHub and on every core replica, and verify that the old secret is refused
   everywhere.
4. Only then delete the archived rows, and keep every later row.
5. Resume intake and reconcile missed events from GitHub's current state.

Never restore the old secret after its rows are gone. Without a verified rotation and a recoverable archive,
keep the rows.
