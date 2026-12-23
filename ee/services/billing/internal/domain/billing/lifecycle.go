package billing

import (
	"context"

	"github.com/rs/zerolog/log"
)

type LifecycleHandler interface {
	HandleEvent(ctx context.Context, ev LifecycleEvent) (LifecycleDecision, error)
}

type LifecycleSource interface {
	Drain(ctx context.Context, handle func(context.Context, LifecycleEvent) error) (int, error)
	Name() string
}

type StoreLifecycleHandler struct{ Store Store }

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
		if ev.IntoSubjectID == ev.SubjectID {
			return LifecycleDecision{Outcome: LifecycleRefused, Reason: "a subject cannot be merged into itself (LG-28b)"}, nil
		}
	}
	return h.Store.ApplyLifecycleEvent(ctx, ev)
}

type PushLifecycleSource struct{}

func (PushLifecycleSource) Name() string {
	return "push(POST /internal/v1/subjects/lifecycle, delivered by core's billing_lifecycle_outbox)"
}

func (PushLifecycleSource) Drain(context.Context, func(context.Context, LifecycleEvent) error) (int, error) {
	return 0, nil
}

func DrainLifecycle(ctx context.Context, src LifecycleSource, handler LifecycleHandler) (int, error) {
	log.Info().Str("source", src.Name()).Msg("billing org-lifecycle consumer wired")
	return src.Drain(ctx, func(ctx context.Context, ev LifecycleEvent) error {
		decision, err := handler.HandleEvent(ctx, ev)
		if err != nil {
			return err
		}
		if decision.Outcome == LifecycleRefused {
			log.Error().
				Str("event", string(ev.Kind)).
				Str("subject", ev.SubjectID).
				Str("reason", decision.Reason).
				Msg("billing refused an org lifecycle event")
		}
		return nil
	})
}
