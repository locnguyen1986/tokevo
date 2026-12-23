package server

import "testing"

func TestIdentityResponseServiceAccountName(t *testing.T) {
	const sa = "sa_0123456789abcdef0123"
	cases := map[string]struct {
		in   identityResponse
		want string
	}{
		"agent key":                 {identityResponse{AuthMethod: "api_key", ServiceAccountID: sa, Name: " invoice-reader "}, "invoice-reader"},
		"agent key, older auth":     {identityResponse{AuthMethod: "api_key", ServiceAccountID: sa}, ""},
		"agent key, malformed name": {identityResponse{AuthMethod: "api_key", ServiceAccountID: sa, Name: "Ada Lovelace"}, ""},
		"personal key never has it": {identityResponse{AuthMethod: "api_key", Name: "invoice-reader"}, ""},
		"session never has it":      {identityResponse{AuthMethod: "jwt", ServiceAccountID: sa, Name: "invoice-reader"}, ""},
	}
	for name, tc := range cases {
		if got := tc.in.serviceAccountName(); got != tc.want {
			t.Errorf("%s: serviceAccountName() = %q, want %q", name, got, tc.want)
		}
	}
}
