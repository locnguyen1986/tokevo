package auth

import (
	"context"
	"fmt"

	"tokevo/contract/serviceaccount"
)

func (c *RBACAdminClient) ServicePrincipalNames(ctx context.Context, after uint) ([]serviceaccount.PrincipalName, error) {
	var body struct {
		Data []serviceaccount.PrincipalName `json:"data"`
	}
	if err := c.directoryGet(ctx, fmt.Sprintf("users/service-principal-names?after=%d", after), &body); err != nil {
		return nil, err
	}
	return body.Data, nil
}

func (c *RBACAdminClient) AgentOrganization(ctx context.Context, principalUserID uint) (uint, bool, error) {
	if principalUserID == 0 {
		return 0, false, nil
	}
	names, err := c.ServicePrincipalNames(ctx, principalUserID-1)
	if err != nil {
		return 0, false, err
	}
	if len(names) == 0 || names[0].UserID != principalUserID || names[0].Deleted || names[0].OrganizationID == 0 {
		return 0, false, nil
	}
	return names[0].OrganizationID, true, nil
}
