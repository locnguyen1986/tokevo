# tokevo-services/services/core/cmd/core

## main.go

### `refuseLegacyAuthEnv`

refuseLegacyAuthEnv enforces one rule: core must not see the JWT_SIGNING_SECRET / KEYCLOAK_\* env. The only auth path on core is AcceptGatewayJWT verifying delegation tokens via JWKS.

OAuth proxy discovery and impersonation use independently scoped inputs.
