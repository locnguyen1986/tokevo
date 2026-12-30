# Value — linking AI spend to what it produced

An **outcome** is a business event your own tooling reports — a merged pull
request, a closed ticket, a completed agent task, a deploy — together with the
generations that produced it (their `execution_id`s) or the window of usage
that did. Tokevo attributes the metered spend to the outcome
and stores it. The analytics **Value** view then answers:

- **Cost per result** — the cost of linked work, failed work included, ÷ the
  results that stand. See [Cost per result](#cost-per-result).
- **Spend per outcome** — the window's whole metered spend ÷ outcomes.
- **Cost per KLOC** — spend ÷ thousands of lines changed, when the reports
  carry `loc_added`/`loc_deleted`.
- **Attributed share** — how much of the window's spend a reported outcome
  explains at all.
- The same figures **by kind** and **by workload class**, so "what does a
  merged PR cost" and "what does a tier-3 task cost" are both one row.

```
POST /v1/outcomes                         report one (needs org.outcomes.report; idempotent on external_id)
GET  /v1/outcomes                         the credential's own reports
GET  {surface}/analytics/value            the value view at every analytics scope
```

The surfaces are the analytics family's: `/v1/usage/me/analytics/value` (your
own spend), `/v1/usage/teams/:teamId/analytics/value`,
`/v1/usage/active-org/analytics/value` (member view of the home org),
`/v1/admin/active-org/usage/analytics/value` (org admin),
`/v1/admin/analytics/value` (platform). Each carries its level's gate; the
value view adds no new permission. The consoles show it as the **Value** tab of
every analytics page.

To group requests into runs, verify an outcome or compare two workloads, see
[token-economics.md](token-economics.md).

## Reporting an outcome

```bash
curl -sS -X POST https://gateway.example.com/v1/outcomes \
  -H "Authorization: Bearer $TOKEVO_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "kind": "pr_merged",
    "source": "github_action",
    "external_id": "github:acme/router#165",
    "repo": "acme/router",
    "ref": "refs/pull/165/merge",
    "title": "feat(core): add the export",
    "url": "https://github.com/acme/router/pull/165",
    "metrics": { "loc_added": 1200, "loc_deleted": 80, "files_changed": 23, "tests_added": 9 },
    "execution_ids": ["6c2f9b84-5d31-4e70-bf16-83a4c9e07d52", "0b7d3a15-4e28-49c6-9f03-2d61b8a5e7c4"],
    "occurred_at": "2026-09-05T10:41:00Z"
  }'
```

`201` with `{"data": {…outcome…}, "created": true}`. Repeating the same report
answers `200` with `"created": false` and the stored row. A **changed** report
of the same `(kind, external_id)` needs `expected_revision` (the stored
`revision`) and `revision_reason` (≤ 512 chars), or it answers `409`. It keeps
the earlier revision and resets any verification of the outcome.

| Field | Meaning |
|---|---|
| `kind` | required; lower snake case up to 32 chars. Documented kinds: `pr_merged`, `commit`, `task_completed`, `ticket_closed`, `review_completed`, `deploy`, `custom`. Any other name matching the shape is accepted and shown as is. |
| `source` | who reported: `github_action`, `gitlab_ci`, `cli`, `api` (default). |
| `external_id` | the idempotency key inside `(organization, reporter, kind)`, where the reporter is the key or user: `github:owner/repo#165`, `jira:PROJ-42`, a task id. Omit it and every report appends. |
| `repo`, `ref`, `title`, `url` | display metadata (≤ 256/256/512/1024 chars; `url` must be http(s)). |
| `workload_class` | optional [workload class](workload-class.md), same shape as the `X-Tokevo-Workload-Class` request header (`^[a-z0-9][a-z0-9._:/-]{0,63}$`). Lets the value view compare cost per outcome across workload classes. |
| `metrics` | a flat object of numbers, ≤ 32 keys, keys `^[a-z][a-z0-9_]{0,63}$`. See the vocabulary below. |
| `execution_ids` | ≤ 500 UUIDs — the `execution_id` of every inference response (also the `X-Tokevo-Execution-Id` header). Each must already be metered under the reporting key or user, or the report answers `409`. |
| `run_ids` | ≤ 100 [runs](token-economics.md#runs) of the reporter, instead of `execution_ids` or `window`. Works while usage is still arriving. |
| `window` | `{"start": …, "end": …}` RFC 3339, ≤ 31 days: the reporter's own usage in that interval. For tooling that did not keep execution ids. |
| `occurred_at` | defaults to now; may not be in the future. |

**Identity comes from the credential, never the body.** The organization,
team, user and API key stored on the outcome are the signed principal's. A
report can name neither an organization nor a team; `organization_id` and the
like in the body are ignored. The team is the credential's container (a
service-account key's team, a personal key's default team) — the only team
attribution usage metering itself trusts.

### Attribution

| Linkage | What is summed | Bounds |
|---|---|---|
| `execution_ids` | `estimated_cost_usd`, `total_tokens` and the row count of `token_usage` rows with those `execution_id`s **in the reporter's organization** | ≤ 500 executions |
| `window` | the reporter's own rows — by `api_key_id` when the reporter is a key, else by `user_id` — in `[start, end)` | the window, ≤ 31 days |
| `run_ids` | every execution linked to those runs, failed attempts included | — |
| none | nothing; the outcome counts but its cost is unknown | — |

The result is stored as `attribution` (`executions`, `runs`, `window` or
`none`), `attributed_cost_usd`, `attributed_tokens` and `attributed_requests`.

- **Execution and run linkage is trusted.** An execution or a run belongs to
  one outcome only; naming it in a second outcome answers `409`. The figures
  are refreshed when more usage arrives, and a revision adds to what earlier
  revisions linked.
- **Window linkage is exploratory.** The figures are stored on the outcome,
  but the value view leaves them out of every attributed total. The outcome
  itself still counts.

### Metrics vocabulary

Any numeric key is stored and summed; these are the ones the console labels:

| Key | Meaning |
|---|---|
| `loc_added`, `loc_deleted` | lines changed; together they are the KLOC divisor |
| `files_changed` | files touched |
| `tests_added` | new test cases |
| `review_comments` | comments the change drew |
| `quality_score` | 0–100, your own gate's verdict (lint/coverage/complexity composite) |
| `story_points`, `tickets` | planning units closed |
| `duration_s` | wall-clock time of the task |

The value view returns the **sum** of every key over the window as `metrics`,
so `cost per test added` or `spend per story point` is one division away.

## The value view

```
GET /v1/admin/active-org/usage/analytics/value?start_date=2026-09-01&end_date=2026-09-30[&team_id=…&user_id=…&api_key_id=…]
```

```json
{
  "period": {"start_date": "2026-09-01T00:00:00Z", "end_date": "2026-09-30T23:59:59Z"},
  "spend":  {"request_count": 4812, "total_tokens": 61230044, "estimated_cost_usd": "184.2201"},
  "outcomes": {
    "count": 23, "attributed": 19,
    "attributed_cost_usd": "121.90", "attributed_tokens": 40120033, "attributed_requests": 3104,
    "attributed_share": "0.661700",
    "spend_per_outcome": "8.009570",
    "lines_changed": 18420, "spend_per_kloc": "10.001091",
    "results": {"accepted": 12, "reported": 4, "pending": 1, "rejected": 1, "reverted": 1,
      "cost_usd": "121.90", "failed_cost_usd": "9.40", "cost_per_result": "7.61875", "cost_per_accepted": "8.05"},
    "failed_runs": 2
  },
  "previous_spend": {…}, "previous_outcomes": {…},
  "by_kind": [
    {"key": "pr_merged", "count": 14, "attributed_cost_usd": "98.10", "lines_changed": 18420, "cost_per_outcome": "7.007143", "cost_per_kloc": "5.325732"},
    {"key": "ticket_closed", "count": 9, "attributed_cost_usd": "23.80", "cost_per_outcome": "2.644444", "cost_per_kloc": null}
  ],
  "by_workload_class": [ {"key": "t3", …} ],
  "by_team": [ {"team_id": 5, "name": "Platform", "results": {…}} ],
  "metrics": {"loc_added": 15200, "loc_deleted": 3220, "tests_added": 61},
  "recent": [ {…outcome…} ]
}
```

- `recent` lists single outcomes, so it follows the rule for single requests: it
  is filled on your own and the organization admin's surface, and an empty list
  on the member, team and platform surfaces.
- `spend_per_outcome` and `spend_per_kloc` divide the window's **whole** spend
  (the same figure as the summary tile), not only the attributed part: the
  question is "what did the month buy", and unattributed spend is still part of
  the bill.
- `cost_per_outcome` / `cost_per_kloc` inside `by_kind` divide that kind's
  **attributed** cost, so kinds are comparable with each other.
- `attributed_share` can exceed 1 when an outcome in the window was produced by
  executions before it.
- A ratio whose divisor is zero is `null`, never `0`.
- `previous_*` are the same figures for the preceding window of equal length,
  for the deltas the console shows.
- Filters: the surface's `team_id`, `user_id`, `api_key_id` and (platform)
  `organization_id` narrow both spend and outcomes. `model`, `provider`
  and `tag` are **refused (400)**: an outcome is produced by a workflow, not one
  model.

### Cost per result

`results` answers what one finished piece of work costs. It covers only outcomes
linked with `execution_ids` or `run_ids`, so a cost and its count are always about
the same work.

| Field | Meaning |
|---|---|
| `accepted`, `reported`, `pending`, `rejected`, `reverted` | linked outcomes by their [verification](token-economics.md#verifying-an-outcome). `reported` means that nobody has checked it |
| `cost_usd` | the cost of all of them except `pending`, plus failed runs that belong to no outcome |
| `failed_cost_usd` | the part of `cost_usd` that produced nothing: rejected and reverted outcomes, and those failed runs |
| `cost_per_result` | `cost_usd` ÷ (`accepted` + `reported`) |
| `cost_per_accepted` | `cost_usd` without the cost of `reported` outcomes ÷ `accepted` |

- Failed work is a cost and never a result, so a team that retries a lot sees it
  in the price of each result.
- A pending outcome, such as an open pull request from the GitHub adapter, is in
  neither side.
- Both ratios are `null` when no result stands. The console shows
  `cost_per_accepted` when something is accepted, and otherwise `cost_per_result`
  with a note that nobody checked the results.
- A run counts as failed when it was ended with `state: failed`; `failed_runs` is
  their number. A run has no kind, class or reporting team, so `by_kind`,
  `by_workload_class` and `by_team` leave failed runs out.
- `by_team` uses the team stored on the outcome. It is filled only on the
  organization surfaces, which can break usage down by team, and empty elsewhere.

People with `org.outcomes.verify` accept, reject or mark an outcome as reverted
in the **Recent outcomes** table of the organization's Value tab.

## GitHub Action

[The Tokevo action](../../../action/README.md) runs a factory with a budget, writes the cost on the pull request
and reports the merge with its runs. The workflow below needs no action and reports only the merge.

Report every merged pull request with its diff size. Store an inference key
of the team as `TOKEVO_API_KEY`; the Action runs on the same key the agents
used, so the outcome lands in that team.

```yaml
# .github/workflows/tokevo-outcome.yml
name: Report merged PR to Tokevo
on:
  pull_request:
    types: [closed]
jobs:
  report:
    if: github.event.pull_request.merged == true
    runs-on: ubuntu-latest
    steps:
      - name: Report the outcome
        env:
          TOKEVO_API_KEY: ${{ secrets.TOKEVO_API_KEY }}
          TOKEVO_URL: https://gateway.example.com
          PR: ${{ toJson(github.event.pull_request) }}
        run: |
          body=$(jq -n --argjson pr "$PR" --arg repo "$GITHUB_REPOSITORY" '{
            kind: "pr_merged",
            source: "github_action",
            external_id: ("github:" + $repo + "#" + ($pr.number|tostring)),
            repo: $repo,
            ref: $pr.merge_commit_sha,
            title: $pr.title,
            url: $pr.html_url,
            occurred_at: $pr.merged_at,
            metrics: { loc_added: $pr.additions, loc_deleted: $pr.deletions, files_changed: $pr.changed_files, review_comments: $pr.review_comments },
            window: { start: $pr.created_at, end: $pr.merged_at }
          }')
          curl -sS --fail -X POST "$TOKEVO_URL/v1/outcomes" \
            -H "Authorization: Bearer $TOKEVO_API_KEY" \
            -H "Content-Type: application/json" \
            -d "$body"
```

The window linkage records the key's usage between the PR's opening and its
merge, as exploratory evidence only. For attributed cost, have your agent keep
the `execution_id`s or the run id and send `execution_ids` or `run_ids` instead
of `window`. The [GitHub evidence adapter](token-economics.md#github-evidence)
does this from commit trailers.

## Reading your own reports

```
GET /v1/outcomes?start_date=2026-09-01&end_date=2026-09-30&kind=pr_merged&limit=50&offset=0
```

Lists the outcomes this credential reported — the key's when called with an
API key, the user's when called with a session — newest first, `{"data": [...],
"total": n, "limit": …, "offset": …}`. Org-wide reading is the value view.

## What it deliberately does not do

- **It is not a column on `token_usage`.** A usage row cannot know at write time
  which outcome it will belong to, so `usage_outcomes` is a separate table.
- **It does not infer outcomes.** Tokevo does not guess from a `client_name` or
  a header that something was merged; the reporter states it, with the API or
  `tokevo outcome record --file report.json`.
- **Members see their own value; admins see the organization's.** The same
  scope walls as the rest of the analytics family.
