package usageretention

import "time"

func MonthStart(t time.Time) time.Time {
	u := t.UTC()
	return time.Date(u.Year(), u.Month(), 1, 0, 0, 0, 0, time.UTC)
}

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
