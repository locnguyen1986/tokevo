package billing

import "tokevo/contract/billingcontract"

type AckPairForTest struct {
	Status int
	Code   string
}

func AcknowledgementPairsForTest(op string) map[AckPairForTest]bool {
	var src map[ackPair]bool
	switch billingcontract.AuthorizationOp(op) {
	case billingcontract.OpAuthorize:
		src = grantAcknowledged
	case billingcontract.OpCancel:
		src = cancelAcknowledged
	case billingcontract.OpStrand:
		src = strandAcknowledged
	default:
		panic("no acknowledgement set for operation " + op)
	}
	out := make(map[AckPairForTest]bool, len(src))
	for p, ok := range src {
		out[AckPairForTest(p)] = ok
	}
	return out
}
