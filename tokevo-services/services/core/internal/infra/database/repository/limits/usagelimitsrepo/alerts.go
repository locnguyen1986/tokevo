package usagelimitsrepo

import (
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"tokevo/core/internal/domain/limits/usagelimits"
)

const NotificationKindBudgetThreshold = "budget.threshold"

func emitThresholdEventsTx(tx *gorm.DB, reservations []usagelimits.Reservation, actual usagelimits.Amount, now time.Time) error {
	for _, reservation := range reservations {
		var policy usagelimits.Policy
		if err := tx.First(&policy, reservation.PolicyID).Error; err != nil {
			return err
		}
		if len(policy.AlertThresholds) == 0 || policy.Allocation == usagelimits.AllocationPerTag {
			continue
		}
		var window usagelimits.Window
		if err := tx.First(&window, reservation.WindowID).Error; err != nil {
			return err
		}
		policy = usagelimits.WithWindowExtra(policy, window)
		after := windowUsed(window)
		periodStart, periodEnd := window.WindowStart, window.WindowEnd
		if usagelimits.NormalizedWindowKind(policy.WindowKind) == usagelimits.WindowRolling {
			at := now
			if at.Before(window.WindowStart) {
				at = window.WindowStart
			}
			buckets, err := rollingBuckets(tx, policy, window.SubjectKey, at)
			if err != nil {
				return err
			}
			summary := usagelimits.SummarizeRolling(policy, buckets, at)
			after = summary.Used
			periodStart, _ = usagelimits.PeriodBounds(policy, at)
			periodEnd = summary.PeriodEnd
		}
		before := usagelimits.Amount{
			Requests:    after.Requests - actual.Requests,
			TotalTokens: after.TotalTokens - actual.TotalTokens,
			CostUSD:     after.CostUSD.Sub(actual.CostUSD),
		}
		for _, crossing := range usagelimits.CrossedThresholds(policy, before, after) {
			event := usagelimits.Event{
				PolicyID:       policy.ID,
				OrganizationID: policyOrganization(policy),
				SubjectKey:     window.SubjectKey,
				PeriodStart:    periodStart,
				PeriodEnd:      periodEnd,
				Kind:           usagelimits.EventKindThreshold,
				Threshold:      crossing.Threshold,
				Dimension:      crossing.Dimension,
				Used:           crossing.Used,
				Limit:          crossing.Limit,
				OccurredAt:     now,
			}
			res := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&event)
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected == 0 {
				continue
			}
			if err := tx.Exec(`INSERT INTO notification_outbox (kind, organization_id, budget_event_id) VALUES (?, ?, ?)`,
				NotificationKindBudgetThreshold, event.OrganizationID, event.ID).Error; err != nil {
				return err
			}
		}
	}
	return nil
}

func policyOrganization(policy usagelimits.Policy) *uint {
	if policy.ScopeKind == usagelimits.ScopeOrganization {
		return policy.ScopeID
	}
	return policy.OrganizationID
}
