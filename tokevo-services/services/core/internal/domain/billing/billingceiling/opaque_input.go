package billingceiling

const defaultOpaqueInputEnvelopeTokens int64 = 1024

func (c Config) inputEnvelopeTokens(bytes int64) int64 {
	if bytes > 0 {
		if c.OpaqueInputEnvelopeTokens != 0 {
			return c.OpaqueInputEnvelopeTokens
		}
		return defaultOpaqueInputEnvelopeTokens
	}
	return 0
}
