package billingadmission

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"tokevo/contract/billingcontract"
)

type StatusLease struct {
	billingcontract.StatusLease

	ObservedAt time.Time

	ActivationValidUntil time.Time
}

type SubjectStatusSource interface {
	Status(ctx context.Context, billingSubjectID string) (StatusLease, error)
}

var ErrNoStatusSource = errors.New(
	"billingadmission: no subject-status source is configured, so a FREE_STATUS_APPROVED " +
		"admission cannot be justified (ADR-0001 §10, AT-5)")

type CodedRefusal interface {
	error

	RefusalCode() string
}

func codedRefusal(err error) *Refusal {
	var coded CodedRefusal
	if !errors.As(err, &coded) {
		return nil
	}
	code := coded.RefusalCode()
	if code == "" {
		return nil
	}
	return refusalFor(code, coded.Error())
}

type FreezeEpochWatermark struct {
	mu     sync.RWMutex
	epochs map[string]int64
}

func NewFreezeEpochWatermark() *FreezeEpochWatermark {
	return &FreezeEpochWatermark{epochs: map[string]int64{}}
}

func (w *FreezeEpochWatermark) Observe(subject string, epoch int64) int64 {
	if w == nil || subject == "" {
		return epoch
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.epochs == nil {
		w.epochs = map[string]int64{}
	}
	if cur, ok := w.epochs[subject]; ok && cur >= epoch {
		return cur
	}
	w.epochs[subject] = epoch
	return epoch
}

func (w *FreezeEpochWatermark) Highest(subject string) int64 {
	if w == nil || subject == "" {
		return 0
	}
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.epochs[subject]
}

func (c *Coordinator) freeAdmission(ctx context.Context, subject string) (billingcontract.AdmissionKind, *Refusal) {
	if c.status == nil {
		return "", refusalFor(CodeBillingUnavailable, ErrNoStatusSource.Error())
	}
	lease, err := c.status.Status(ctx, subject)
	if err != nil {
		if coded := codedRefusal(err); coded != nil {
			return "", coded
		}
		return "", refusalFor(CodeBillingUnavailable,
			"subject status could not be established: "+err.Error())
	}

	now := c.clock.Now()

	if lease.Status != billingcontract.SubjectStatusOK {
		c.lastGood.Record(subject, lease.Status, now)
	}

	entryExpiry := lease.ActivationValidUntil
	if entryExpiry.IsZero() {
		return "", refusalFor(CodeBillingUnavailable,
			"the status lease does not carry the expiry of the activation entry it was issued "+
				"alongside, so AZ-35 cannot be evaluated; a lease whose bound cannot be "+
				"established is not a lease a free admission may rest on (AT-5)")
	}
	if lease.NotAfterUnix > entryExpiry.Unix() {
		return "", refusalFor(CodeBillingUnavailable, fmt.Sprintf(
			"the status lease outlives the activation entry it was issued alongside "+
				"(lease not_after %s, activation valid_until %s); AZ-35 forbids it because a "+
				"lease that survives the entry reintroduces the stale-SHADOW window",
			time.Unix(lease.NotAfterUnix, 0).UTC().Format(time.RFC3339),
			entryExpiry.UTC().Format(time.RFC3339)))
	}
	if bound := int64(c.cfg.StatusLeaseMaxLifetime / time.Second); bound > 0 {
		if problem, ok := lease.ValidateLeaseBound(bound, bound); !ok {
			return "", refusalFor(CodeBillingUnavailable,
				"the status lease is not admissible: "+problem)
		}
	}

	watermark := c.freezeEpochs.Observe(subject, lease.FreezeEpoch)

	c.lastGood.Record(subject, lease.Status, now)
	if lease.LeaseAdmits(now.Unix(), watermark) {
		return billingcontract.AdmissionFreeStatusApproved, nil
	}

	switch {
	case lease.Status == billingcontract.SubjectStatusFrozen:
		return "", refusalFor(CodeBillingFrozen,
			"the billing subject is frozen; free-model admission is refused with the same "+
				"response as a paid one")
	case lease.Status == billingcontract.SubjectStatusInDebt:
		return "", refusalFor(CodeInsufficientCredit,
			"the billing subject has outstanding debt, which refuses free models too")
	case lease.Status != billingcontract.SubjectStatusOK:
		return "", refusalFor(CodeBillingUnavailable,
			"the billing subject's status is not established (status "+string(lease.Status)+")")
	case now.Unix() >= lease.NotAfterUnix:
		return "", refusalFor(CodeBillingUnavailable,
			"the status lease is past its authority-issued not_after; AT-5 forbids a free "+
				"admission on an expired lease")
	default:
		return "", refusalFor(CodeBillingUnavailable,
			"the status lease carries a freeze epoch older than the highest this replica has "+
				"observed for the subject, so a freeze or debt crossing has invalidated it (AZ-34)")
	}
}

func (c *Coordinator) pausedClosedFreeAdmission(ctx context.Context, subject string, act Activation) (billingcontract.AdmissionKind, *Refusal) {
	kind, refusal := c.freeAdmission(ctx, subject)
	if refusal == nil {
		return kind, nil
	}
	if refusal.Code != CodeBillingUnavailable {
		return "", refusal
	}
	status, at, ok := c.lastGood.LastKnown(subject)
	if !ok {
		return "", refusal
	}
	if status != billingcontract.SubjectStatusOK {
		c.log.Warn().
			Str("billing_subject_id", subject).
			Str("last_known_status", string(status)).
			Time("observed_at", at).
			Msg("activation is PAUSED_CLOSED and the status lease is unusable, but the last " +
				"status core observed was not OK; refusing rather than serving on it")
		return "", refusal
	}
	c.log.Warn().
		Str("billing_subject_id", subject).
		Time("last_known_good_at", at).
		Msg("activation is PAUSED_CLOSED and the status lease is unusable; admitting the free " +
			"model on the last-known non-frozen status")
	return billingcontract.AdmissionFreeStatusApproved, nil
}

type LastGoodStatusLog struct {
	mu   sync.RWMutex
	seen map[string]lastStatus
}

type lastStatus struct {
	status billingcontract.SubjectStatus
	at     time.Time
}

func NewLastGoodStatusLog() *LastGoodStatusLog {
	return &LastGoodStatusLog{seen: map[string]lastStatus{}}
}

func (l *LastGoodStatusLog) Record(subject string, status billingcontract.SubjectStatus, at time.Time) {
	if l == nil || subject == "" {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.seen == nil {
		l.seen = map[string]lastStatus{}
	}
	if prior, ok := l.seen[subject]; ok && !at.After(prior.at) {
		return
	}
	l.seen[subject] = lastStatus{status: status, at: at}
}

func (l *LastGoodStatusLog) LastKnown(subject string) (billingcontract.SubjectStatus, time.Time, bool) {
	if l == nil || subject == "" {
		return billingcontract.SubjectStatusUnknown, time.Time{}, false
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	last, ok := l.seen[subject]
	if !ok {
		return billingcontract.SubjectStatusUnknown, time.Time{}, false
	}
	return last.status, last.at, true
}
