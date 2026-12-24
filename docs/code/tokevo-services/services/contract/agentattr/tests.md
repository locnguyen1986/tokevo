# tokevo-services/services/contract/agentattr: tests

## agentattr_test.go

### `TestIdentityGroupsEquivalentSpellingsAndSeparatesBuiltins`

- `c := Identity(TypeCustom, "ｓupport assistant")`: fullwidth s folds under NFKC
