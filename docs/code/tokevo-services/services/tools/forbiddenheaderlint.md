# tokevo-services/services/tools/forbiddenheaderlint

## main.go

Command forbiddenheaderlint checks that no core handler reads raw auth-bearing headers (Authorization, X-API-Key, X-Auth-Method, X-Principal-\*, X-User-\*, X-Scopes). Those reads belong on the gateway side, where credentials are validated. scanRoots and gatewayOwnedPrefixes below draw the line.

Usage:

```text
go run ./forbiddenheaderlint [-root <dir>] [-check]
```

```text
-root  path to services/ (default: ".")
-check exit non-zero on findings
```

Findings tolerated by core/grandfather/forbidden_header_reads.txt (one path per line, relative to services/) do not fail -check. The list is monotone-shrinking; adding requires reviewer approval.

### `forbiddenHeaderNames`

forbiddenHeaderNames lists the auth-bearing header names that core handlers must not read.

### `gatewayOwnedPrefixes`

gatewayOwnedPrefixes lists path prefixes that serve the gateway side. Files under these are exempt — the gateway legitimately reads Authorization and similar headers.

- `"core/internal/handlers/platform/middleware/accept_gateway_jwt",`: AcceptGatewayJWT middleware reads the gateway-minted delegation JWT off the Authorization header. This is the one place inside core handlers that legitimately reads it.

### `scanRoots`

scanRoots restricts the walker to the trees that hold core-side handlers + routes. Restricting the walker keeps run time low.

### `readGrandfather`

- `if i := strings.Index(line, "#"); i >= 0 {`: Accept "\<path>" or "\<path>  # comment".

### `scan`

- `forbiddenSet[strings.ToLower(h)] = true`: Also tolerate canonical / lowercase variants.
- `if method == "Get" && !receiverHasHeader(call.Fun) {`: `Get` is too generic — only flag when the receiver chain includes ".Header" so we hit c.Request.Header.Get("...") but not e.g. map.Get.

### `receiverHasHeader`

receiverHasHeader walks a selector chain and reports whether any segment is named "Header". Catches c.Request.Header.Get(...) without false-positiving plain map .Get reads.
