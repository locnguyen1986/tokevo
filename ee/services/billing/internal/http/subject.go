package httpapi

import (
	"github.com/gin-gonic/gin"

	"tokevo/billing/internal/domain/billing"
	pkgdelegation "tokevo/contract/authz/delegation"
)

// SubjectResolver maps a verified gateway identity onto a billing subject.
//
// The payer is the `tokevo.billing.subject_id` claim the gateway signs, and there
// is NO second path. The numeric `tokevo.principal.organization_id` claim is not
// one: BS-3 forbids storing, indexing, joining on or accepting either numeric org
// id, because the value is ambiguous between two independently-sequenced tables,
// and PB-8 says it addresses an RBAC scope, not a payer. Resolving it through an
// alias would be the same mistake with one more step.
//
// So when the claim is absent the answer is 503 `principal_provisioning` — not a
// guess and not a 402. A0 PP-2 fixes that status for a principal whose
// provisioning is incomplete, and AZ-31 forbids conflating it with "buy more
// credits".
type SubjectResolver struct {
	Store billing.Store
}

// billingSubjectClaim is the claim name A0 PB-7 fixes.
const billingSubjectClaim = "tokevo.billing.subject_id"

// Resolve returns the billing subject for the current request.
func (r *SubjectResolver) Resolve(c *gin.Context) (string, error) {
	// The claims are the ones AcceptGatewayJWT verified on this request; without
	// them there is no identity to resolve.
	claims := claimsFrom(c)
	if claims == nil {
		return "", billing.ErrUnavailable("no verified delegation identity on this request")
	}
	if subject := claims.TokevoBillingSubjectID; subject != "" {
		// Validated EXACTLY, with no normalisation. BS-2 makes the subject an
		// opaque, case-sensitive string, so trimming whitespace off a signed claim
		// would mean validating one string and billing another.
		if err := billing.ValidateSubjectID(subject); err != nil {
			return "", billing.ErrInvalidRequest("the delegation token's billing subject is malformed: " + err.Error())
		}
		return subject, nil
	}

	// The honest answer is that the binding is missing, which is exactly what PP-2
	// fixes at 503 + Retry-After — never 402, because this is a platform-side gap
	// and not a credit problem (AZ-31).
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
