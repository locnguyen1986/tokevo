package auth

import (
	"context"

	"tokevo/core/internal/domain/people/rbac"
)

type OrgOwnershipTransferrer struct {
	Admin *RBACAdminClient
}

func (t OrgOwnershipTransferrer) TransferOrgOwnership(ctx context.Context, orgID, fromUserID, toUserID, grantedBy uint) error {
	scopeID := orgID
	return t.Admin.TransferOwnership(ctx, rbac.Scope{Kind: rbac.ScopeOrg, ID: &scopeID}, fromUserID, toUserID, grantedBy)
}
