package usagereport

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

const FeatureKey = "usage_reports"

type State string

const (
	StateQueued  State = "queued"
	StateRunning State = "running"
	StateDone    State = "done"
	StateFailed  State = "failed"
)

type Trigger string

const (
	TriggerManual   Trigger = "manual"
	TriggerSchedule Trigger = "schedule"
)

const SchemaVersion = 1

const SettleLag = 6 * time.Hour

var (
	ErrInvalid  = errors.New("invalid usage report request")
	ErrNotFound = errors.New("usage report not found")
	ErrExists   = errors.New("a report for this month already exists")
	ErrNotReady = errors.New("usage report is not ready")
)

type Month struct {
	Year  int
	Month time.Month
}

func ParseMonth(raw string) (Month, error) {
	raw = strings.TrimSpace(raw)
	parts := strings.Split(raw, "-")
	if len(parts) != 2 || len(parts[0]) != 4 || len(parts[1]) != 2 {
		return Month{}, fmt.Errorf("%w: month must be YYYY-MM", ErrInvalid)
	}
	y, errY := strconv.Atoi(parts[0])
	m, errM := strconv.Atoi(parts[1])
	if errY != nil || errM != nil || y < 2000 || m < 1 || m > 12 {
		return Month{}, fmt.Errorf("%w: month must be YYYY-MM", ErrInvalid)
	}
	return Month{Year: y, Month: time.Month(m)}, nil
}

func MonthOf(t time.Time) Month {
	t = t.UTC()
	return Month{Year: t.Year(), Month: t.Month()}
}

func (m Month) Start() time.Time { return time.Date(m.Year, m.Month, 1, 0, 0, 0, 0, time.UTC) }

func (m Month) End() time.Time { return m.Start().AddDate(0, 1, 0) }

func (m Month) Days() int { return int(m.End().Sub(m.Start()).Hours() / 24) }

func (m Month) elapsedDays(at time.Time) float64 {
	return min(max(at.Sub(m.Start()).Hours()/24, 1), float64(m.Days()))
}

func (m Month) Previous() Month { return MonthOf(m.Start().AddDate(0, -1, 0)) }

func (m Month) String() string { return fmt.Sprintf("%04d-%02d", m.Year, int(m.Month)) }

func (m Month) Label() string { return fmt.Sprintf("%s %d", m.Month.String(), m.Year) }

func (m Month) Settled(now time.Time) bool { return !now.Before(m.End().Add(SettleLag)) }

type Report struct {
	ID               string
	OrganizationID   uint
	Month            Month
	State            State
	Partial          bool
	Trigger          Trigger
	SchemaVersion    int
	Snapshot         []byte
	Error            string
	CreatedBy        *uint
	CreatedAt        time.Time
	StartedAt        *time.Time
	FinishedAt       *time.Time
	LeaseUntil       *time.Time
	GenerateAttempts int
	NotifiedAt       *time.Time
	NotifyAttempts   int
	NotifyError      string
}

type NotificationClaim struct {
	Attempt   int
	Delivered []string
}

func DeliveryKey(email string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(email))))
	return hex.EncodeToString(sum[:])
}

type Settings struct {
	OrganizationID uint
	MonthlyAuto    bool
	EmailAdmins    bool
	UpdatedBy      *uint
	UpdatedAt      time.Time
}

func DefaultSettings(orgID uint) Settings {
	return Settings{OrganizationID: orgID, MonthlyAuto: true}
}
