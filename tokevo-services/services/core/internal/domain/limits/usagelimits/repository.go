package usagelimits

import (
	"context"
	"time"

	"github.com/shopspring/decimal"
)

type Repository interface {
	BudgetWorkspace(ctx context.Context, orgID uint, now time.Time) (*BudgetWorkspace, error)
	SetBudgetTimeZone(ctx context.Context, orgID uint, zone string) error
	ListPolicies(ctx context.Context) ([]Policy, error)
	GetPolicy(ctx context.Context, id int64) (*Policy, error)
	CreatePolicy(ctx context.Context, policy *Policy) (*Policy, error)
	UpdatePolicy(ctx context.Context, id int64, patch PolicyPatch) (*Policy, error)
	DeletePolicy(ctx context.Context, id int64) error
	GetWindow(ctx context.Context, id int64) (*Window, error)
	ResetWindow(ctx context.Context, id int64, now time.Time, adjustment *WindowAdjustment) (*Window, error)
	ExtendWindow(ctx context.Context, id int64, now time.Time, adjustment WindowAdjustment) (*Window, error)
	ListWindowAdjustments(ctx context.Context, policyID int64, limit int) ([]WindowAdjustment, error)
	ResolveSingleOrganizationForUser(ctx context.Context, userID uint) (*uint, error)
	PoliciesForHierarchy(ctx context.Context, kind ScopeKind, scopeID *uint, includeSelf bool, organizationID ...uint) ([]Policy, error)
	DescendantPolicies(ctx context.Context, parent Policy) ([]Policy, error)
	ListPoliciesForOrg(ctx context.Context, orgID uint) ([]Policy, error)
	TeamInOrg(ctx context.Context, teamID, orgID uint) (bool, error)
	UserInOrg(ctx context.Context, userID, orgID uint) (bool, error)
	CheckAndReserve(ctx context.Context, req CheckRequest) (*CheckResult, error)
	FinalizeReservationGroup(ctx context.Context, groupID string, actual Amount) error
	CancelReservationGroup(ctx context.Context, groupID string) error
	CurrentStatus(ctx context.Context, req CheckRequest) (*CheckResult, error)
	SpendRows(ctx context.Context, policy Policy, since, now time.Time, userID *string) ([]SpendRow, error)
}

type PolicyPatch struct {
	ScopeKind        *ScopeKind
	ScopeID          **uint
	Allocation       *Allocation
	WindowKind       *WindowKind
	WindowSeconds    *int
	RollingDays      **int
	StartsAt         **time.Time
	EndsAt           **time.Time
	TimeZone         *string
	ModelIDs         *[]string
	ModelPatterns    *[]string
	Name             **string
	LimitUSD         **decimal.Decimal
	LimitRequests    **int64
	LimitTotalTokens **int64
	Provider         **string
	Model            **string
	Source           **string
	ExcludeOrgKey    *bool
	Enabled          *bool
	EnforcementMode  *EnforcementMode
	AlertThresholds  *[]int64
	Description      **string
	TagMatch         *[]string
	TagKey           **string
}
