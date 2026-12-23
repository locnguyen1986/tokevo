package httpapi

import (
	"github.com/gin-gonic/gin"

	"tokevo/billing/internal/domain/billing"
	pkgdelegation "tokevo/contract/authz/delegation"
)

type SubjectResolver struct {
	Store billing.Store
}

const billingSubjectClaim = "tokevo.billing.subject_id"

func (r *SubjectResolver) Resolve(c *gin.Context) (string, error) {
	claims := claimsFrom(c)
	if claims == nil {
		return "", billing.ErrUnavailable("no verified delegation identity on this request")
	}
	if subject := claims.TokevoBillingSubjectID; subject != "" {
		if err := billing.ValidateSubjectID(subject); err != nil {
			return "", billing.ErrInvalidRequest("the delegation token's billing subject is malformed: " + err.Error())
		}
		return subject, nil
	}

	return "", &billing.ProtocolError{
		Code:   billing.CodePrincipalProvisioning,
		Status: 503,
		Message: "no billing subject is bound to this principal: the delegation token carries no " +
			billingSubjectClaim + " claim (A0 PB-3/PB-8/PP-2)",
		Rule:      "PP-2",
		Retryable: true,
	}
}

func claimsFrom(c *gin.Context) *pkgdelegation.Claims {
	v, ok := c.Get("delegation.claims")
	if !ok {
		return nil
	}
	claims, ok := v.(*pkgdelegation.Claims)
	if !ok {
		return nil
	}
	return claims
}
