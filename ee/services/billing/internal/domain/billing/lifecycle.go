package billing

import (
	"context"

	"github.com/rs/zerolog/log"
)

// LifecycleHandler is the billing-side entry point for the org lifecycle facts
// of BS-16. Core writes them to its billing_lifecycle_outbox and posts them to
// /internal/v1/subjects/lifecycle.
//
// BS-18: billing never infers a delete from a missing upsert or from a
// `scope.purge`, which is an RBAC-cleanup instruction with no ordering guarantee
// relative to the org row.
type LifecycleHandler interface {
	// HandleEvent consumes one fact idempotently, keyed on
	// (kind, billing_subject_id, event_id).
	HandleEvent(ctx context.Context, ev LifecycleEvent) (LifecycleDecision, error)
}

// LifecycleSource produces lifecycle facts. Draining it is the consumer's job.
type LifecycleSource interface {
	// Drain delivers every fact currently available to `handle`, in order, and
	// returns the number delivered. It MUST NOT swallow a handler error: a fact
	// billing failed to apply has to be retried, not acknowledged.
	Drain(ctx context.Context, handle func(context.Context, LifecycleEvent) error) (int, error)
	// Name identifies the source in logs and in readiness output, so an
	// operator can tell "the outbox is quiet" from "billing is not wired to an
	// outbox at all". Those two look identical in a metric and are not the same
	// incident.
	Name() string
}

// StoreLifecycleHandler adapts a Store into a LifecycleHandler.
type StoreLifecycleHandler struct{ Store Store }

// HandleEvent validates the subject id at the boundary (BS-2) and delegates.
func (h StoreLifecycleHandler) HandleEvent(ctx context.Context, ev LifecycleEvent) (LifecycleDecision, error) {
	if err := ValidateSubjectID(ev.SubjectID); err != nil {
		return LifecycleDecision{
			Outcome: LifecycleRefused,
			Reason:  err.Error(),
		}, nil
	}
	if ev.Kind == EventOrgMerged {
		if err := ValidateSubjectID(ev.IntoSubjectID); err != nil {
			return LifecycleDecision{Outcome: LifecycleRefused, Reason: "org.merged into_subject_id: " + err.Error()}, nil
		}
		// BS-9 / LG-28b: a self-merge is refused. Everything else about a merge
		// (value and debt both crossing, in opposite ledger directions) is
		// legal, including the V>0 AND D>0 case that an earlier ADR draft
		// wrongly forbade.
		if ev.IntoSubjectID == ev.SubjectID {
			return LifecycleDecision{Outcome: LifecycleRefused, Reason: "a subject cannot be merged into itself (LG-28b)"}, nil
		}
	}
	return h.Store.ApplyLifecycleEvent(ctx, ev)
}

// PushLifecycleSource is the source when the facts arrive over HTTP.
//
// It produces nothing on Drain: there is nothing to poll.
//
// It exists so the boot line is true. The interface was written for a reader
// that polls core's outbox table, which would mean billing holding a connection
// to core's schema — a cross-service database read the microservices split
// forbids. Core already owns the outbox, the dispatcher, the ordering and the
// lag SLO, so the fact travels as a request and this type records that choice.
type PushLifecycleSource struct{}

// Name identifies the push route.
func (PushLifecycleSource) Name() string {
	return "push(POST /internal/v1/subjects/lifecycle, delivered by core's billing_lifecycle_outbox)"
}

// Drain delivers nothing: the events arrive as requests.
func (PushLifecycleSource) Drain(context.Context, func(context.Context, LifecycleEvent) error) (int, error) {
	return 0, nil
}

// DrainLifecycle wires a source to a handler and drains everything currently
// available, returning how many facts were applied.
//
// It is called once at boot.
func DrainLifecycle(ctx context.Context, src LifecycleSource, handler LifecycleHandler) (int, error) {
	log.Info().Str("source", src.Name()).Msg("billing org-lifecycle consumer wired")
	return src.Drain(ctx, func(ctx context.Context, ev LifecycleEvent) error {
		decision, err := handler.HandleEvent(ctx, ev)
		if err != nil {
			// BS-17: the facts are at-least-once, so a failure MUST NOT be
			// acknowledged — it has to be retried.
			return err
		}
		if decision.Outcome == LifecycleRefused {
			// BS-11: a refusal is recorded by the handler AND surfaced here. A
			// silently-dropped lifecycle event is indistinguishable from one that
			// never arrived, and the two need different operator responses.
			log.Error().
				Str("event", string(ev.Kind)).
				Str("subject", ev.SubjectID).
				Str("reason", decision.Reason).
				Msg("billing refused an org lifecycle event")
		}
		return nil
	})
}
