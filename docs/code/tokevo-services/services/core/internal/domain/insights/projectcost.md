# tokevo-services/services/core/internal/domain/insights/projectcost

Projects of an organization, their cost and the weekly summary ([ADR-0028](../../../../../../../adr/0028-projects-are-names-for-tags-and-keys.md)).

## projects.go

### `tagShape`

The rule of request tags, repeated because a domain package may not import the handler that owns it. A test beside the project handler compares the two.

## costs.go

### `Cell`

One group of requests with the same model, in the current or the previous window. A project cell counts each request once. The total cells count each request once for the organization, so project cells may add up to more.

### `outcomesOf`

A cell with a cost and no result keeps the count at zero and leaves the cost per result empty.

### `Service.monthCosts`

Skips the read when no project has a budget.

### `Service.Costs`

An archived project appears only for a window in which it has requests, so its past cost does not disappear from the page.

### `Service.Mine`

The names, budgets and costs of other projects never leave the service. There is no budget in this answer, because it is the administrator's plan.

## week.go

### `explain`

Requests: the change in their number at the old average cost. Models: the new number of requests at the old average cost of each model, less the same number at the old overall average. A model without requests in the week before counts at its own cost, so a new model is a change of models. The third part is what is left, so the three always add up to the change. There is no split when one of the two weeks is empty.

### `Service.LastWeek`

Budgets are for the calendar month that holds the last moment of the week, up to that moment.
