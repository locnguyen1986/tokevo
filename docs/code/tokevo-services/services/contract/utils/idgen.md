# tokevo-services/services/contract/utils/idgen

## generator.go

### `GenerateSecureID`

GenerateSecureID generates a cryptographically secure ID with the given prefix and length This is a pure utility function that only handles the crypto and formatting logic

- `bytes := make([]byte, length*2) // Use more bytes to ensure we have enough entropy`: Use larger byte array for better entropy
- `bytes := make([]byte, length*2)`: Use more bytes to ensure we have enough entropy
- `const charset = "0123456789abcdefghijklmnopqrstuvwxyz"`: Generate alphanumeric string (numbers and lowercase letters only)

### `ValidateIDFormat`

ValidateIDFormat validates that an ID has the expected format (prefix_alphanumeric) This is a pure utility function that only handles format validation

- `suffix := id[len(expectedPrefix)+1:]`: Extract the suffix after the prefix and underscore
- `if len(suffix) == 0 {`: Check that suffix is not empty and contains only valid characters
- `for _, char := range suffix {`: Validate characters (numbers and lowercase letters only: 0-9, a-z)
