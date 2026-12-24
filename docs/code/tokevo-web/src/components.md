# tokevo-web/src/components

## brand-logo.tsx

### `BrandLogo`

Thin adapter over the shared `@tokevo/ui` lockup for the customer app's older call sites, which size the logo through `className` (a height) and ask for the mark alone with `markOnly`. Colour is inherited, so each surface decides: the CLI auth pages are hard-coded light cards and pass an explicit text colour; the dark app root relies on the sidebar foreground.

## not-found-page.tsx

### `NotFoundPage`

The router's answer to a path no route claims. Old administration URLs land here as well: the platform console moved to its own origin, an organization's own pages live under People, Analytics and Organization, and a person's own under Account — say so instead of showing a bare "Not Found".

## organization-welcome.tsx

### `start`

Someone who has not used Tokevo yet continues from Home on the setup page. Whoever followed a link to another page stays there.

## route-error.tsx

### `RouteError`

What a route shows when its access check, its code or its page failed to load.

## route-pending.tsx

### `RoutePending`

Shown in place of a route while its code-split chunk (or loader) is still arriving, and only after the router's default pending delay, so a fast navigation keeps the previous page on screen instead of flashing this.
