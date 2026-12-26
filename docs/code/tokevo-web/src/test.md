# tokevo-web/src/test

## dom.ts

A few helpers to use a rendered form by its labels and button names, without another dependency.

### `eventually`

Flushes React before each look. A wait inside one `act` would never see an update, because React applies them when `act` ends.
