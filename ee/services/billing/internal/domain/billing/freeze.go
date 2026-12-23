package billing

import (
	"time"
)

type FreezeHoldKind string

const (
	FreezeHoldDispute   FreezeHoldKind = "dispute"
	FreezeHoldLifecycle FreezeHoldKind = "lifecycle"
	FreezeHoldManual    FreezeHoldKind = "manual"
	FreezeHoldLegacy    FreezeHoldKind = "legacy"
)

func (k FreezeHoldKind) Valid() bool {
	switch k {
	case FreezeHoldDispute, FreezeHoldLifecycle, FreezeHoldManual, FreezeHoldLegacy:
		return true
	}
	return false
}

type FreezeHold struct {
	HoldID        int64
	WalletID      string
	SubjectID     string
	Kind          FreezeHoldKind
	Key           string
	Reason        string
	Actor         string
	PlacedAt      time.Time
	ReleasedAt    *time.Time
	ReleaseReason string
	ReleaseActor  string
}

func (h FreezeHold) Active() bool { return h.ReleasedAt == nil }

func (h FreezeHold) Age(now time.Time) time.Duration { return now.Sub(h.PlacedAt) }

func ManualFreezeHoldKey(subjectID string) string { return "operator:" + subjectID }

type AcquireFreezeHoldCommand struct {
	SubjectID            string
	Kind                 FreezeHoldKind
	Key                  string
	Reason               string
	Actor                string
	Now                  time.Time
	OverrideFloorVersion int64
}

func (c AcquireFreezeHoldCommand) Validate() error {
	if err := ValidateSubjectID(c.SubjectID); err != nil {
		return err
	}
	if !c.Kind.Valid() {
		return ErrInvalidRequest("unknown freeze hold kind " + string(c.Kind))
	}
	if c.Key == "" {
		return ErrInvalidRequest("a freeze hold needs a key: it is what releases it later")
	}
	if c.Reason == "" {
		return ErrInvalidRequest("a freeze hold needs a reason")
	}
	if c.Kind == FreezeHoldManual && c.Actor == "" {
		return ErrInvalidRequest("a manual freeze needs a named actor")
	}
	return nil
}

type ReleaseFreezeHoldCommand struct {
	SubjectID string
	Kind      FreezeHoldKind
	Key       string
	Reason    string
	Actor     string
	Force     bool
	Now       time.Time
}

func (c ReleaseFreezeHoldCommand) Validate() error {
	if err := ValidateSubjectID(c.SubjectID); err != nil {
		return err
	}
	if !c.Force && !c.Kind.Valid() {
		return ErrInvalidRequest("unknown freeze hold kind " + string(c.Kind))
	}
	if !c.Force && c.Key == "" {
		return ErrInvalidRequest("a freeze hold release needs the key it releases")
	}
	if c.Reason == "" {
		return ErrInvalidRequest("a freeze hold release needs a reason")
	}
	if c.Force && c.Actor == "" {
		return ErrInvalidRequest(
			"a freeze override releases holds this process did not place; it needs a named actor")
	}
	return nil
}

type FreezeResult struct {
	Wallet         Wallet
	Changed        bool
	FrozeWallet    bool
	ThawedWallet   bool
	RemainingHolds int
	ReleasedHolds  []string
	Suppressed     bool
}
