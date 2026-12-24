package billingsettle

import (
	"context"
)

func (r *Reconciler) CheckHistorical(ctx context.Context) (Report, error) {
	var out Report
	if r == nil || r.repo == nil {
		return out, nil
	}
	err := r.repo.HistoricalPage(ctx, r.batch, func(rows []SettledRow) error {
		for _, row := range rows {
			out.Checked++
			for _, finding := range checkRow(row) {
				out.Inconsistent++
				if len(out.Findings) < maxFindingsPerPass {
					out.Findings = append(out.Findings, finding)
				}
				r.log.Error().Str("event", InconsistencyEvent).Str("execution_id", finding.ExecutionID.String()).Str("rule", finding.Rule).Msg("historical settlement reconciliation: " + finding.Detail)
			}
		}
		return nil
	})
	return out, err
}
