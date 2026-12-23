package billinggeneration_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"tokevo/core/internal/domain/billing/billinggeneration"
)

func TestDeriveStatus(t *testing.T) {
	cases := []struct {
		name          string
		hasAttempt    bool
		state         string
		admissionKind string
		hasResolution bool
		want          billinggeneration.Status
	}{
		{
			name: "no attempt at all is a request billing never admitted",
			want: billinggeneration.StatusNotBilled,
		},
		{
			name:          "a settled credit-authorized attempt is final",
			hasAttempt:    true,
			state:         "SETTLED",
			admissionKind: "CREDIT_AUTHORIZED",
			hasResolution: true,
			want:          billinggeneration.StatusFinal,
		},
		{
			name:          "a released credit-authorized attempt is ALSO final: zero is a decided charge",
			hasAttempt:    true,
			state:         "SETTLED",
			admissionKind: "CREDIT_AUTHORIZED",
			hasResolution: true,
			want:          billinggeneration.StatusFinal,
		},
		{
			name:          "an in-flight credit-authorized attempt is pending, not zero",
			hasAttempt:    true,
			state:         "PROVIDER_ACCEPTED",
			admissionKind: "CREDIT_AUTHORIZED",
			want:          billinggeneration.StatusPending,
		},
		{
			name:          "an UNCERTAIN attempt is pending: the finalizer has not resolved it",
			hasAttempt:    true,
			state:         "UNCERTAIN",
			admissionKind: "CREDIT_AUTHORIZED",
			want:          billinggeneration.StatusPending,
		},
		{
			name:          "a shadow attempt is not billed, resolution or not",
			hasAttempt:    true,
			state:         "SETTLED",
			admissionKind: "SHADOW",
			hasResolution: true,
			want:          billinggeneration.StatusNotBilled,
		},
		{
			name:          "an unsettled shadow attempt is ALREADY not billed: the answer cannot change",
			hasAttempt:    true,
			state:         "PROVIDER_ACCEPTED",
			admissionKind: "SHADOW",
			want:          billinggeneration.StatusNotBilled,
		},
		{
			name:          "a free-status admission is not billed",
			hasAttempt:    true,
			state:         "SETTLED",
			admissionKind: "FREE_STATUS_APPROVED",
			hasResolution: true,
			want:          billinggeneration.StatusNotBilled,
		},
		{
			name:          "CANCELLED outranks admission kind: no provider was ever contacted",
			hasAttempt:    true,
			state:         "CANCELLED",
			admissionKind: "CREDIT_AUTHORIZED",
			want:          billinggeneration.StatusCancelled,
		},
		{
			name:          "a cancelled shadow attempt is cancelled too",
			hasAttempt:    true,
			state:         "CANCELLED",
			admissionKind: "SHADOW",
			want:          billinggeneration.StatusCancelled,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := billinggeneration.DeriveStatus(tc.hasAttempt, tc.state, tc.admissionKind, tc.hasResolution)
			require.Equal(t, tc.want, got)
		})
	}
}

func TestScopeValidity(t *testing.T) {
	require.False(t, billinggeneration.Scope{}.Valid())
	require.True(t, billinggeneration.Scope{OrganizationID: 1}.Valid())
	require.True(t, billinggeneration.Scope{BillingSubjectID: "org_0000000000000001"}.Valid())
}
