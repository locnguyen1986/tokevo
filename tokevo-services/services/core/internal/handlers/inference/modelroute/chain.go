package modelroute

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"

	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/catalog/routingcost"
	"tokevo/core/internal/domain/limits/usagelimits"
	"tokevo/core/internal/domain/routing/modelrouter"
	"tokevo/core/internal/handlers/inference/byokroute"
	"tokevo/core/internal/handlers/inference/passthrough"
)

const HeaderFallbackModels = "X-Tokevo-Fallback-Models"

const MaxRequestFallbackModels = 4

const maxHeaderBytes = 1024

type ModelResolver func(ctx context.Context, model string) (*domainmodel.ProviderModel, *domainmodel.Provider, error)

type Chain struct {
	Virtual     *domainmodel.VirtualModel
	Models      []string
	fallsBackOn func(status int) bool
	decision    *modelrouter.Decision
	announce    bool
}

type ChainRequest struct {
	Requested    string
	Dialect      modelrouter.Dialect
	UserID       uint
	Generates    bool
	Stateful     bool
	Continuation *modelrouter.Continuation
	Virtual      VirtualModels
	Router       Router
	Resolve      ModelResolver
}

func Plan(ctx context.Context, c *gin.Context, req ChainRequest) (*Chain, error) {
	mayFallBack := req.Generates && !req.Stateful
	if req.Virtual != nil && req.Resolve != nil {
		if vm, ok := req.Virtual.Lookup(ctx, req.Requested); ok {
			if !vm.Fuses() {
				return virtualChain(ctx, vm, req.Resolve, mayFallBack)
			}
			if req.Generates {
				return nil, &Error{Status: http.StatusBadRequest, Message: vm.PublicID + " is a fusion model; it answers only generation requests with a JSON body"}
			}
			return &Chain{Models: []string{vm.Judge}, fallsBackOn: defaultFallsBackOn}, nil
		}
	}
	if modelrouter.IsVirtualModel(req.Requested) {
		model, decision, err := resolve(ctx, c, req.Router, req.Requested, req.Dialect, req.UserID,
			Options{CacheOnly: !req.Generates, Continuation: req.Continuation})
		if err != nil {
			return nil, err
		}
		chain := &Chain{Models: []string{model}, fallsBackOn: defaultFallsBackOn, decision: decision}
		if decision != nil && mayFallBack {
			for _, alt := range decision.Alternates() {
				chain.Models = append(chain.Models, alt.Model)
			}
			chain.announce = len(chain.Models) > 1
		}
		return chain, nil
	}
	return requestedChain(ctx, c, req, mayFallBack)
}

func virtualChain(ctx context.Context, vm *domainmodel.VirtualModel, resolve ModelResolver, mayFallBack bool) (*Chain, error) {
	chain := &Chain{Virtual: vm, fallsBackOn: vm.FallsBackOn, announce: true}
	limit := vm.MaxAttempts
	if !mayFallBack || limit <= 0 {
		limit = 1
	}
	for _, id := range vm.Candidates {
		if len(chain.Models) >= limit {
			break
		}
		pm, provider, err := resolve(ctx, id)
		if err != nil || pm == nil || provider == nil {
			log.Info().Err(err).Str("virtual_model", vm.PublicID).Str("candidate", id).
				Msg("[virtual-model] candidate is not servable; skipped")
			continue
		}
		model := id
		if pm.ModelPublicID != "" {
			model = pm.ModelPublicID
		}
		chain.Models = append(chain.Models, model)
	}
	if len(chain.Models) == 0 {
		return nil, &Error{Status: http.StatusServiceUnavailable, Message: vm.PublicID + ": no candidate model is available"}
	}
	return chain, nil
}

func requestedChain(ctx context.Context, c *gin.Context, req ChainRequest, mayFallBack bool) (*Chain, error) {
	chain := &Chain{Models: []string{req.Requested}, fallsBackOn: defaultFallsBackOn}
	asked, err := requestFallbackModels(c)
	if err != nil {
		return nil, err
	}
	if len(asked) == 0 || !mayFallBack || req.Resolve == nil {
		return chain, nil
	}
	seen := map[string]bool{strings.ToLower(req.Requested): true}
	if pm, _, rerr := req.Resolve(ctx, req.Requested); rerr == nil && pm != nil {
		seen[strings.ToLower(pm.ModelPublicID)] = true
	}
	for _, id := range asked {
		pm, provider, rerr := req.Resolve(ctx, id)
		if rerr != nil || pm == nil || provider == nil {
			log.Info().Err(rerr).Str("candidate", id).Msg("[fallback] requested fallback model is not servable; skipped")
			continue
		}
		model := id
		if pm.ModelPublicID != "" {
			model = pm.ModelPublicID
		}
		if key := strings.ToLower(model); !seen[key] {
			seen[key] = true
			chain.Models = append(chain.Models, model)
		}
	}
	chain.announce = true
	return chain, nil
}

func requestFallbackModels(c *gin.Context) ([]string, error) {
	raw := strings.Join(c.Request.Header.Values(HeaderFallbackModels), ",")
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	if len(raw) > maxHeaderBytes {
		return nil, &Error{Status: http.StatusBadRequest,
			Message: fmt.Sprintf("%s must be at most %d characters", HeaderFallbackModels, maxHeaderBytes)}
	}
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if id := strings.TrimSpace(part); id != "" {
			out = append(out, id)
		}
	}
	if len(out) > MaxRequestFallbackModels {
		return nil, &Error{Status: http.StatusBadRequest,
			Message: fmt.Sprintf("%s names %d models; at most %d are allowed", HeaderFallbackModels, len(out), MaxRequestFallbackModels)}
	}
	return out, nil
}

func defaultFallsBackOn(status int) bool {
	for _, s := range domainmodel.DefaultVirtualModelFallbackOn {
		if s == status {
			return true
		}
	}
	return false
}

type Attempt struct {
	Model   string
	Abandon func(status int) bool
}

func (ch *Chain) Run(ctx context.Context, c *gin.Context, forward func(a Attempt) error) error {
	for i, model := range ch.Models {
		last := i == len(ch.Models)-1
		ch.begin(ctx, c, i)
		attempt := Attempt{Model: model}
		if !last {
			attempt.Abandon = func(status int) bool {
				return ch.fallsBackOn(status) && c.Request.Context().Err() == nil
			}
		}
		err := forward(attempt)
		if last {
			return err
		}
		reason := abandonReason(err)
		if reason == "" || c.Writer.Written() {
			return err
		}
		log.Warn().Str("requested", ch.name()).Str("candidate", model).Str("cause", reason).Int("attempt", i+1).
			Msg("[fallback] candidate could not serve; trying the next")
	}
	return &Error{Status: http.StatusServiceUnavailable, Message: ch.name() + ": no candidate model is available"}
}

func abandonReason(err error) string {
	var breach *usagelimits.LimitExceededError
	if errors.As(err, &breach) {
		return "usage_limit"
	}
	var gaveUp *passthrough.AbandonedError
	if errors.As(err, &gaveUp) {
		return "upstream_" + strconv.Itoa(gaveUp.Status)
	}
	return ""
}

func (ch *Chain) name() string {
	switch {
	case ch.Virtual != nil:
		return ch.Virtual.PublicID
	case ch.decision != nil:
		return ch.decision.Requested
	default:
		return ch.Models[0]
	}
}

func (ch *Chain) begin(ctx context.Context, c *gin.Context, i int) {
	if i > 0 {
		passthrough.ResetOrgKeyFallback(c)
		c.Writer.Header().Del(byokroute.CredentialSourceHeader)
		if ch.decision != nil {
			served := ch.decision.UseAlternate(i - 1)
			if record := routingcost.FromContext(ctx); record != nil {
				record.ModelRoute = served.JSON()
			}
		}
	}
	if !ch.announce {
		return
	}
	if ch.Virtual != nil {
		c.Header(HeaderVirtualModel, ch.Virtual.PublicID)
	}
	c.Header(HeaderRoutedModel, ch.Models[i])
	c.Header(HeaderFallbackAttempts, strconv.Itoa(i))
}
