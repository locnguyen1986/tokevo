# tokevo-services/services/contract/utils/platformerrors: tests

## errors_test.go

### `TestNewError_DefaultUUIDIsRealUUID`

- `err := NewError(context.Background(), LayerRepository, ErrorTypeInternal, "x", nil, "")`: When a caller passes "" for customUUID, NewError used to set the literal "auto-generated-uuid" — making error responses uncorrelatable to a call site. The fix is uuid.NewString(); guard the contract.

### `TestAsErrorWithUUID_ReplacesPlaceholderOnWrap`

- `inner := &PlatformError{UUID: placeholderUUID, Type: ErrorTypeInternal, Message: "deep"}`: A wrapped PlatformError that still carries the legacy placeholder (e.g. an error in flight from a deploy that crossed the change) should be replaced with the explicit uuid passed to AsErrorWithUUID.

### `TestNewError_NoLiteralPlaceholderInOutput`

- `for i := 0; i < 100; i++ {`: Belt-and-braces: the literal "auto-generated-uuid" must not appear in any default-UUID output. Catches accidental regression of the const.
