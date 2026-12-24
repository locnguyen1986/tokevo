package usage

import (
	"testing"

	"tokevo/core/internal/domain/usage/tokenusage"
)

func TestScopedMemberRowCarriesAgentLabel(t *testing.T) {
	got := toAdminUserUsageDetailValue(tokenusage.UserUsageDetail{UserID: "50", Name: "invoice-reader", PrincipalKind: tokenusage.PrincipalKindAgent})
	if got.Name != "invoice-reader" || got.PrincipalKind != "agent" || got.Email != "" {
		t.Fatalf("agent row: %+v", got)
	}
	person := toAdminUserUsageDetailValue(tokenusage.UserUsageDetail{UserID: "9", Email: "ada@acme.test", Name: "Ada"})
	if person.PrincipalKind != "" || person.Email != "ada@acme.test" {
		t.Fatalf("person row: %+v", person)
	}
}
