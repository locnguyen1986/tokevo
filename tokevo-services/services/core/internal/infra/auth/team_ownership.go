package auth

import (
	"context"

	"tokevo/core/internal/domain/people/rbac"
)

type TeamOwnershipTransferrer struct {
	Admin *RBACAdminClient
}

func (t TeamOwnershipTransferrer) TransferTeamOwnership(ctx context.Context, organizationID, teamID, fromUserID, toUserID, grantedBy uint) error {
	scopeID := teamID
	return t.Admin.TransferOwnershipInOrg(ctx, rbac.Scope{Kind: rbac.ScopeTeam, ID: &scopeID}, organizationID, fromUserID, toUserID, grantedBy)
}
