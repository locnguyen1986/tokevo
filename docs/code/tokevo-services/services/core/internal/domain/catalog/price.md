# tokevo-services/services/core/internal/domain/catalog/price

## price.go

Package price turns counts and price lines into money. Admission, settlement, the cost to serve, routing quotes and usage estimates all use it, so they cannot disagree on what a unit costs or on what a token class without a line of its own is charged at.

### `Units`

Units counts what a request used, by the unit that prices it.

### `chains`

chains lists, for a unit that may have no line, the units whose rate it is charged at instead, nearest first. Cached input is charged at what it would have cost uncached, so a price that omits a line never makes a token class free.

### `Line`

Line is the micro-USD amount of the unit's own line. A unit listed twice has the higher amount, so an estimate or a bound is never below the charge.

### `Rate`

Rate is the micro-USD amount the unit is charged at: its own line, or the first one in its chain. A line of zero is a decision and is kept.

### `Charged`

Charged is the price with a line for every token class it leaves out but still charges. It is for a price somebody pays. The cost to serve does not use it: what a provider bills for input it did not price is unknown.

### `PerUnit`

PerUnit is the USD price of one unit. Shift is exact where Div would round.

### `Cost`

Cost is the exact USD price of count units. A count of zero or less costs nothing.
