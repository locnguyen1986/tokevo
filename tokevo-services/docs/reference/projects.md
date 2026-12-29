# Projects and the weekly summary

What each project of an organization costs, and what changed last week. The reasons are in [ADR-0028](../../../docs/adr/0028-projects-are-names-for-tags-and-keys.md), the customer guide is [Projects](../../../tokevo-docs/content/docs/getting-started/projects.mdx).

A project is a name with up to 50 sources. A source is a [request tag](tags.md) or the id of an API key, and belongs to one project at most. A repository is the tag `repo:<owner>/<name>`.

## API

The administrator paths are under `/v1/admin/active-org`. They need `org.admin` and a session or a management key.

| Method and path | What |
|---|---|
| `GET /projects` | Every project, archived ones included, without costs |
| `POST /projects` | Create: `name`, `monthly_budget_usd` (optional, a decimal string), `sources` (`kind`, `value`, `label`) |
| `PUT /projects/{id}` | Replace the name, the budget and the sources |
| `POST /projects/{id}/archive`, `/unarchive` | Put away and bring back |
| `GET /projects/costs` | Cost and requests of each project, of the organization and of what is in no project, beside the window before |
| `GET /projects/{id}/costs` | One project by team and by model |
| `GET /projects/suggestions` | The ten dearest `repo:` tags of the last 30 days that no project has |
| `GET /weekly-summary` | The last complete week |
| `PUT /weekly-summary/settings` | `{"email_admins": true, "email_unusual_days": true}`; the second can be left out and then stays as it is |

`GET /v1/usage/active-org/projects` is for every member. It has the projects in which the caller has requests in the window, with the caller's own part. It has no budget and no other person. `cost_usd` and `requests` of the whole project are included only when the organization's `member_usage_transparency` feature is on. An organization that began as somebody's personal one, such as the first one of Tokevo Lite, has that feature off until a platform administrator turns it on.

`start_date` and `end_date` work as in Analytics: a day, which is included, or an RFC 3339 time. The default is the last 30 days and the longest window is 92 days. A longer one answers `400`.

A name or a source that is taken answers `409`, and the message names the project that has the source.

## How cost is counted

- The source is `token_usage`, matched by `tags` or `api_key_id`. The amounts are the recorded cost at catalog prices, not a wallet debit.
- A request counts once in a project, also when several sources match.
- A request that matches two projects counts in both, and once in `total`. `unassigned` is what matches no project.
- A change of sources applies to past requests too.
- An archived project keeps its sources. It is listed in the costs only for a window in which it has requests. Its name is free for a new project.
- The team is that of the API key. Requests of a key without a team have an empty name.

## Budget

`monthly_budget_usd` is compared with the cost of the current calendar month in UTC. `budget_state` is `near` from 80% and `over` above 100%. A project budget never stops a request. [Usage limits](../architecture/usage-budgets.md) do that.

## Outcomes

`outcomes` counts the merged pull requests and closed tickets that were reported in the window and linked to a request of the project ([value outcomes](value-outcomes.md)). A request belongs to one outcome at most, and requests up to 31 days before the window are searched. Zero can mean that nobody reports outcomes.

Rejected, reverted and pending outcomes are not counted. `cost_per_pull_request` and `cost_per_ticket` divide what the project itself spent on that kind of outcome by the count. Rejected and reverted ones stay in the cost. Both are `null` when the count is zero.

## Weekly summary

The week runs from Monday to Monday in UTC and is always the last complete one. It is computed when it is asked for, so nothing is stored.

`explained` splits the change of a project, and of the whole organization:

| Part | Meaning |
|---|---|
| `requests_usd` | More or fewer requests, at the average cost of the week before |
| `models_usd` | The same number of requests on dearer or cheaper models |
| `other_usd` | The rest: the size of requests, cache use and prices |

The three add up to the change. It is `null` when one of the two weeks has no requests.

The Overview tab of Insights shows this week ([ADR-0037](../../../docs/adr/0037-insights-opens-with-the-week.md)). It reads spend worth a look and the cost of results from the [analytics endpoints](usage-metering.md), not from this one.

`grew` and `shrank` have at most five projects each. `budgets` has the projects at 80% or more of their budget, for the month in which the week ends, up to the end of the week.

## Weekly email

Off by default, for each organization (`org_usage_report_settings.email_weekly`). The background job of the [monthly reports](usage-reports.md) sends it from six hours after the week ends, for at most three days, to the owners and admins. It has a link to `/insights?view=overview` and no figures. An organization without requests in that week gets none.

It uses the notification SMTP settings (`TOKEVO_NOTIFICATION_SMTP_*` and `TOKEVO_NOTIFICATION_APP_URL`). A failed email is tried five times, ten minutes apart, and only for the recipients that were not reached.

## Email about unusual spending

Off by default, for each organization (`org_usage_report_settings.email_unusual_days`). The same job checks every five minutes whether today or yesterday is an [unusual day](usage-metering.md#forecast-and-unusual-days) for the whole organization, and emails the owners and admins at most once for each day. The email has a link to Analytics and no figures. It uses the same SMTP settings and the same retries as the weekly email.

It is a notice, not a limit: requests go on. A [budget](../architecture/usage-budgets.md) can stop them.

Changes to projects are in the audit log under `organization_projects`, and the email settings under `organization_weekly_summary`.
