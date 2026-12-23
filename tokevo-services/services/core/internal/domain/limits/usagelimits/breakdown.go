package usagelimits

import (
	"context"
	"sort"
	"strconv"
	"time"

	"github.com/shopspring/decimal"
)

type SpendRow struct {
	UserID        string          `json:"user_id"`
	Name          string          `json:"name"`
	Model         string          `json:"model"`
	Requests      int64           `json:"requests"`
	SpendUSD      decimal.Decimal `json:"spend_usd"`
	PrincipalKind string          `json:"principal_kind,omitempty"`
}

type MemberSpend struct {
	UserID        string          `json:"user_id"`
	Name          string          `json:"name"`
	Requests      int64           `json:"requests"`
	SpendUSD      decimal.Decimal `json:"spend_usd"`
	PrincipalKind string          `json:"principal_kind,omitempty"`
}

type ModelSpend struct {
	Model    string          `json:"model"`
	Requests int64           `json:"requests"`
	SpendUSD decimal.Decimal `json:"spend_usd"`
}

type Breakdown struct {
	PolicyID    int64         `json:"policy_id"`
	PeriodStart time.Time     `json:"period_start"`
	ByMember    []MemberSpend `json:"by_member"`
	ByModel     []ModelSpend  `json:"by_model"`
}

func CurrentPeriodStart(policy Policy, now time.Time) time.Time {
	if NormalizedWindowKind(policy.WindowKind) == WindowRolling {
		return RollingRangeStart(policy, now)
	}
	if NormalizedWindowKind(policy.WindowKind) == WindowFixed {
		return now.Add(-time.Duration(policy.WindowSeconds) * time.Second)
	}
	start, _ := PeriodBounds(policy, now)
	return start
}

func (s *Service) Breakdown(ctx context.Context, policy Policy, now time.Time) (*Breakdown, error) {
	since := CurrentPeriodStart(policy, now)
	rows, err := s.repo.SpendRows(ctx, policy, since, now, nil)
	if err != nil {
		return nil, err
	}
	out := &Breakdown{PolicyID: policy.ID, PeriodStart: since, ByMember: []MemberSpend{}, ByModel: []ModelSpend{}}
	members := map[string]*MemberSpend{}
	models := map[string]*ModelSpend{}
	for _, row := range rows {
		m := members[row.UserID]
		if m == nil {
			m = &MemberSpend{UserID: row.UserID, Name: row.Name, PrincipalKind: row.PrincipalKind, SpendUSD: decimal.Zero}
			members[row.UserID] = m
		}
		m.Requests += row.Requests
		m.SpendUSD = m.SpendUSD.Add(row.SpendUSD)
		md := models[row.Model]
		if md == nil {
			md = &ModelSpend{Model: row.Model, SpendUSD: decimal.Zero}
			models[row.Model] = md
		}
		md.Requests += row.Requests
		md.SpendUSD = md.SpendUSD.Add(row.SpendUSD)
	}
	for _, m := range members {
		out.ByMember = append(out.ByMember, *m)
	}
	for _, m := range models {
		out.ByModel = append(out.ByModel, *m)
	}
	sort.Slice(out.ByMember, func(i, j int) bool { return out.ByMember[i].SpendUSD.GreaterThan(out.ByMember[j].SpendUSD) })
	sort.Slice(out.ByModel, func(i, j int) bool { return out.ByModel[i].SpendUSD.GreaterThan(out.ByModel[j].SpendUSD) })
	return out, nil
}

func (s *Service) OwnSpend(ctx context.Context, policy Policy, userID uint, now time.Time) (decimal.Decimal, error) {
	id := strconv.FormatUint(uint64(userID), 10)
	rows, err := s.repo.SpendRows(ctx, policy, CurrentPeriodStart(policy, now), now, &id)
	if err != nil {
		return decimal.Zero, err
	}
	total := decimal.Zero
	for _, row := range rows {
		total = total.Add(row.SpendUSD)
	}
	return total, nil
}
