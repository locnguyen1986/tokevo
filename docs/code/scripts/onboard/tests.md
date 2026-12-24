# scripts/onboard/tests

## fakegateway.py

In-memory stand-in for the Tokevo gateway: just the routes onboard.py uses.

### `__init__`

- `self.inbox = inbox`: an install on versioned prices: sync only fills Discovery
- `self.drafts: dict[int, str] = {}`: model id -> public id, before it has an offering
- `self.prices: dict[int, dict] = {}`: offering id -> {"open": price}
