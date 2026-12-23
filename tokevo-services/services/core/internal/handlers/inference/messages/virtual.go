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

type virtualModels interface {
	Lookup(ctx context.Context, requested string) (*domainmodel.VirtualModel, bool)
}

var forwardAttempt = (*MessagesHandler).forwardPlatform

type virtualCandidate struct {
	model         string
	providerModel *domainmodel.ProviderModel
	provider      *domainmodel.Provider
}

func (h *MessagesHandler) forwardVirtual(ctx context.Context, c *gin.Context, userID uint, path string, billable bool,
	vm *domainmodel.VirtualModel, req messagesrequests.AnthropicMessagesRequest) error {
	limitSubject := usagelimitguard.ResolveSubject(ctx, c, h.usageLimitSvc, userID)

	candidates := h.virtualCandidates(ctx, c, vm)
	if len(candidates) == 0 {
		return h.writeErrorResponse(c, http.StatusServiceUnavailable, "api_error",
			fmt.Sprintf("%s: no candidate model is available", vm.PublicID), vm.PublicID)
	}
	if !billable {
		candidates = candidates[:1]
	}

	abandoned := 0
	for i, cand := range candidates {
		last := i == len(candidates)-1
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
				return vm.FallsBackOn(status) && c.Request.Context().Err() == nil
			}
		}
		handled, err := forwardAttempt(h, ctx, c, userID, path, billable, cand.model, attemptReq,
			cand.providerModel, cand.provider, limitSubject, opts)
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
	return h.writeErrorResponse(c, http.StatusServiceUnavailable, "api_error",
		fmt.Sprintf("%s: every candidate model failed", vm.PublicID), vm.PublicID)
}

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
