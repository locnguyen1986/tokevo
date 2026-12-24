package usagetracking

import (
	"context"
	"testing"

	"tokevo/contract"
)

func TestPrincipalTeamID(t *testing.T) {
	withPrincipal := func(p contract.Principal, scope contract.ScopeRef) context.Context {
		return contract.ContextWithAuthorizedRequest(context.Background(),
			contract.AuthorizedRequest{Principal: p, Scope: scope})
	}

	t.Run("returns the credential's container", func(t *testing.T) {
		ctx := withPrincipal(contract.Principal{ID: 1, OrgID: 7, TeamID: 20}, contract.ScopeRef{})
		got := PrincipalTeamID(ctx)
		if got == nil || *got != 20 {
			t.Fatalf("team = %v, want 20", got)
		}
	})

	t.Run("ignores a request-derived team scope", func(t *testing.T) {
		ctx := withPrincipal(
			contract.Principal{ID: 1, OrgID: 7},
			contract.ScopeRef{Kind: contract.ScopeTeam, ID: 99},
		)
		if got := PrincipalTeamID(ctx); got != nil {
			t.Fatalf("team = %v, want nil; a request-derived scope must not attribute spend", got)
		}
	})

	t.Run("nil when there is no container", func(t *testing.T) {
		ctx := withPrincipal(contract.Principal{ID: 1, OrgID: 7}, contract.ScopeRef{})
		if got := PrincipalTeamID(ctx); got != nil {
			t.Fatalf("team = %v, want nil", got)
		}
	})

	t.Run("nil without an authorized request", func(t *testing.T) {
		if got := PrincipalTeamID(context.Background()); got != nil {
			t.Fatalf("team = %v, want nil", got)
		}
	})
}
