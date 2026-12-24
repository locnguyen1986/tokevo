package idpsync

import (
	"errors"
	"time"
)

type AccountState int

const (
	AccountUnknown AccountState = iota
	AccountEnabled
	AccountDisabled
	AccountMissing
)

func (s AccountState) String() string {
	switch s {
	case AccountEnabled:
		return "enabled"
	case AccountDisabled:
		return "disabled"
	case AccountMissing:
		return "missing"
	default:
		return "unknown"
	}
}

var ErrDirectoryUnavailable = errors.New("identity directory unavailable")

const (
	SourceAdmin   = "admin"
	SourceIdPSync = "idp_sync"
)

type Candidate struct {
	UserID       int64
	Subject      string
	Email        string
	IdPSuspended bool
}

type Action string

const (
	ActionSuspend Action = "suspend"
	ActionRestore Action = "restore"
)

type Change struct {
	Candidate Candidate
	Action    Action
	State     AccountState
}

func (c Change) Reason() string {
	switch {
	case c.Action == ActionRestore:
		return "directory account re-enabled"
	case c.State == AccountMissing:
		return "directory account deleted"
	default:
		return "directory account disabled"
	}
}

type Outcome string

const (
	OutcomeRunning              Outcome = "running"
	OutcomeCompleted            Outcome = "completed"
	OutcomeDirectoryUnavailable Outcome = "directory_unavailable"
	OutcomeGuardTripped         Outcome = "guard_tripped"
	OutcomeFailed               Outcome = "failed"
	OutcomeSkipped              Outcome = "skipped"
)

const (
	TriggerSchedule = "schedule"
	TriggerManual   = "manual"
)

type Report struct {
	RunID              int64
	Trigger            string
	StartedAt          time.Time
	FinishedAt         time.Time
	Outcome            Outcome
	Checked            int
	PlannedSuspensions int
	Suspended          int
	Restored           int
	Errors             int
	Detail             string
}
