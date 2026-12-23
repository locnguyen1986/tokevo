package server

import "testing"

func TestIdentityResponseCaptureCap(t *testing.T) {
	const sa = "sa_0123456789abcdef0123"
	cases := map[string]struct {
		in   identityResponse
		want string
	}{
		"agent key, off":            {identityResponse{AuthMethod: "api_key", ServiceAccountID: sa, CaptureCap: "off"}, "off"},
		"agent key, metadata only":  {identityResponse{AuthMethod: "api_key", ServiceAccountID: sa, CaptureCap: "metadata_only"}, "metadata_only"},
		"agent key, inherit":        {identityResponse{AuthMethod: "api_key", ServiceAccountID: sa, CaptureCap: "inherit"}, ""},
		"agent key, older auth":     {identityResponse{AuthMethod: "api_key", ServiceAccountID: sa}, ""},
		"agent key, unknown value":  {identityResponse{AuthMethod: "api_key", ServiceAccountID: sa, CaptureCap: "paranoid"}, "off"},
		"personal key never has it": {identityResponse{AuthMethod: "api_key", CaptureCap: "off"}, ""},
		"session never has it":      {identityResponse{AuthMethod: "jwt", ServiceAccountID: sa, CaptureCap: "off"}, ""},
	}
	for name, tc := range cases {
		if got := tc.in.captureCap(); got != tc.want {
			t.Errorf("%s: captureCap() = %q, want %q", name, got, tc.want)
		}
	}
}
