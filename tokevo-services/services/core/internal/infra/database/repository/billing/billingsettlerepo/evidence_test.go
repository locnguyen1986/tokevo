package billingsettlerepo

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"tokevo/core/internal/domain/billing/billingsettle"
)

func TestEvidenceRoundTripKeepsTheJoinLabels(t *testing.T) {
	launch, session, upstream := "0123456789abcdef0123456789abcdef", "5b3c7d52-7e0a-4f0e-9a51-3f7c1b2a9d10", "req_011CUpstream"
	payload, err := json.Marshal(billingsettle.SettleRequest{Usage: billingsettle.UsageRow{
		Model: "gpt-5", LaunchID: &launch, ClientSessionID: &session, UpstreamRequestID: &upstream,
	}})
	require.NoError(t, err)
	got, err := decodeEvidence(string(payload))
	require.NoError(t, err)
	require.Equal(t, &launch, got.Usage.LaunchID)
	require.Equal(t, &session, got.Usage.ClientSessionID)
	require.Equal(t, &upstream, got.Usage.UpstreamRequestID)

	legacy, err := decodeEvidence(`{"Usage":{"Model":"gpt-5"}}`)
	require.NoError(t, err)
	require.Nil(t, legacy.Usage.LaunchID)
	require.Nil(t, legacy.Usage.ClientSessionID)
	require.Nil(t, legacy.Usage.UpstreamRequestID)
}
