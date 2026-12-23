package realtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/rs/zerolog/log"

	"tokevo/core/internal/domain/billing/billingsettle"
	"tokevo/core/internal/domain/limits/usagelimits"
	"tokevo/core/internal/handlers/inference/creditgate"
)

const (
	typeRealtime      = "realtime"
	typeTranscription = "transcription"
)

const drainWait = 10 * time.Second

const writeTimeout = 10 * time.Second

type session struct {
	h             *Handler
	id            string
	meter         *meter
	kind          string
	model         pricedModel
	cap           int
	upstream      *websocket.Conn
	client        *websocket.Conn
	browserDriven bool
	claim         func(ctx context.Context, kind, id string) bool
	releasing     map[string]bool
	release       func(ctx context.Context, kind, id string)
	reclaim       func(ctx context.Context, kind, id string) bool

	mu            sync.Mutex
	transcription *pricedModel
	wantAuto      bool
	vadOn         bool
	rate          int64
	pendingRate   int64
	audioTotal    float64
	start         time.Time
	commitPoint   float64
	speechEnd     float64
	pending       []*ticket
	byEvent       map[string]*ticket
	byResponse    map[string]*ticket
	byItem        map[string]*ticket
	nextEvent     int
	refused       error

	lastFrame atomic.Int64
	closing   atomic.Bool
	done      chan struct{}
	doneOnce  sync.Once
	reason    atomic.Value
}

type closeReason struct {
	code websocket.StatusCode
	text string
}

func newSession(h *Handler, id string, m *meter, kind string, model pricedModel, cap int) *session {
	s := &session{h: h, id: id, meter: m, kind: kind, model: model, cap: cap, wantAuto: true, vadOn: true,
		rate: 48000, byEvent: map[string]*ticket{}, byResponse: map[string]*ticket{}, byItem: map[string]*ticket{},
		start: time.Now(), done: make(chan struct{})}
	s.touch()
	return s
}

func (s *session) touch() { s.lastFrame.Store(time.Now().UnixNano()) }

func (s *session) rearm(upstream *websocket.Conn) {
	s.upstream = upstream
	s.done = make(chan struct{})
	s.doneOnce = sync.Once{}
	s.closing.Store(false)
	s.touch()
	s.mu.Lock()
	carried := map[*ticket]bool{}
	for _, tk := range s.byResponse {
		carried[tk] = true
	}
	for _, tk := range s.byItem {
		carried[tk] = true
	}
	s.mu.Unlock()
	if len(carried) > 0 {
		time.AfterFunc(carriedWait, func() { s.settleUnreported(context.Background(), carried) })
	}
}

func (s *session) end(code websocket.StatusCode, text string) {
	s.doneOnce.Do(func() {
		s.reason.Store(closeReason{code: code, text: text})
		close(s.done)
	})
}

func (s *session) closeReason() closeReason {
	if r, ok := s.reason.Load().(closeReason); ok {
		return r
	}
	return closeReason{code: websocket.StatusNormalClosure}
}

func (s *session) writeUpstream(ctx context.Context, raw []byte) error {
	wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), writeTimeout)
	defer cancel()
	return s.upstream.Write(wctx, websocket.MessageText, raw)
}

func (s *session) writeClient(ctx context.Context, raw []byte) {
	if s.client == nil {
		return
	}
	wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), writeTimeout)
	defer cancel()
	if err := s.client.Write(wctx, websocket.MessageText, raw); err != nil {
		s.end(websocket.StatusGoingAway, "client write failed")
	}
}

func (s *session) initialUpdate() []byte {
	sess := map[string]any{"type": s.kind}
	if s.kind == typeRealtime {
		sess["max_output_tokens"] = s.cap
		sess["audio"] = map[string]any{"input": map[string]any{
			"turn_detection": map[string]any{"type": "server_vad", "create_response": false},
		}}
	}
	raw, _ := json.Marshal(map[string]any{"type": "session.update", "event_id": "tkrt_init", "session": sess})
	return raw
}

func (s *session) presented(raw []byte, eventType string) []byte {
	o, err := decodeObject(raw)
	if err != nil {
		return raw
	}
	sess := o.child("session")
	td := sess.child("audio").child("input").child("turn_detection")
	if td == nil {
		return raw
	}
	s.mu.Lock()
	td["create_response"] = s.wantAuto
	s.mu.Unlock()
	if eventType != "" {
		o["type"] = eventType
	}
	out, err := json.Marshal(o)
	if err != nil {
		return raw
	}
	return out
}

func (s *session) fromClient(ctx context.Context, raw []byte) error {
	ev, err := eventType(raw)
	if err != nil {
		s.writeClient(ctx, errorEvent("invalid_request_error", "invalid_json", err.Error(), "", ""))
		return nil
	}
	switch ev.Type {
	case "input_audio_buffer.append":
		var a map[string]json.RawMessage
		var audio string
		_ = json.Unmarshal(raw, &a)
		_ = json.Unmarshal(a["audio"], &audio)
		s.mu.Lock()
		s.audioTotal += float64(audioBytes(audio)) / float64(s.inputRateLocked())
		s.mu.Unlock()
	case "input_audio_buffer.clear":
		s.mu.Lock()
		s.commitPoint, s.speechEnd = s.audioNowLocked(), 0
		s.mu.Unlock()
	case "session.update":
		out, problem := s.controlSessionUpdate(ctx, raw)
		if problem != nil {
			s.writeClient(ctx, problem)
			return nil
		}
		raw = out
	case "response.create":
		return s.clientResponse(ctx, raw, ev)
	}
	return s.writeUpstream(ctx, raw)
}

func (s *session) controlSessionUpdate(ctx context.Context, raw []byte) ([]byte, []byte) {
	o, err := decodeObject(raw)
	if err != nil {
		return nil, errorEvent("invalid_request_error", "invalid_json", "session.update must be a JSON object", "", "")
	}
	ev := envelope{EventID: o.str("event_id")}
	sess := o.child("session")
	if sess == nil {
		return raw, nil
	}
	delete(sess, "model")
	if s.kind == typeRealtime {
		sess["max_output_tokens"] = capTokens(sess["max_output_tokens"], s.cap)
	}
	input := sess.child("audio").child("input")
	if input != nil {
		if format := input.child("format"); format != nil {
			s.mu.Lock()
			s.pendingRate = bytesPerSecond(format)
			s.mu.Unlock()
		}
		if v, present := input["turn_detection"]; present {
			if td, ok := v.(map[string]any); ok && td != nil {
				want := true
				if b, ok := td["create_response"].(bool); ok {
					want = b
				}
				td["create_response"] = false
				s.mu.Lock()
				s.wantAuto, s.vadOn = want, true
				s.mu.Unlock()
			} else {
				s.mu.Lock()
				s.vadOn = false
				s.mu.Unlock()
			}
		}
		if v, present := input["transcription"]; present {
			tr, ok := v.(map[string]any)
			if !ok || tr == nil {
				s.mu.Lock()
				s.transcription = nil
				s.mu.Unlock()
			} else {
				name, _ := tr["model"].(string)
				model, problem := s.h.resolveTranscriptionModel(ctx, name)
				if problem != "" {
					return nil, errorEvent("invalid_request_error", "model_not_found", problem,
						"session.audio.input.transcription.model", ev.EventID)
				}
				tr["model"] = model.upstream
				s.mu.Lock()
				s.transcription = &model
				s.mu.Unlock()
			}
		}
	}
	out, err := json.Marshal(o)
	if err != nil {
		return nil, errorEvent("invalid_request_error", "invalid_json", "session.update could not be re-encoded", "", ev.EventID)
	}
	return out, nil
}

func (s *session) clientResponse(ctx context.Context, raw []byte, ev envelope) error {
	o, err := decodeObject(raw)
	if err != nil {
		s.writeClient(ctx, errorEvent("invalid_request_error", "invalid_json", "response.create must be a JSON object", "", ev.EventID))
		return nil
	}
	resp := o.ensureChild("response")
	resp["max_output_tokens"] = capTokens(resp["max_output_tokens"], s.cap)
	delete(resp, "model")
	return s.startTurn(ctx, o)
}

func (s *session) startTurn(ctx context.Context, create object) error {
	tk, err := s.meter.openTurn(ctx, s.model, s.cap)
	if err != nil {
		s.refuse(ctx, err, create.str("event_id"))
		return nil
	}
	eventID := create.str("event_id")
	s.mu.Lock()
	if eventID == "" {
		s.nextEvent++
		eventID = fmt.Sprintf("tkrt_evt_%d", s.nextEvent)
		create["event_id"] = eventID
	}
	s.pending = append(s.pending, tk)
	s.byEvent[eventID] = tk
	s.mu.Unlock()
	raw, err := json.Marshal(create)
	if err != nil {
		s.dropPending(ctx, tk, eventID, "response.create could not be encoded")
		return nil
	}
	if err := tk.dispatch(ctx, func() error { return s.writeUpstream(ctx, raw) }); err != nil {
		s.dropPending(ctx, tk, eventID, "response.create could not be sent upstream")
		return err
	}
	return nil
}

func (s *session) dropPending(ctx context.Context, tk *ticket, eventID, reason string) {
	s.mu.Lock()
	delete(s.byEvent, eventID)
	for i, p := range s.pending {
		if p == tk {
			s.pending = append(s.pending[:i], s.pending[i+1:]...)
			break
		}
	}
	s.mu.Unlock()
	if tk.awaitDispatch() {
		tk.settle(ctx, settledUsage{known: true, outcome: billingsettle.OutcomeProviderRejectedBeforeWork, reason: reason})
		return
	}
	tk.abandon(ctx, reason)
}

func (s *session) refuse(ctx context.Context, err error, eventID string) {
	errType := "insufficient_quota"
	code, message := "insufficient_quota", "the organization's credit or usage limit does not cover another turn"
	if refusal, ok := creditgate.Refused(err); ok && refusal != nil {
		message = refusal.Detail
		if refusal.Code != "insufficient_credit" && refusal.HTTPStatus != 402 {
			code = refusal.Code
		}
	} else if !isLimitError(err) {
		errType, code, message = "server_error", "billing_unavailable", "billing could not admit the turn; retry shortly"
	}
	s.mu.Lock()
	s.refused = err
	s.mu.Unlock()
	log.Info().Err(err).Str("session", s.id).Str("code", code).Msg("[realtime] turn refused; closing the session")
	s.writeClient(ctx, errorEvent(errType, code, message, "", eventID))
	s.end(websocket.StatusPolicyViolation, code)
}

func (s *session) fromUpstream(ctx context.Context, raw []byte) {
	ev, err := eventType(raw)
	if err != nil {
		s.writeClient(ctx, raw)
		return
	}
	switch ev.Type {
	case "session.created", "session.updated":
		s.observeSession(ctx, raw)
		raw = s.presented(raw, "")
	case "input_audio_buffer.committed":
		s.committed(ctx, raw)
	case "input_audio_buffer.speech_stopped":
		var e struct {
			AudioEndMs float64 `json:"audio_end_ms"`
		}
		_ = json.Unmarshal(raw, &e)
		s.mu.Lock()
		s.speechEnd = e.AudioEndMs / 1000
		s.mu.Unlock()
	case "input_audio_buffer.cleared":
		s.mu.Lock()
		s.commitPoint, s.speechEnd = s.audioNowLocked(), 0
		s.mu.Unlock()
	case "response.created":
		s.responseCreated(ctx, raw)
	case "response.done":
		s.responseDone(ctx, raw)
	case "conversation.item.input_audio_transcription.completed", "conversation.item.input_audio_transcription.failed":
		s.itemTranscribed(ctx, raw, ev.Type)
	case "error":
		s.upstreamError(ctx, raw)
	}
	s.writeClient(ctx, raw)
}

func (s *session) observeSession(ctx context.Context, raw []byte) {
	o, err := decodeObject(raw)
	if err != nil {
		return
	}
	input := o.child("session").child("audio").child("input")
	if format := input.child("format"); format != nil {
		s.mu.Lock()
		s.rate, s.pendingRate = bytesPerSecond(format), 0
		s.mu.Unlock()
	}
	if !s.browserDriven || input == nil {
		return
	}
	v, present := input["transcription"]
	if !present {
		return
	}
	tr, _ := v.(map[string]any)
	name, _ := tr["model"].(string)
	if name == "" {
		s.mu.Lock()
		s.transcription = nil
		s.mu.Unlock()
		return
	}
	s.mu.Lock()
	current := s.transcription
	s.mu.Unlock()
	if current != nil && (name == current.upstream || name == current.key) {
		return
	}
	model, problem := s.h.resolveTranscriptionModel(ctx, name)
	if problem != "" {
		log.Warn().Str("session", s.id).Str("model", name).Str("problem", problem).
			Msg("[realtime] a call turned on input transcription with a model core cannot meter; turning it off")
		s.mu.Lock()
		s.transcription = nil
		s.mu.Unlock()
		_ = s.writeUpstream(ctx, mustJSON(map[string]any{"type": "session.update", "event_id": "tkrt_transcription",
			"session": map[string]any{"type": typeRealtime, "audio": map[string]any{"input": map[string]any{"transcription": nil}}}}))
		return
	}
	s.mu.Lock()
	s.transcription = &model
	s.mu.Unlock()
}

func (s *session) inputRateLocked() int64 {
	rate := s.rate
	if s.pendingRate > 0 && s.pendingRate < rate {
		rate = s.pendingRate
	}
	return max(rate, 1)
}

func (s *session) audioNowLocked() float64 {
	if s.browserDriven {
		return time.Since(s.start).Seconds()
	}
	return s.audioTotal
}

func (s *session) committed(ctx context.Context, raw []byte) {
	var c struct {
		ItemID string `json:"item_id"`
	}
	_ = json.Unmarshal(raw, &c)
	if s.claim != nil && c.ItemID != "" && !s.claim(ctx, "item", c.ItemID) {
		return
	}
	s.mu.Lock()
	now := s.audioNowLocked()
	seconds := int64(math.Ceil(max(now-s.commitPoint, 0))) + 1
	next := now
	if s.speechEnd > s.commitPoint && s.speechEnd < now {
		next = s.speechEnd
	}
	s.commitPoint, s.speechEnd = next, 0
	transcription := s.transcription
	auto := s.kind == typeRealtime && s.vadOn && s.wantAuto
	s.mu.Unlock()
	if transcription != nil && c.ItemID != "" {
		tk, err := s.meter.openTranscription(ctx, *transcription, seconds)
		if err != nil {
			s.refuse(ctx, err, "")
			return
		}
		_ = tk.dispatch(ctx, func() error { return nil })
		s.mu.Lock()
		s.byItem[c.ItemID] = tk
		s.mu.Unlock()
	}
	if auto {
		_ = s.startTurn(ctx, object{"type": "response.create"})
	}
}

func (s *session) responseCreated(ctx context.Context, raw []byte) {
	var r struct {
		Response struct {
			ID              string `json:"id"`
			MaxOutputTokens any    `json:"max_output_tokens"`
		} `json:"response"`
	}
	_ = json.Unmarshal(raw, &r)
	if s.claim != nil && !s.claim(ctx, "response", r.Response.ID) {
		s.mu.Lock()
		var tk *ticket
		var eventID string
		if len(s.pending) > 0 {
			tk = s.pending[0]
			for id, p := range s.byEvent {
				if p == tk {
					eventID = id
				}
			}
		}
		s.mu.Unlock()
		if tk != nil {
			s.dropPending(ctx, tk, eventID, "another replica metered the response")
		}
		return
	}
	s.mu.Lock()
	var tk *ticket
	if len(s.pending) > 0 {
		tk = s.pending[0]
		s.pending = s.pending[1:]
		for id, p := range s.byEvent {
			if p == tk {
				delete(s.byEvent, id)
			}
		}
	}
	s.mu.Unlock()
	if tk == nil && s.browserDriven {
		var err error
		tk, err = s.meter.openTurn(ctx, s.model, s.browserTurnCap(r.Response.MaxOutputTokens))
		if err != nil {
			_ = s.writeUpstream(ctx, mustJSON(map[string]any{"type": "response.cancel", "response_id": r.Response.ID}))
			s.refuse(ctx, err, "")
			return
		}
		_ = tk.dispatch(ctx, func() error { return nil })
	}
	if tk == nil {
		log.Warn().Str("session", s.id).Str("response", r.Response.ID).
			Msg("[realtime] upstream started a response core did not admit; cancelling it")
		_ = s.writeUpstream(ctx, mustJSON(map[string]any{"type": "response.cancel", "response_id": r.Response.ID}))
		return
	}
	s.mu.Lock()
	s.byResponse[r.Response.ID] = tk
	s.mu.Unlock()
}

func (s *session) responseDone(ctx context.Context, raw []byte) {
	var r struct {
		Response struct {
			ID              string          `json:"id"`
			Status          string          `json:"status"`
			Usage           json.RawMessage `json:"usage"`
			MaxOutputTokens any             `json:"max_output_tokens"`
		} `json:"response"`
	}
	_ = json.Unmarshal(raw, &r)
	s.mu.Lock()
	tk := s.byResponse[r.Response.ID]
	delete(s.byResponse, r.Response.ID)
	s.mu.Unlock()
	if tk == nil {
		tk = s.unseen(ctx, "response", r.Response.ID, func() (*ticket, error) {
			return s.meter.openTurn(ctx, s.model, s.browserTurnCap(r.Response.MaxOutputTokens))
		})
	}
	if tk == nil {
		return
	}
	usage, known, err := parseTurnUsage(r.Response.Usage)
	if err != nil {
		log.Error().Err(err).Str("session", s.id).Msg("[realtime] response.done usage contradicts itself; settling with no rated figure")
	}
	tk.settle(ctx, settledUsage{known: known, turn: usage, outcome: outcomeOf(r.Response.Status), status: r.Response.Status})
}

const realtimeOutputMax = 4096

func (s *session) browserTurnCap(v any) int {
	limit := realtimeOutputMax
	if pm := s.model.providerModel; pm != nil && pm.TokenLimits != nil && pm.TokenLimits.MaxCompletionTokens > 0 {
		limit = pm.TokenLimits.MaxCompletionTokens
	}
	switch n := v.(type) {
	case float64:
		if n >= 1 && int(n) > s.cap {
			return min(int(n), limit)
		}
	case string:
		if n == "inf" {
			return max(limit, s.cap)
		}
	}
	return s.cap
}

func (s *session) unseen(ctx context.Context, kind, id string, open func() (*ticket, error)) *ticket {
	if !s.browserDriven || s.claim == nil || id == "" {
		return nil
	}
	s.mu.Lock()
	mine := s.releasing[kind+":"+id]
	delete(s.releasing, kind+":"+id)
	s.mu.Unlock()
	if !mine && !s.claim(ctx, kind, id) && (s.reclaim == nil || !s.reclaim(ctx, kind, id)) {
		return nil
	}
	tk, err := open()
	if err != nil {
		s.refuse(ctx, err, "")
		return nil
	}
	_ = tk.dispatch(ctx, func() error { return nil })
	return tk
}

var carriedWait = 2 * time.Minute

func (s *session) settleUnreported(ctx context.Context, carried map[*ticket]bool) {
	left := map[string]*ticket{}
	s.mu.Lock()
	for id, tk := range s.byResponse {
		if carried[tk] {
			delete(s.byResponse, id)
			left["response:"+id] = tk
		}
	}
	for id, tk := range s.byItem {
		if carried[tk] {
			delete(s.byItem, id)
			left["item:"+id] = tk
		}
	}
	s.releasingLocked(left)
	s.mu.Unlock()
	s.settleReleased(ctx, left, "unreported_after_reattach")
}

func (s *session) releasingLocked(left map[string]*ticket) {
	if s.releasing == nil {
		s.releasing = map[string]bool{}
	}
	for key := range left {
		if !strings.HasPrefix(key, "pending:") {
			s.releasing[key] = true
		}
	}
}

func (s *session) settleReleased(ctx context.Context, left map[string]*ticket, reason string) {
	for _, tk := range left {
		tk.settle(ctx, settledUsage{outcome: billingsettle.OutcomeClientDisconnect, reason: reason})
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for key := range left {
		if !s.releasing[key] {
			continue
		}
		delete(s.releasing, key)
		if kind, id, ok := strings.Cut(key, ":"); ok && s.release != nil {
			s.release(ctx, kind, id)
		}
	}
}

func (s *session) itemTranscribed(ctx context.Context, raw []byte, typ string) {
	var it struct {
		ItemID string          `json:"item_id"`
		Usage  json.RawMessage `json:"usage"`
	}
	_ = json.Unmarshal(raw, &it)
	s.mu.Lock()
	tk := s.byItem[it.ItemID]
	delete(s.byItem, it.ItemID)
	transcription := s.transcription
	s.mu.Unlock()
	usage, known := parseItemUsage(it.Usage)
	if tk == nil && transcription != nil {
		tk = s.unseen(ctx, "item", it.ItemID, func() (*ticket, error) {
			return s.meter.openTranscription(ctx, *transcription, usage.Seconds+1)
		})
	}
	if tk == nil {
		return
	}
	outcome := billingsettle.OutcomeProviderSuccess
	if typ == "conversation.item.input_audio_transcription.failed" {
		outcome = billingsettle.OutcomeProviderErrorAfterWork
	}
	tk.settle(ctx, settledUsage{known: known, seconds: usage.Seconds, outcome: outcome, status: "completed"})
}

func (s *session) upstreamError(ctx context.Context, raw []byte) {
	var e struct {
		Error struct {
			EventID string `json:"event_id"`
		} `json:"error"`
	}
	_ = json.Unmarshal(raw, &e)
	if e.Error.EventID == "" {
		return
	}
	s.mu.Lock()
	tk := s.byEvent[e.Error.EventID]
	s.mu.Unlock()
	if tk != nil {
		s.dropPending(ctx, tk, e.Error.EventID, "upstream refused the response.create")
	}
}

func (s *session) drain(ctx context.Context, upstreamOpen, cancel bool) {
	if upstreamOpen {
		if cancel {
			s.mu.Lock()
			ids := make([]string, 0, len(s.byResponse))
			for id := range s.byResponse {
				ids = append(ids, id)
			}
			s.mu.Unlock()
			for _, id := range ids {
				_ = s.writeUpstream(ctx, mustJSON(map[string]any{"type": "response.cancel", "response_id": id}))
			}
		}
		deadline := time.Now().Add(drainWait)
		for time.Now().Before(deadline) {
			s.mu.Lock()
			open := len(s.byResponse) + len(s.byItem) + len(s.pending)
			s.mu.Unlock()
			if open == 0 {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	s.mu.Lock()
	left := map[string]*ticket{}
	for id, tk := range s.byResponse {
		left["response:"+id] = tk
	}
	for id, tk := range s.byItem {
		left["item:"+id] = tk
	}
	for i, tk := range s.pending {
		left[fmt.Sprintf("pending:%d", i)] = tk
	}
	s.byResponse, s.byItem, s.pending, s.byEvent = map[string]*ticket{}, map[string]*ticket{}, nil, map[string]*ticket{}
	s.releasingLocked(left)
	s.mu.Unlock()
	s.settleReleased(ctx, left, "session_closed_before_usage")
}

func (s *session) watch(ctx context.Context, maxDuration, idle time.Duration, drain <-chan struct{}) {
	deadline := time.NewTimer(maxDuration)
	defer deadline.Stop()
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-s.done:
			return
		case <-ctx.Done():
			s.end(websocket.StatusGoingAway, "request cancelled")
			return
		case <-drain:
			s.end(websocket.StatusGoingAway, "server restarting; reconnect")
			return
		case <-deadline.C:
			s.end(websocket.StatusNormalClosure, "session_expired")
			return
		case <-tick.C:
			if idle > 0 && time.Since(time.Unix(0, s.lastFrame.Load())) > idle {
				s.end(websocket.StatusNormalClosure, "session_idle")
				return
			}
		}
	}
}

func mustJSON(v any) []byte {
	raw, _ := json.Marshal(v)
	return raw
}

func isLimitError(err error) bool {
	var limit *usagelimits.LimitExceededError
	return errors.As(err, &limit)
}
