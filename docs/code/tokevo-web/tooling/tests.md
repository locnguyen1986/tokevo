# tokevo-web/tooling: tests

## installer-defaults.test.ts

Only remove the exact temporary fixture directories created by this test.

### `shellProcessTimeout`

Cold PowerShell module loading can exceed Vitest's 5s default on hosted Linux runners. Keep the process deadline shorter than the test deadline so hung shells are terminated and reported by spawnSync, not left running.

### `downloadCases`

[stamped default, TOKEVO_RELEASES_URL, --releases-url / -ReleasesUrl, expected source]

### `installer release source defaults`

- `expect(output).toBe(renderInstaller(original, origin));`: Only the default changes; overrides, checksum verification and auth handling remain in the installer.
- `` const script = ` ``: Stop at the first download: never install a binary, change PATH, write user configuration, or launch authentication in a regression test.
- `` const stubs = ` ``: Simulate a supported platform on any host and fail the first download. The complete installer runs, but never installs or authenticates anything.
- `env: { ...process.env, TOKEVO_RELEASES_URL: envOverride, TOKEVO_DEBUG: "1" },`: TOKEVO_DEBUG shows the download details (the resolved release source) that a normal install keeps quiet.

## oauth-analytics.test.ts

A successful initialization removes the listener, so each test can start from an independent callback document without retaining a pending handler.

### `html`

Execute the actual pre-React HTML, not a reimplementation of its guard.

### `builtWith`

What the build does with VITE_GA_ID.
