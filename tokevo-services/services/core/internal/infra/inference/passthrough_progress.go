package inference

import "time"

const usageProgressInterval = 10 * time.Second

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

func (l *sseUsageLedger) estimated() bool {
	for _, frame := range l.openAI {
		if frame.found && !frame.authoritative {
			return true
		}
	}
	return false
}
