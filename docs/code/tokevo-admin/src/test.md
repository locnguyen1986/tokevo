# tokevo-admin/src/test

## dom.ts

Shared by the suites that render whole pages: what Radix needs from a browser that jsdom lacks, and a fake backend that records the requests a page sends.

### `fakeBackend`

Replaces fetch with `answer` and returns the list of requests, in order.
