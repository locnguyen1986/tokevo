package capture

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGunzipAcceptsStoredAndProxyDecodedBytes(t *testing.T) {
	gz, err := gzipJSON(map[string]any{"capture_mode": "full"})
	require.NoError(t, err)
	require.True(t, IsGzip(gz))

	out, err := Gunzip(gz)
	require.NoError(t, err)
	require.JSONEq(t, `{"capture_mode":"full"}`, string(out))

	plain := []byte(`{"capture_mode":"full"}`)
	require.False(t, IsGzip(plain))
	out, err = Gunzip(plain)
	require.NoError(t, err)
	require.Equal(t, plain, out, "already-decoded bytes pass through unchanged")

	_, err = Gunzip([]byte{0x1f, 0x8b, 0x00})
	require.Error(t, err, "a truncated gzip member is still an error")
}
