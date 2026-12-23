package delegation

import (
	"encoding/json"
	"testing"

	"github.com/golang-jwt/jwt/v5"

	"tokevo/contract/billingcontract"
)

func TestBillingClaimWireNamesMatchContract(t *testing.T) {
	raw, err := json.Marshal(Claims{
		TokevoPrincipalAPIKeyID:        "key-1",
		TokevoPrincipalCredentialClass: "inference",
		TokevoBillingSubjectID:         "org_0123456789abcdef",
	})
	if err != nil {
		t.Fatalf("marshal claims: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal claims: %v", err)
	}
	for name, want := range map[string]string{
		billingcontract.ClaimCredentialID:     "key-1",
		billingcontract.ClaimCredentialClass:  "inference",
		billingcontract.ClaimBillingSubjectID: "org_0123456789abcdef",
	} {
		got, ok := decoded[name]
		if !ok {
			t.Errorf("claim %q absent from the marshaled payload", name)
			continue
		}
		if got != want {
			t.Errorf("claim %q = %v, want %q", name, got, want)
		}
	}
}

func TestBillingClaimsAreOmittedWhenEmpty(t *testing.T) {
	raw, err := json.Marshal(Claims{TokevoPrincipalType: PrincipalUser})
	if err != nil {
		t.Fatalf("marshal claims: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal claims: %v", err)
	}
	for _, name := range []string{
		billingcontract.ClaimBillingSubjectID,
		billingcontract.ClaimCredentialClass,
		billingcontract.ClaimCredentialID,
	} {
		if _, present := decoded[name]; present {
			t.Errorf("claim %q must be omitted when empty", name)
		}
	}
}

func TestBillingClaimsDoNotRelaxTheTTLCap(t *testing.T) {
	if MaxTTLSeconds != 300 {
		t.Fatalf("MaxTTLSeconds = %d, want 300 (PB-11: claim additions may not relax the cap)", MaxTTLSeconds)
	}
	var claims Claims
	claims.RegisteredClaims = jwt.RegisteredClaims{}
	if claims.TokevoBillingSubjectID != "" {
		t.Fatal("zero-value Claims must carry no billing subject")
	}
}
