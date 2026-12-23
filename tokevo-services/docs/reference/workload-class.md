# Workload class — `X-Tokevo-Workload-Class`

A request header a caller sets to say what **kind of work** a request was, so
analytics can compare cost per outcome across classes of work and not only
across models. Recorded on the usage fact (`token_usage.workload_class`) and
grouped in every analytics breakdown and activity split. The vocabulary is
open: any label of the right shape is accepted.

## Sending it

```
POST /v1/chat/completions
Authorization: Bearer sk_live_…
X-Tokevo-Workload-Class: agentic/code-review
```

Any of the three inference dialects (`/v1/chat/completions`, `/v1/messages`,
`/v1/responses`) and the image routes accept it. The body is forwarded to the
provider unchanged; the header is read by Tokevo and not forwarded.

Rules, enforced by the collector and pinned by the column's CHECK:

| Rule | Why |
|---|---|
| Lower-cased and trimmed | `Reasoning` and `reasoning` must not be two classes. |
| `^[a-z0-9][a-z0-9._:/-]{0,63}$` — at most 64 characters | Bounded, indexable, safe in a URL and a CSV. |
| Anything else is **dropped**, not rejected | The request still serves and meters; the class is NULL. A malformed tag must never fail an inference call or a usage batch. |
| At most 200 distinct labels per organization per UTC day; later ones are stored as `other` | Bounds the number of groups. |
| Absent → NULL | Shown as "No workload class" in breakdowns. |

## The starter vocabulary

A suggestion, not a validation list.

| Class | Use it for |
|---|---|
| `simple` | Single-turn lookups, classification, extraction, short rewrites. |
| `standard` | Ordinary chat and completion, moderate context. |
| `complex` | Long-context synthesis, multi-document reasoning. |
| `reasoning` | Requests that deliberately buy thinking tokens (extended reasoning, chain-of-thought). |
| `agentic` | Tool-using loops, multi-step tasks, coding agents. |

Sub-classes are yours: `agentic/code-review`, `standard/support-chat`,
`simple/embeddings-prep`. The breakdown groups on the exact string, so pick a
convention and keep it.

## Reading it back

- **Analytics** — every surface's *Breakdown* and *Activity → Split by* offer
  "Workload class". Rows read from the fact table for the window (same rule as
  reliability), so the figures are exact rather than rolled up. A class cannot
  be used as a *filter* on the rollup-backed totals, which is why the row is
  not clickable into a chip.
- **API** — `GET …/analytics/breakdown?by=workload_class` and
  `GET …/analytics/series?group_by=workload_class` on any analytics surface.

The [FOCUS export](focus-export.md) does not carry the class.

## What it is not

It is not a routing input. Tokevo does not pick a model from the class; the
class records what the caller said the work was, so the cost of that work can
be compared afterwards.
