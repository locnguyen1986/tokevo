# tokevo-web/tooling

## auth-pages.ts

### `AUTH_PAGES`

The pages of this app under /auth/, where auth's own API also lives. The dev server serves these itself and sends the rest to the gateway.

## installer-defaults.ts

### `DEFAULT_RELEASES_URL`

Where an installer fetches the CLI from unless told otherwise.

### `installerDefaults`

Vite copies public files verbatim; stamp the installer default explicitly. `releasesUrl` (build variable TOKEVO_INSTALLER_RELEASES_URL) lets a self-hosted web app point its installers at its own release source, for example `https://tokevo.example.com/cli`; the default is the latest GitHub Release. Users can still override it with TOKEVO_RELEASES_URL.

### `configureServer`

Use the same defaults under Vite as in the nginx/Pages build output.
