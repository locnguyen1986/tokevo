package tokenusage

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
)

func dayCosts(today time.Time, days int, costOf func(day time.Time, ago int) int64) []ActivityPoint {
	var out []ActivityPoint
	for ago := range days {
		day := today.AddDate(0, 0, -ago)
		if c := costOf(day, ago); c > 0 {
			out = append(out, ActivityPoint{BucketTime: day, RequestCount: 1, EstimatedCostUSD: decimal.NewFromInt(c)})
		}
	}
	return out
}

func workdays(day time.Time, workday int64) int64 {
	if day.Weekday() == time.Saturday || day.Weekday() == time.Sunday {
		return 0
	}
	return workday
}

func TestForecastRepeatsTheWeekdaysOfFourWeeks(t *testing.T) {
	today := time.Date(2026, 6, 17, 0, 0, 0, 0, time.UTC)
	out := forecast(dayCosts(today, 42, func(day time.Time, ago int) int64 {
		if ago == 0 {
			return 4
		}
		return workdays(day, 10)
	}), today)
	require.Equal(t, "2026-06-01", out.Month.Format(time.DateOnly))
	require.Equal(t, "124", out.SpentUSD.String(), "12 workdays and $4 today")
	require.Equal(t, "220", out.ForecastUSD.String(), "June 2026 has 22 workdays, and today is not over")
	require.Equal(t, []string{"220", "220"}, []string{out.LowUSD.String(), out.HighUSD.String()}, "every week was the same")
	require.Equal(t, 28, out.BasisDays)
	require.Empty(t, out.UnusualDays, "a workday after a weekend is not unusual")
}

func TestForecastRangeIsTheCheapestAndTheDearestWeek(t *testing.T) {
	today := time.Date(2026, 6, 23, 0, 0, 0, 0, time.UTC)
	out := forecast(dayCosts(today, 29, func(_ time.Time, ago int) int64 {
		if ago > 21 {
			return 20
		}
		return 10
	})[1:], today)
	require.Equal(t, []string{"230", "310", "330", "390"},
		[]string{out.SpentUSD.String(), out.LowUSD.String(), out.ForecastUSD.String(), out.HighUSD.String()}, "8 days left at $10, $12.50 and $20")
}

func TestForecastNeedsAWeek(t *testing.T) {
	today := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	flat := func(time.Time, int) int64 { return 10 }
	out := forecast(dayCosts(today, 7, flat), today)
	require.Nil(t, out.ForecastUSD)
	require.Equal(t, 6, out.BasisDays)
	require.Equal(t, "10", out.SpentUSD.String(), "only June counts")
	out = forecast(dayCosts(today, 8, flat), today)
	require.Equal(t, "300", out.ForecastUSD.String())
	require.Nil(t, out.HighUSD, "one week says nothing about how weeks differ")
	require.Nil(t, forecast(nil, today).ForecastUSD)
}

func TestUnusualDaysNeedAUsualToCompareWith(t *testing.T) {
	today := time.Date(2026, 6, 17, 0, 0, 0, 0, time.UTC)
	jump := func(usual, spike int64, days int) []UnusualDay {
		return forecast(dayCosts(today, days, func(_ time.Time, ago int) int64 {
			if ago == 1 {
				return spike
			}
			return usual
		}), today).UnusualDays
	}
	found := jump(10, 31, 42)
	require.Len(t, found, 1)
	require.Equal(t, []string{"2026-06-16", "31", "10"}, []string{found[0].Day.Format(time.DateOnly), found[0].CostUSD.String(), found[0].UsualUSD.String()})
	require.Empty(t, jump(10, 30, 42), "three times is the limit")
	require.Empty(t, jump(1, 5, 42), "small sums are left alone")
	require.Empty(t, jump(10, 100, 8), "six days before it are too few")
	require.Len(t, jump(10, 100, 9), 1)
}
