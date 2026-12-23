package messages

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"

	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/limits/usagelimits"
	"tokevo/core/internal/handlers/inference/modelroute"
	"tokevo/core/internal/handlers/inference/passthrough"
	usagelimitguard "tokevo/core/internal/handlers/inference/usagelimitguard"
	messagesrequests "tokevo/core/internal/requests/messages"
)

// virtualModels is what the handler needs from domainmodel.VirtualModelService.
type virtualModels interface {
	Lookup(ctx context.Context, requested string) (*domainmodel.VirtualModel, bool)
}

// forwardAttempt is the seam one candidate's attempt goes through; tests
// replace it to stand in for an admission the concrete billing gate would make.
var forwardAttempt = (*MessagesHandler).forwardPlatform

// virtualCandidate is one servable link of a virtual model's chain.
type virtualCandidate struct {
	model         string
	providerModel *domainmodel.ProviderModel
	provider      *domainmodel.Provider
}

// forwardVirtual serves a request that named a virtual model (ADR-0005).
//
// The chain's candidates are resolved first; one with no active offering is
// skipped without an attempt (VM-8). Each servable candidate is then forwarded
// as its own request — its own admission at its own price, the Claude Pool's
// rotation first (VM-5) — and handed back, recorded as a failed request, when
// its upstream answers a status in the chain's fallback_on before anything
// reached the client (VM-3, VM-4, VM-6). A candidate a usage limit refuses at
// admission is skipped the same way, with nothing forwarded or recorded (VM-6).
// The last candidate's answer always reaches the client as sent. The organization's own keys (BYOK) are not
// consulted: a virtual model is served on Tokevo capacity.
func (h *MessagesHandler) forwardVirtual(ctx context.Context, c *gin.Context, userID uint, path string, billable bool,
	vm *domainmodel.VirtualModel, req messagesrequests.AnthropicMessagesRequest) error {
	limitSubject := usagelimitguard.ResolveSubject(ctx, c, h.usageLimitSvc, userID)

	candidates := h.virtualCandidates(ctx, c, vm)
	if len(candidates) == 0 {
		return h.writeErrorResponse(c, http.StatusServiceUnavailable, "api_error",
			fmt.Sprintf("%s: no candidate model is available", vm.PublicID), vm.PublicID)
	}
	// count_tokens generates nothing and is not admitted: the first servable
	// candidate counts, with no fallback.
	if !billable {
		candidates = candidates[:1]
	}

	abandoned := 0
	for i, cand := range candidates {
		last := i == len(candidates)-1
		// Set before each attempt: an abandoned attempt wrote nothing, so the
		// attempt that answers is the one these headers describe (VM-7).
		header := c.Writer.Header()
		header.Del(credentialSourceHeader)
		header.Set(modelroute.HeaderVirtualModel, vm.PublicID)
		header.Set(modelroute.HeaderRoutedModel, cand.model)
		header.Set(modelroute.HeaderFallbackAttempts, strconv.Itoa(abandoned))

		attemptReq := req
		attemptReq.Model = cand.model
		var opts attemptOptions
		if !last {
			opts.abandon = func(status int) bool {
				// A client that went away is not served again by anyone.
				return vm.FallsBackOn(status) && c.Request.Context().Err() == nil
			}
		}
		handled, err := forwardAttempt(h, ctx, c, userID, path, billable, cand.model, attemptReq,
			cand.providerModel, cand.provider, limitSubject, opts)
		// A usage limit that caps this candidate (a per-member budget on one
		// model, say) refuses it at admission, before anything is forwarded or
		// written, so the next candidate is free to answer. The last candidate's
		// breach is the route's 429, as for a plain request.
		var breach *usagelimits.LimitExceededError
		if !last && errors.As(err, &breach) {
			abandoned++
			log.Info().Str("virtual_model", vm.PublicID).Str("candidate", cand.model).Int("attempt", i+1).
				Msg("[virtual-model] candidate is over a usage limit; falling back to the next")
			continue
		}
		var gaveUp *passthrough.AbandonedError
		if errors.As(err, &gaveUp) {
			abandoned++
			log.Warn().Str("virtual_model", vm.PublicID).Str("candidate", cand.model).
				Int("upstream_status", gaveUp.Status).Int("attempt", i+1).
				Msg("[virtual-model] candidate could not serve; falling back to the next")
			continue
		}
		return h.forwardResult(c, handled, err, cand.model)
	}
	// Only reachable if the last candidate was abandoned, which opts forbids.
	return h.writeErrorResponse(c, http.StatusServiceUnavailable, "api_error",
		fmt.Sprintf("%s: every candidate model failed", vm.PublicID), vm.PublicID)
}

// virtualCandidates resolves the chain in order, keeping the servable
// candidates, at most MaxAttempts of them.
func (h *MessagesHandler) virtualCandidates(ctx context.Context, c *gin.Context, vm *domainmodel.VirtualModel) []virtualCandidate {
	out := make([]virtualCandidate, 0, len(vm.Candidates))
	for _, id := range vm.Candidates {
		if len(out) >= vm.MaxAttempts {
			break
		}
		providerModel, provider, err := h.resolve(ctx, c, id)
		if err != nil || providerModel == nil || provider == nil {
			log.Info().Err(err).Str("virtual_model", vm.PublicID).Str("candidate", id).
				Msg("[virtual-model] candidate is not servable; skipped")
			continue
		}
		model := id
		if providerModel.ModelPublicID != "" {
			model = providerModel.ModelPublicID
		}
		out = append(out, virtualCandidate{model: model, providerModel: providerModel, provider: provider})
	}
	return out
}
