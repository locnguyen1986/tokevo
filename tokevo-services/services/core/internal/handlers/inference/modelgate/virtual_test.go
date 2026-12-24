package modelgate

import (
	"context"
	"testing"

	"tokevo/contract"
	domainmodel "tokevo/core/internal/domain/catalog/model"
)

type stubVirtuals map[string]bool

func (s stubVirtuals) Lookup(_ context.Context, requested string) (*domainmodel.VirtualModel, bool) {
	if s[requested] {
		return &domainmodel.VirtualModel{PublicID: requested, Enabled: true}, true
	}
	return nil, false
}

func TestVirtualModelIsNeverExempted(t *testing.T) {
	g := New(&fakeResolver{}, fakeKeys{}, DefaultDialects()...).WithVirtualModels(stubVirtuals{"acme/medium": true})
	for _, path := range []string{"/v1/chat/completions", "/v1/messages", "/v1/responses"} {
		if got := run(t, g, path, `{"model":"acme/medium","messages":[]}`, true, contract.PrincipalAPIKey); got.exempt {
			t.Fatalf("%s: a virtual model was exempted as unknown", path)
		}
		if got := run(t, g, path, `{"model":"acme/ghost","messages":[]}`, true, contract.PrincipalAPIKey); !got.exempt {
			t.Fatalf("%s: an unknown id was not exempted", path)
		}
	}
}
