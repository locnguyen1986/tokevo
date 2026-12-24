package usagelimits

import (
	"strings"
	"time"

	"github.com/shopspring/decimal"

	_ "time/tzdata"
)

const (
	WindowCalendarWeek    WindowKind = "calendar_week"
	WindowCalendarQuarter WindowKind = "calendar_quarter"
	WindowCalendarYear    WindowKind = "calendar_year"
	WindowRolling         WindowKind = "rolling"
	WindowDateRange       WindowKind = "date_range"
)

const MaxRollingDays = 90

const DefaultTimeZone = "UTC"

func IsCalendarKind(kind WindowKind) bool {
	switch kind {
	case WindowCalendarMonth, WindowCalendarWeek, WindowCalendarQuarter, WindowCalendarYear:
		return true
	default:
	}
	return false
}

func IsZoned(kind WindowKind) bool {
	return IsCalendarKind(kind) || kind == WindowRolling
}

func (p Policy) Location() *time.Location {
	name := strings.TrimSpace(p.TimeZone)
	if name == "" || name == DefaultTimeZone {
		return time.UTC
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return time.UTC
	}
	return loc
}

func PeriodBounds(policy Policy, now time.Time) (time.Time, time.Time) {
	kind := NormalizedWindowKind(policy.WindowKind)
	switch kind {
	case WindowDateRange:
		if policy.StartsAt != nil && policy.EndsAt != nil {
			return *policy.StartsAt, *policy.EndsAt
		}
	case WindowRolling:
		return localDay(now, policy.Location(), 0), localDay(now, policy.Location(), 1)
	default:
	}
	if IsCalendarKind(kind) {
		loc := policy.Location()
		local := now.In(loc)
		switch kind {
		case WindowCalendarWeek:
			offset := (int(local.Weekday()) + 6) % 7
			return localDay(now, loc, -offset), localDay(now, loc, 7-offset)
		case WindowCalendarQuarter:
			month := time.Month((int(local.Month())-1)/3*3 + 1)
			return dayStart(local.Year(), month, 1, loc), dayStart(local.Year(), month+3, 1, loc)
		case WindowCalendarYear:
			return dayStart(local.Year(), time.January, 1, loc), dayStart(local.Year()+1, time.January, 1, loc)
		default:
			return dayStart(local.Year(), local.Month(), 1, loc), dayStart(local.Year(), local.Month()+1, 1, loc)
		}
	}
	return now, now.Add(time.Duration(policy.WindowSeconds) * time.Second)
}

func RollingRangeStart(policy Policy, now time.Time) time.Time {
	days := 1
	if policy.RollingDays != nil && *policy.RollingDays > 0 {
		days = *policy.RollingDays
	}
	return localDay(now, policy.Location(), 1-days)
}

func (p Policy) ActiveAt(now time.Time) bool {
	if NormalizedWindowKind(p.WindowKind) != WindowDateRange {
		return true
	}
	if p.StartsAt == nil || p.EndsAt == nil {
		return false
	}
	return !now.Before(*p.StartsAt) && now.Before(*p.EndsAt)
}

func localDay(now time.Time, loc *time.Location, offset int) time.Time {
	local := now.In(loc)
	return dayStart(local.Year(), local.Month(), local.Day()+offset, loc)
}

func dayStart(year int, month time.Month, day int, loc *time.Location) time.Time {
	t := time.Date(year, month, day, 0, 0, 0, 0, loc)
	if noon := time.Date(year, month, day, 12, 0, 0, 0, loc); t.Day() != noon.Day() {
		_, change := t.ZoneBounds()
		return change
	}
	return t
}

func samePeriod(a, b Policy) bool {
	kind := NormalizedWindowKind(a.WindowKind)
	if kind != NormalizedWindowKind(b.WindowKind) {
		return false
	}
	if IsZoned(kind) && a.Location().String() != b.Location().String() {
		return false
	}
	switch kind {
	case WindowRolling:
		return a.RollingDays != nil && b.RollingDays != nil && *a.RollingDays == *b.RollingDays
	case WindowDateRange:
		return a.StartsAt != nil && b.StartsAt != nil && a.EndsAt != nil && b.EndsAt != nil &&
			a.StartsAt.Equal(*b.StartsAt) && a.EndsAt.Equal(*b.EndsAt)
	default:
	}
	return true
}

type RollingSummary struct {
	Used           Amount
	Reserved       Amount
	PeriodStart    time.Time
	PeriodEnd      time.Time
	NextReleaseUSD *decimal.Decimal
}

func SummarizeRolling(policy Policy, buckets []Window, now time.Time) RollingSummary {
	start := RollingRangeStart(policy, now)
	out := RollingSummary{
		Used:        Amount{CostUSD: decimal.Zero},
		Reserved:    Amount{CostUSD: decimal.Zero},
		PeriodStart: start,
		PeriodEnd:   localDay(now, policy.Location(), 1),
	}
	release := decimal.Zero
	for _, bucket := range buckets {
		if bucket.Status != "active" || bucket.WindowStart.Before(start) || bucket.WindowStart.After(now) {
			continue
		}
		out.Used.Requests += bucket.UsedRequests
		out.Used.TotalTokens += bucket.UsedTotalTokens
		out.Used.CostUSD = out.Used.CostUSD.Add(bucket.UsedCostUSD)
		out.Reserved.Requests += bucket.ReservedRequests
		out.Reserved.TotalTokens += bucket.ReservedTotalTokens
		out.Reserved.CostUSD = out.Reserved.CostUSD.Add(bucket.ReservedCostUSD)
		if bucket.WindowStart.Equal(start) {
			release = release.Add(bucket.UsedCostUSD)
		}
	}
	out.NextReleaseUSD = &release
	return out
}
