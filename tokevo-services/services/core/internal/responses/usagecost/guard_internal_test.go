package usagecost

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestValidNumberRefusesEverythingEncodingJSONWouldRefuse(t *testing.T) {
	refused := []string{
		"", "-", "NaN", "Inf", "-Inf", "null",
		"1e5", "1E5", "1e-5",
		"1.2.3", "--1", "0x10", "1 000", "1,000",
		".5", "1.", "+1", " 1", "1 ", "1_000",
	}
	for _, s := range refused {
		require.False(t, validNumber(s), "%q must be refused", s)
	}

	accepted := []string{
		"0", "-0", "1", "-1", "1.5", "-1.5",
		"0.000000000001", "1234567890123456789012.123456789012",
		"9223372036854775807", "-9223372036854775808",
	}
	for _, s := range accepted {
		require.True(t, validNumber(s), "%q must be accepted", s)
		_, err := json.Marshal(struct {
			N json.Number `json:"n"`
		}{N: json.Number(s)})
		require.NoError(t, err, "the guard accepted %q but encoding/json refuses it", s)
	}
}
