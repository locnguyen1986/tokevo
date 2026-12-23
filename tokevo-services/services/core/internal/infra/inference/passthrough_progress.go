package inference

import "time"

// usageProgressInterval is the least time between two reports for one stream.
// Some providers restate their running total on every chunk.
const usageProgressInterval = 10 * time.Second

// usageProgress reports what a provider says a stream has used while the stream
// is still running, so a core that dies before the end leaves a record of it.
//
// Anthropic reports the input side on the first event, and providers with
// continuous usage restate their total as they go. OpenAI reports nothing before
// the last chunk, and that stream has no progress to report.
type usageProgress struct {
	report func(PassthroughUsage)
	now    func() time.Time
	last   time.Time
}

func newUsageProgress(report func(PassthroughUsage)) *usageProgress {
	if report == nil {
		return nil
	}
	return &usageProgress{report: report, now: time.Now}
}

// observe reports the running total after an event that carried usage. It leaves
// out a stream that has finished, whose usage is about to be settled, and a total
// that cannot be charged from: a contradiction, or a provider's own estimate.
func (p *usageProgress) observe(ledger *sseUsageLedger, env *wireEnvelope) {
	if p == nil || !env.hasUsage() {
		return
	}
	now := p.now()
	if !p.last.IsZero() && now.Sub(p.last) < usageProgressInterval {
		return
	}
	usage := ledger.total()
	if !usage.Found || usage.Inconsistent || usage.FinishReason != "" || usage.ErrorClass != "" || ledger.estimated() {
		return
	}
	p.last = now
	p.report(*usage)
}

func (e *wireEnvelope) hasUsage() bool {
	return e.Usage != nil || (e.Message != nil && e.Message.Usage != nil) ||
		(e.Response != nil && e.Response.Usage != nil)
}

// estimated reports whether any completion in the stream has only an estimate.
func (l *sseUsageLedger) estimated() bool {
	for _, frame := range l.openAI {
		if frame.found && !frame.authoritative {
			return true
		}
	}
	return false
}
