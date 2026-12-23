package usagetracking

import (
	"context"

	"tokevo/contract"
)

func PrincipalTeamID(ctx context.Context) *uint {
	ar, ok := contract.AuthorizedRequestFromRequestContext(ctx)
	if !ok || ar.Principal.TeamID <= 0 {
		return nil
	}
	v := uint(ar.Principal.TeamID)
	return &v
}
