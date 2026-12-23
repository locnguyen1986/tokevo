# tokevo-web/src/hooks

## use-debounce.ts

### `useDebounce`

Debounce a value by a specified delay. Returns the debounced value that only updates after the delay has passed without any new changes.

## use-email-login-link.ts

### `useEmailLoginLink`

Reads `#c=…&s=…` from an emailed sign-in link once, then removes the fragment from the address bar and history so the secret is not left in the tab or shared by copying the URL.

## use-link-token.ts

### `useLinkToken`

Reads the signed token from the URL fragment once, then removes the fragment from the address bar and history so the token is not left behind in the tab or shared by copying the URL.

## use-login-methods.ts

### `soleIdentityProvider`

The single identity provider a sign-in button can jump straight to, or null when the visitor has a choice to make (several providers, or the password form) and should see the sign-in dialog instead.
