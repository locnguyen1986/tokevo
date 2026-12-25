# tokevo-web/src/components/settings

## authenticator-settings.tsx

### `AuthenticatorSettings`

A 404 means that another directory checks the passwords. The page then explains that, because the entry in the account menu is the same on every deployment.

## preferences-settings.tsx

### `PreferencesSettings`

PreferencesSettings carries exactly one control: the theme.

It used to render the per-user personalization object the retired settings API stored — nickname, occupation, custom instructions, web search, code execution, request tracing. That object fed a server-side prompt-injection pipeline, and Tokevo is now a faithful API router: what the caller sends is what the provider receives. The settings API and the pipeline behind it are gone, so the controls that wrote to them are gone with it.

Theme stays because it never went to the server: ThemeProvider keeps it in localStorage, per device.

Privacy below is static prose. The page is part of the Account area (/account/preferences).
