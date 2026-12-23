package billingsettle

import (
	"context"
	"fmt"

	"github.com/shopspring/decimal"

	"tokevo/contract/billingcontract"
	"tokevo/core/internal/domain/billing/billingattempt"
)

func (f *Finalizer) gather(ctx context.Context, a *billingattempt.Attempt) (Observed, servingIdentity, []FailedInteraction, string, error) {
	kids, err := f.providers.ListProviders(ctx, a.ExecutionID)
	if err != nil {
		return Observed{}, servingIdentity{}, nil, "", fmt.Errorf(
			"billingsettle: read the provider children of %s: %w", a.ExecutionID, err)
	}

	child := servingChild(kids)
	serving := servingIdentityOf(child)
	failed := failedInteractions(kids, child)

	if f.evidence != nil && child != nil && child.ProviderRequestID != nil && *child.ProviderRequestID != "" {
		obs, queryable, found, err := f.evidence.Lookup(ctx, child.ProviderKey, *child.ProviderRequestID)
		switch {
		case err != nil:
			f.log.Warn().Err(err).
				Str("execution_id", a.ExecutionID.String()).
				Str("provider", child.ProviderKey).
				Msg("could not query the provider for settlement evidence; falling back to the " +
					"child record committed before the call (AT-26)")
		case queryable && found:
			obs.EvidenceKind = billingcontract.EvidenceAuthoritative
			return obs, serving, failed, "provider", nil
		case queryable && !found:
			return Observed{
				RatedActualKnown: true,
				EvidenceKind:     billingcontract.EvidenceAuthoritative,
				RatedActual:      decimal.Zero,
			}, serving, failed, "provider_absent", nil
		}
	}

	if child != nil && child.RatedActualKnown && child.RatedActual != nil {
		return Observed{
			RatedActualKnown: true,
			EvidenceKind:     billingcontract.EvidencePartial,
			RatedActual:      *child.RatedActual,
			PromptTokens:     intOrZero(child.PromptTokens),
			CompletionTokens: intOrZero(child.CompletionTokens),
		}, serving, failed, "child_record", nil
	}

	return Observed{
		RatedActualKnown: false,
		EvidenceKind:     billingcontract.EvidenceAbsent,
	}, serving, failed, "none", nil
}

func failedInteractions(kids []billingattempt.ProviderAttempt,
	serving *billingattempt.ProviderAttempt) []FailedInteraction {
	var out []FailedInteraction
	for i := range kids {
		k := &kids[i]
		if serving != nil && k.ChildSeq == serving.ChildSeq {
			continue
		}
		if !k.RatedActualKnown || k.RatedActual == nil || !k.RatedActual.IsPositive() {
			continue
		}
		out = append(out, FailedInteraction{
			ChildSeq:       k.ChildSeq,
			ProviderKey:    k.ProviderKey,
			PricingVersion: k.PricingVersion,
			RatedActual:    *k.RatedActual,
		})
	}
	return out
}

type servingIdentity struct {
	ProviderKey    string
	PricingVersion string
}

func servingIdentityOf(child *billingattempt.ProviderAttempt) servingIdentity {
	if child == nil {
		return servingIdentity{}
	}
	return servingIdentity{ProviderKey: child.ProviderKey, PricingVersion: child.PricingVersion}
}

func servingChild(kids []billingattempt.ProviderAttempt) *billingattempt.ProviderAttempt {
	var last, lastOK *billingattempt.ProviderAttempt
	for i := range kids {
		k := &kids[i]
		if last == nil || k.ChildSeq > last.ChildSeq {
			last = k
		}
		if k.Billable || k.RatedActualKnown {
			if lastOK == nil || k.ChildSeq > lastOK.ChildSeq {
				lastOK = k
			}
		}
	}
	if lastOK != nil {
		return lastOK
	}
	return last
}

func intOrZero(v *int) int {
	if v == nil {
		return 0
	}
	return *v
}
