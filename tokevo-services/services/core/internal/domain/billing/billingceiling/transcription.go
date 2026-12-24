package billingceiling

import (
	"fmt"

	"github.com/shopspring/decimal"

	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/catalog/price"
)

// computeTranscription is Compute for DialectTranscription.
//
// A duration-billed transcription has no token side at all: its cost is the
// per_1k_audio_input_seconds line for the audio's duration, plus any
// per_request line. The caller's AudioInputSeconds is already an upper bound
// (the producer derives it from the upload's size or from the audio it
// relayed), so nothing is inflated here; the safety margin exists for
// heuristic token estimates, and a duration bound is not one.
func computeTranscription(in Input, lines map[domainmodel.PriceUnit]domainmodel.MicroUSD, q Quote) Quote {
	if in.Units.AudioInputSeconds <= 0 {
		return unboundable(in, "a transcription must declare an upper bound on its audio duration; "+
			"an unbounded duration is an unbounded cost")
	}
	total := decimal.Zero
	if rate, ok := lines[domainmodel.Per1KAudioInputSeconds]; ok {
		total = total.Add(price.Cost(domainmodel.Per1KAudioInputSeconds, rate, in.Units.AudioInputSeconds))
	}
	if rate, ok := lines[domainmodel.PerRequest]; ok {
		n := in.Units.Requests
		if n <= 0 {
			n = 1
		}
		total = total.Add(price.Cost(domainmodel.PerRequest, rate, n))
	}
	q.Amount = atCanonicalScale(total)
	if q.Amount.GreaterThan(maxRepresentableAmount) || q.Amount.GreaterThan(maxSettleableAmount) {
		return unboundable(in, fmt.Sprintf(
			"the computed ceiling of %s for %d seconds of audio cannot be held or settled",
			q.Amount, in.Units.AudioInputSeconds))
	}
	if q.Amount.IsZero() {
		q.Outcome = OutcomeFree
	} else {
		q.Outcome = OutcomePriced
	}
	q.raiseHold(in.HoldFloor)
	q.pricedUnits = Units{Requests: in.Units.Requests, AudioInputSeconds: in.Units.AudioInputSeconds}
	q.PricingVersion = PricingVersionOf(in.Catalog.Lines)
	q.Snapshot = snapshotOf(in, in.Config.safetyBP(), q)
	return q
}
