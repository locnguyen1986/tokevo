package organization

import "context"

type actorContextKey struct{}

func WithActor(ctx context.Context, actor string) context.Context {
	if actor == "" {
		return ctx
	}
	return context.WithValue(ctx, actorContextKey{}, actor)
}

const ActorUnknown = "unattributed"

func actorFrom(ctx context.Context) string {
	if ctx == nil {
		return ActorUnknown
	}
	if v, ok := ctx.Value(actorContextKey{}).(string); ok && v != "" {
		return v
	}
	return ActorUnknown
}
