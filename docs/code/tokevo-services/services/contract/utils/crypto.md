# tokevo-services/services/contract/utils/crypto

## crypto.go

### `EncryptString`

EncryptString encrypts plaintext using AES-GCM with the given secret key

- `key := []byte(secret)`: Ensure the key is 32 bytes for AES-256
- `paddedKey := make([]byte, 32)`: Pad the key to 32 bytes
- `key = key[:32]`: Truncate the key to 32 bytes

### `DecryptString`

DecryptString decrypts ciphertext using AES-GCM with the given secret key

- `key := []byte(secret)`: Ensure the key is 32 bytes for AES-256
- `paddedKey := make([]byte, 32)`: Pad the key to 32 bytes
- `key = key[:32]`: Truncate the key to 32 bytes

## rotation.go

### `DecryptWithPrevious`

DecryptWithPrevious keeps legacy records readable during a bounded key rotation. Errors never include plaintext, ciphertext or key material.

### `Reencrypt`

Reencrypt verifies both the old record and the new record before returning a versioned ciphertext. Persistence must use a compare-and-swap transaction.

### `keyVersion`

- `normalized := make([]byte, 32)`: Match the legacy AES key normalization; equivalent keys have one version.
