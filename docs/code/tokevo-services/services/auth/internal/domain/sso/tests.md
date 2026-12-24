# tokevo-services/services/auth/internal/domain/sso: tests

## sso_test.go

### `TestCheckAccountProvenance`

- `store := &mem{history: map[string][]string{AliasFor(7): {"acme.example", "acme.test"}, AliasFor(8): {"globe...`: Org 7's connection once covered acme.test and acme.example; org 8's has since been deleted, but its history stays.
