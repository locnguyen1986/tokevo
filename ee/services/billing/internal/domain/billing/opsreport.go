package billing

import (
	"context"
	"time"
)

type OpsWalletRow struct {
	SubjectID   string
	DisplayName string
	IsPersonal  bool

	ActivationState       string
	ActivationEffectiveAt *time.Time
	FrozenAt              *time.Time
	FrozenReason          string
	Version               int64

	LedgerBalance          string
	Available              string
	OutstandingDebt        string
	ReservedAuthorizations string
	ReservedRefunds        string
	PurchasedPrincipal     string
	LifetimeSettledSpend   string

	AutoTopupEnabled   bool
	AutoTopupThreshold string
	AutoTopupAmount    string

	CreatedAt time.Time
	UpdatedAt time.Time
}

type WalletListQuery struct {
	ActivationState string
	FrozenOnly      bool
	Search          string
	Limit           int
}

const (
	DefaultWalletListLimit = 100
	MaxWalletListLimit     = 500
)

type OpsWalletStateTotals struct {
	State                  string
	Count                  int64
	LedgerBalance          string
	OutstandingDebt        string
	ReservedAuthorizations string
	PurchasedPrincipal     string
	LifetimeSettledSpend   string
}

type OpsDepositStatusTotals struct {
	PaymentStatus     string
	Count             int64
	GrossMinor        int64
	FeeMinor          int64
	CreditedPrincipal string
}

type OpsDailyDeposits struct {
	Day               time.Time
	Count             int64
	CreditedPrincipal string
	FeeMinor          int64
}

type OpsStateCount struct {
	State  string
	Count  int64
	Amount string
}

type OpsReport struct {
	AsOf  time.Time
	Since time.Time

	WalletTotal      int64
	WalletsByState   []OpsWalletStateTotals
	FrozenWallets    int64
	AutoTopupEnabled int64

	DepositsByStatus []OpsDepositStatusTotals
	DepositsDaily    []OpsDailyDeposits

	InboxByState    []OpsStateCount
	RefundsByState  []OpsStateCount
	DisputesByState []OpsStateCount

	ActiveFeeSchedules int64
}

type FeeScheduleRow struct {
	ID                string
	Version           int
	Currency          string
	AppliesTo         string
	EffectiveFrom     time.Time
	EffectiveTo       *time.Time
	PercentageRate    string
	MinFeeMinor       int64
	MinPrincipalMinor int64
	MaxPrincipalMinor int64
	MinorUnitScale    int
	RoundingMode      string
	CollectsTax       bool
	Notes             string
	CreatedAt         time.Time
}

type OpsReportStore interface {
	OpsReport(ctx context.Context, since time.Time) (OpsReport, error)
	ListWalletsForOps(ctx context.Context, q WalletListQuery) ([]OpsWalletRow, error)
	ReadWalletForOps(ctx context.Context, subjectID string) (*OpsWalletRow, error)
	ListFeeSchedules(ctx context.Context) ([]FeeScheduleRow, error)
}
