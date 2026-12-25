package usagereport

import (
	"context"
	"errors"
	"fmt"
	"time"
)

var errNotifyLeaseExpired = errors.New("announcement lease expired before every recipient was sent")

var errNotifyPanicked = errors.New("internal error while sending the announcement")

type announcement struct {
	notifier   Notifier
	now        func() time.Time
	held       time.Time
	recipients func() ([]string, error)
	text       func() (subject, body string, err error)
	panicked   func(value any)
}

func (a announcement) send(ctx context.Context, already []string) (delivered []string, err error) {
	defer func() {
		if p := recover(); p != nil {
			a.panicked(p)
			err = errors.Join(err, errNotifyPanicked)
		}
	}()
	recipients, err := a.recipients()
	if err != nil {
		return nil, err
	}
	sent := make(map[string]bool, len(already))
	for _, k := range already {
		sent[k] = true
	}
	var due []string
	for _, to := range recipients {
		if !sent[DeliveryKey(to)] {
			due = append(due, to)
		}
	}
	if len(due) == 0 {
		return nil, nil
	}
	subject, body, err := a.text()
	if err != nil {
		return nil, err
	}
	var errs []error
	for _, to := range due {
		if !a.now().UTC().Before(a.held) {
			errs = append(errs, errNotifyLeaseExpired)
			break
		}
		if err := a.notifier.Notify(ctx, to, subject, body); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", to, err))
			continue
		}
		key := DeliveryKey(to)
		if !sent[key] {
			sent[key] = true
			delivered = append(delivered, key)
		}
	}
	return delivered, errors.Join(errs...)
}
