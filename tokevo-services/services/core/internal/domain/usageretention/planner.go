// Package usageretention plans token_usage's monthly partitions: which upcoming
// months the infra job (jobs.UsagePartitionJob) must create one for. Nothing
// plans a drop, because usage rows are kept forever.
package usageretention

import "time"

// MonthStart returns the first instant of t's UTC month.
func MonthStart(t time.Time) time.Time {
	u := t.UTC()
	return time.Date(u.Year(), u.Month(), 1, 0, 0, 0, 0, time.UTC)
}

// UpcomingMonths lists the month starts the maintainer must keep partitions
// for: the current month plus `ahead` future months. ahead < 0 is treated
// as 0.
func UpcomingMonths(now time.Time, ahead int) []time.Time {
	if ahead < 0 {
		ahead = 0
	}
	months := make([]time.Time, 0, ahead+1)
	m := MonthStart(now)
	for i := 0; i <= ahead; i++ {
		months = append(months, m.AddDate(0, i, 0))
	}
	return months
}
