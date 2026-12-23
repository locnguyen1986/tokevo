// Package routing bridges the public engine's NoRoute fallback to the core
// route tree (InProcessProxy) and proxies the auth boundary (ServiceProxy).
package routing

import (
	"github.com/gin-gonic/gin"
)

// InProcessProxy wraps a gin.Engine that owns the core route tree and
// exposes it as a gin.HandlerFunc the gateway engine can register as
// its NoRoute fallback.
type InProcessProxy struct {
	core *gin.Engine
}

// NewInProcessProxy constructs the dispatcher around the core engine.
// Pass the same engine that core routes were mounted on.
func NewInProcessProxy(core *gin.Engine) *InProcessProxy {
	if core == nil {
		panic("routing.NewInProcessProxy: core engine required")
	}
	return &InProcessProxy{core: core}
}

// Handler returns a gin.HandlerFunc that re-dispatches the current
// request through the core engine. gin.Engine.HandleContext re-uses
// the existing http.ResponseWriter and *http.Request, so the response
// flows back to the original client without an extra copy.
//
// Two gin internals matter here:
//
//  1. HandleContext calls c.reset() which wipes c.Keys (gin/context.go).
//     The gateway-populated contract.AuthorizedRequest survives that
//     reset because contract.SetAuthorizedRequest also stores it on
//     the *http.Request's context.Context. RequireAuthorizedRequest
//     reads from either location via AuthorizedRequestFromContext, so
//     the handoff is transparent to handlers.
//
//  2. HandleContext does NOT restore c.handlers after returning — it
//     only restores c.index. If we let control fall back into the
//     gateway's outer c.Next() loop, that loop iterates whatever
//     c.handlers points at, which is now core's chain (RAA + the
//     matched route handler). c.index gets bumped past RAA and gin
//     happily runs the core route handler from the gateway's outer
//     loop — bypassing the abort RAA emitted. We call c.Abort() here
//     to set c.index past the chain so the outer loop exits cleanly,
//     leaving core's response intact.
func (p *InProcessProxy) Handler() gin.HandlerFunc {
	core := p.core
	return func(c *gin.Context) {
		core.HandleContext(c)
		// Prevent gateway's outer middleware chain from re-running
		// core's handler list (see HandleContext gotcha above).
		c.Abort()
	}
}
