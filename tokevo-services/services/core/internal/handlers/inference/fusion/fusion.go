package fusion

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/catalog/routingcost"
	"tokevo/core/internal/handlers/inference/creditgate"
	"tokevo/core/internal/handlers/inference/modelroute"
	"tokevo/core/internal/handlers/inference/refusaldialect"
	middlewares "tokevo/core/internal/middleware"
)

const HeaderFusionID = "X-Tokevo-Fusion-Id"

const HeaderPanelAnswers = "X-Tokevo-Fusion-Answers"

const panelWait = 4 * time.Minute

type VirtualModels interface {
	Lookup(ctx context.Context, requested string) (*domainmodel.VirtualModel, bool)
}

type Runner struct {
	virtual VirtualModels
	serve   http.Handler
	wait    time.Duration
}

func New(virtual VirtualModels, serve http.Handler) *Runner {
	return &Runner{virtual: virtual, serve: serve, wait: panelWait}
}

func (r *Runner) Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		if r == nil || r.virtual == nil || c.Request.Method != http.MethodPost {
			c.Next()
			return
		}
		d, ok := dialects[c.FullPath()]
		if !ok {
			c.Next()
			return
		}
		middlewares.CaptureRawBody(c)
		raw, ok := middlewares.RawBody(c)
		if !ok {
			c.Next()
			return
		}
		requested, ok := requestedModel(raw)
		if !ok {
			c.Next()
			return
		}
		vm, ok := r.virtual.Lookup(c.Request.Context(), requested)
		if !ok || !vm.Fuses() {
			c.Next()
			return
		}
		c.Abort()
		r.answer(c, d, vm, raw)
	}
}

func (r *Runner) answer(c *gin.Context, d dialect, vm *domainmodel.VirtualModel, raw []byte) {
	req, err := parse(d, raw)
	if err != nil {
		refuse(c, http.StatusBadRequest, "fusion_unsupported", vm.PublicID+": "+err.Error())
		return
	}
	part := routingcost.FusionPart{
		ID: uuid.NewString(), Model: vm.PublicID, Part: routingcost.FusionPanel, Of: len(vm.Candidates) + 1,
	}
	answers := r.panel(c, req, vm, part)
	var drafts []string
	var failed *recorder
	for _, a := range answers {
		switch {
		case a == nil:
		case a.draft != "":
			drafts = append(drafts, a.draft)
		case failed == nil:
			failed = a.response
		}
	}
	if c.Request.Context().Err() != nil {
		return
	}
	c.Header(HeaderFusionID, part.ID)
	c.Header(modelroute.HeaderVirtualModel, vm.PublicID)
	c.Header(HeaderPanelAnswers, fmt.Sprintf("%d/%d", len(drafts), len(vm.Candidates)))
	if len(drafts) == 0 {
		if failed == nil {
			refuse(c, http.StatusGatewayTimeout, "fusion_timeout", vm.PublicID+": no model answered in time")
			return
		}
		failed.relay(c.Writer)
		return
	}
	body, err := req.judge(vm.Judge, drafts)
	if err != nil {
		refuse(c, http.StatusInternalServerError, "fusion_failed", vm.PublicID+": the answers could not be compared")
		return
	}
	part.Part = routingcost.FusionJudge
	c.Header(modelroute.HeaderRoutedModel, vm.Judge)
	r.serve.ServeHTTP(c.Writer, sub(c.Request, body, part, middlewares.RequestIDFromContext(c)))
}

type panelAnswer struct {
	draft    string
	response *recorder
}

func (r *Runner) panel(c *gin.Context, req *request, vm *domainmodel.VirtualModel, part routingcost.FusionPart) []*panelAnswer {
	type result struct {
		index  int
		answer *panelAnswer
	}
	results := make(chan result, len(vm.Candidates))
	for i, model := range vm.Candidates {
		body, err := req.panel(model)
		if err != nil {
			results <- result{index: i}
			continue
		}
		in := sub(c.Request, body, part, uuid.NewString())
		in.Header.Set("Accept", "application/json")
		in.Header.Set("Accept-Encoding", "identity")
		go func() {
			out := newRecorder()
			r.serve.ServeHTTP(out, in)
			answer := &panelAnswer{response: out}
			if out.succeeded() {
				answer.draft = req.dialect.draft(out.body.Bytes())
			}
			if answer.draft == "" {
				log.Info().Str("fusion_model", vm.PublicID).Str("candidate", model).Int("status", out.status()).
					Msg("[fusion] a model gave no usable answer; the judge goes on without it")
			}
			results <- result{index: i, answer: answer}
		}()
	}
	answers := make([]*panelAnswer, len(vm.Candidates))
	timer := time.NewTimer(r.wait)
	defer timer.Stop()
	for range vm.Candidates {
		select {
		case got := <-results:
			answers[got.index] = got.answer
		case <-timer.C:
			log.Warn().Str("fusion_model", vm.PublicID).Msg("[fusion] the judge goes on without the models that are still answering")
			return answers
		}
	}
	return answers
}

func sub(outer *http.Request, body []byte, part routingcost.FusionPart, requestID string) *http.Request {
	in := outer.Clone(routingcost.WithFusionPart(outer.Context(), part))
	in.Body = io.NopCloser(bytes.NewReader(body))
	in.ContentLength = int64(len(body))
	in.TransferEncoding = nil
	in.Header.Del("Content-Length")
	in.Header.Del("Idempotency-Key")
	in.Header.Del(modelroute.HeaderFallbackModels)
	in.Header.Set("Content-Type", "application/json")
	in.Header.Set(middlewares.RequestIDHeader, requestID)
	if strings.TrimSpace(in.Header.Get(creditgate.ClientRequestIDHeader)) == "" {
		in.Header.Set(creditgate.ClientRequestIDHeader, part.ID)
	}
	return in
}

func refuse(c *gin.Context, status int, code, message string) {
	c.JSON(status, refusaldialect.Envelope(refusaldialect.Of(c), status, code, message, nil))
}

var errPrefill = errors.New("a fusion model cannot continue an answer that the request starts; end the conversation with a user message")

var errStateful = errors.New("a fusion model cannot continue a conversation that a provider stores, or run in the background; send the whole conversation")

var errNoConversation = errors.New("the request has no conversation to answer")
