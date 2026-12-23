# tokevo-web/src/components/profile: tests

## api-key-binding.test.ts

### `bindingPresentation`

- `const pending = bindingPresentation(key({ binding_state: "pending_org" }));`: Both mean "no payer" and mean opposite things. Collapsing them into one flag would tell a user whose org is mid-provisioning to go and bind a key the system is about to bind itself.
- `const out = bindingPresentation(key());`: Assuming "bound" hides a key that cannot serve traffic; assuming "unbound" puts a migrate button on every key in a deployment whose auth service predates A2b and has no bind endpoint.
