package tokenusage

import (
	"context"
	"slices"
	"time"

	"github.com/shopspring/decimal"
)

const (
	forecastBasisDays  = 28
	forecastLeastDays  = 7
	unusualBeforeDays  = 14
	unusualLeastActive = 7
)

var (
	unusualTimes = decimal.NewFromInt(3)
	unusualFloor = decimal.NewFromInt(5)
)

// SpendForecast is what this calendar month costs if the rest of it runs like the last four weeks. Days are UTC.
type SpendForecast struct {
	// Month is the first day of the month.
	Month time.Time `json:"month"`
	// SpentUSD is the month so far, today included.
	SpentUSD decimal.Decimal `json:"spent_usd" swaggertype:"string" example:"1420"`
	// ForecastUSD is null with fewer than 7 complete days since the first request.
	ForecastUSD *decimal.Decimal `json:"forecast_usd" swaggertype:"string" example:"2300"`
	// LowUSD and HighUSD repeat the cheapest and the dearest of the weeks instead. Null with fewer than two complete weeks.
	LowUSD  *decimal.Decimal `json:"low_usd" swaggertype:"string" example:"2150"`
	HighUSD *decimal.Decimal `json:"high_usd" swaggertype:"string" example:"2490"`
	// BasisDays is the number of complete days the forecast is made from, at most 28.
	BasisDays int `json:"basis_days" example:"28"`
	// UnusualDays are the days of the last four weeks that cost over $5 and over three times their usual_usd, latest first.
	UnusualDays []UnusualDay `json:"unusual_days"`
}

type UnusualDay struct {
	Day     time.Time       `json:"day"`
	CostUSD decimal.Decimal `json:"cost_usd" swaggertype:"string" example:"180"`
	// UsualUSD is the median of the days with a cost among the 14 before it. A day with fewer than 7 of those is never unusual.
	UsualUSD decimal.Decimal `json:"usual_usd" swaggertype:"string" example:"42"`
}

func utcDay(at time.Time) time.Time { return at.UTC().Truncate(24 * time.Hour) }

func (s *Service) GetSpendForecast(ctx context.Context, scope AnalyticsScope, now time.Time) (*SpendForecast, error) {
	today := utcDay(now)
	series, err := s.GetAnalyticsSeries(ctx, AnalyticsQuery{Scope: scope,
		StartDate: today.AddDate(0, 0, -forecastBasisDays-unusualBeforeDays), EndDate: today.AddDate(0, 0, 1)}, ActivityDay, "", 0)
	if err != nil {
		return nil, err
	}
	out := forecast(series.Points, today)
	return &out, nil
}

func forecast(points []ActivityPoint, today time.Time) SpendForecast {
	cost := map[time.Time]decimal.Decimal{}
	first := today
	for _, p := range points {
		day := utcDay(p.BucketTime)
		cost[day] = cost[day].Add(p.EstimatedCostUSD)
		if p.RequestCount > 0 && day.Before(first) {
			first = day
		}
	}
	back := func(days int) time.Time { return today.AddDate(0, 0, -days) }
	out := SpendForecast{Month: time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC), UnusualDays: []UnusualDay{}}
	for day := out.Month; !day.After(today); day = day.AddDate(0, 0, 1) {
		out.SpentUSD = out.SpentUSD.Add(cost[day])
	}
	for n := range forecastBasisDays {
		if day, usual, found := unusual(cost, back(n)); found {
			out.UnusualDays = append(out.UnusualDays, UnusualDay{Day: day, CostUSD: cost[day], UsualUSD: usual})
		}
	}
	out.BasisDays = min(int(today.Sub(first).Hours()/24), forecastBasisDays)
	if out.BasisDays < forecastLeastDays {
		return out
	}
	var sums [7]decimal.Decimal
	var counts [7]int64
	weeks := make([]decimal.Decimal, out.BasisDays/7)
	for n := 1; n <= out.BasisDays; n++ {
		day := back(n)
		sums[day.Weekday()] = sums[day.Weekday()].Add(cost[day])
		counts[day.Weekday()]++
		if week := (n - 1) / 7; week < len(weeks) {
			weeks[week] = weeks[week].Add(cost[day])
		}
	}
	usual := func(day time.Time) decimal.Decimal {
		return sums[day.Weekday()].Div(decimal.NewFromInt(counts[day.Weekday()]))
	}
	rest := decimal.Max(usual(today).Sub(cost[today]), decimal.Zero)
	for day := today.AddDate(0, 0, 1); day.Month() == today.Month(); day = day.AddDate(0, 0, 1) {
		rest = rest.Add(usual(day))
	}
	at := func(share decimal.Decimal) *decimal.Decimal {
		total := out.SpentUSD.Add(rest.Mul(share)).Round(6)
		return &total
	}
	out.ForecastUSD = at(decimal.NewFromInt(1))
	if len(weeks) >= 2 {
		if average := decimal.Avg(weeks[0], weeks[1:]...); average.IsPositive() {
			out.LowUSD = at(decimal.Min(weeks[0], weeks[1:]...).Div(average))
			out.HighUSD = at(decimal.Max(weeks[0], weeks[1:]...).Div(average))
		}
	}
	return out
}

func unusual(cost map[time.Time]decimal.Decimal, day time.Time) (time.Time, decimal.Decimal, bool) {
	var before []decimal.Decimal
	for n := 1; n <= unusualBeforeDays; n++ {
		if c := cost[day.AddDate(0, 0, -n)]; c.IsPositive() {
			before = append(before, c)
		}
	}
	if len(before) < unusualLeastActive {
		return day, decimal.Zero, false
	}
	slices.SortFunc(before, decimal.Decimal.Compare)
	half := len(before) / 2
	usual := decimal.Avg(before[half], before[len(before)-1-half])
	return day, usual, cost[day].GreaterThan(unusualFloor) && cost[day].GreaterThan(usual.Mul(unusualTimes))
}
