# tokevo-services/services/core/internal/domain/people/signinsettings

## signinsettings.go

Package signinsettings is core's view of the auth service's sign-in policy: which Tokevo-served methods are on, which the deployment can serve at all, and the console's overrides. Core does not own these switches (tokevo-auth does, next to its own data, and enforces them on every request); this package is the port the platform console's typed endpoint uses to read and change them, so the handler depends on no infrastructure package.

### `Switches`

Switches is one value per Tokevo-served switch.

### `Switches.Get`

Get reads a switch by its name: password, email_code, self_signup or admin_second_factor. The last one is a requirement for platform administrators and never a way in.

### `State`

State is the auth service's live sign-in policy.

### `State.Effective`

Effective is what is on right now.

### `State.Capable`

Capable is what the deployment can serve at all (Keycloak, mail and signing secrets configured). A switch that is not capable cannot be turned on.

### `State.Defaults`

Defaults are the deployment's own env switches.

### `State.Overrides`

Overrides are the console's choices; a missing key means "use the default".

### `State.NotConfigured`

NotConfigured says, for each switch that is not capable, what is missing.

### `Error`

Error is a refusal the auth service answered with, carrying its stable code so the console can show it.

### `Client`

Client reads and writes the auth service's sign-in overrides.

### `Client.Put`

Put stores overrides for the named switches and returns the new state.

### `Client.Reset`

Reset removes the overrides for the named switches, or every override when none are named, so those switches return to their env default.
