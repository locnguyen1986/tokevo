package modelrouter

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"github.com/rs/zerolog/log"

	"tokevo/core/internal/domain/routing/inferencemetrics"
)

const classifierBudgetGrace = 100 * time.Millisecond

var ErrClassifierTimeout = errors.New("classifier timed out")

type ClassifierTimeoutError struct {
	Timeout time.Duration
}

func (e *ClassifierTimeoutError) Error() string {
	return fmt.Sprintf("classifier gave no answer within %s", e.Timeout)
}

func (e *ClassifierTimeoutError) Is(target error) bool { return target == ErrClassifierTimeout }

type classifySource uint8

const (
	sourceCalled classifySource = iota
	sourceCache
	sourceCoalesced
)

type cachedClassification struct {
	cls   Classification
	usage *atomic.Bool
}

func (c cachedClassification) source() classifySource {
	if c.usage != nil && c.usage.CompareAndSwap(false, true) {
		return sourceCalled
	}
	return sourceCache
}

type classifyFlight struct {
	done         chan struct{}
	cls          Classification
	err          error
	usageClaimed atomic.Bool
}

func (r *Router) classify(ctx context.Context, policy *Policy, subject Subject, state State, live, cacheOnly bool) (Classification, classifySource, error) {
	if !live {
		cls, err := r.callClassifier(ctx, policy, state)
		return cls, sourceCalled, err
	}
	key := cacheKey(policy, subject, state)
	if hit, ok := r.cache.get(key); ok {
		inferencemetrics.ObserveModelRouterClassification(inferencemetrics.ClassificationCacheHit)
		if cacheOnly {
			return hit.cls, sourceCache, nil
		}
		return hit.cls, hit.source(), nil
	}
	if cacheOnly {
		inferencemetrics.ObserveModelRouterClassification(inferencemetrics.ClassificationSkipped)
		return Classification{}, sourceCalled, errClassifierSkipped
	}
	if r.classifier == nil {
		inferencemetrics.ObserveModelRouterClassification(inferencemetrics.ClassificationFailed)
		return Classification{}, sourceCalled, errors.New("no classifier is configured")
	}
	if until, backingOff := r.backingOff(backoffKey(policy)); backingOff {
		inferencemetrics.ObserveModelRouterClassification(inferencemetrics.ClassificationBackoff)
		return Classification{}, sourceCalled, fmt.Errorf("classifier skipped after a recent failure (retry after %s)", until.UTC().Format(time.RFC3339))
	}
	return r.classifyShared(ctx, policy, state, key)
}

func (r *Router) classifyShared(ctx context.Context, policy *Policy, state State, key string) (Classification, classifySource, error) {
	if err := ctx.Err(); err != nil {
		return Classification{}, sourceCalled, err
	}
	r.flightMu.Lock()
	if f, ok := r.flights[key]; ok {
		r.flightMu.Unlock()
		inferencemetrics.ObserveModelRouterClassification(inferencemetrics.ClassificationCoalesced)
		return waitFlight(ctx, f)
	}
	if hit, ok := r.cache.get(key); ok {
		r.flightMu.Unlock()
		inferencemetrics.ObserveModelRouterClassification(inferencemetrics.ClassificationCacheHit)
		return hit.cls, hit.source(), nil
	}
	f := &classifyFlight{done: make(chan struct{})}
	r.flights[key] = f
	r.flightMu.Unlock()

	go r.runFlight(context.WithoutCancel(ctx), policy, state, key, f)
	return waitFlight(ctx, f)
}

func waitFlight(ctx context.Context, f *classifyFlight) (Classification, classifySource, error) {
	select {
	case <-f.done:
		if f.err == nil && f.usageClaimed.CompareAndSwap(false, true) {
			return f.cls, sourceCalled, nil
		}
		return f.cls, sourceCoalesced, f.err
	case <-ctx.Done():
		return Classification{}, sourceCoalesced, ctx.Err()
	}
}

func (r *Router) runFlight(ctx context.Context, policy *Policy, state State, key string, f *classifyFlight) {
	defer func() {
		if p := recover(); p != nil {
			f.cls, f.err = Classification{}, fmt.Errorf("classifier panicked: %v", p)
			r.finishFlight(policy, key, f)
		}
	}()
	f.cls, f.err = r.callClassifierWithin(ctx, policy, state)
	r.finishFlight(policy, key, f)
}

func (r *Router) finishFlight(policy *Policy, key string, f *classifyFlight) {
	switch {
	case f.err != nil && errors.Is(f.err, context.Canceled):
		inferencemetrics.ObserveModelRouterClassification(inferencemetrics.ClassificationFailed)
	case f.err != nil:
		result := inferencemetrics.ClassificationFailed
		if errors.Is(f.err, ErrClassifierTimeout) {
			result = inferencemetrics.ClassificationTimeout
		}
		inferencemetrics.ObserveModelRouterClassification(result)
		r.startBackoff(backoffKey(policy), policy.ClassifierModel, f.err)
	case policy.TierIndex(strings.ToLower(strings.TrimSpace(f.cls.Choice))) >= 0:
		inferencemetrics.ObserveModelRouterClassification(inferencemetrics.ClassificationCalled)
		r.cache.put(key, cachedClassification{cls: f.cls, usage: &f.usageClaimed})
	default:
		inferencemetrics.ObserveModelRouterClassification(inferencemetrics.ClassificationFailed)
	}
	r.flightMu.Lock()
	delete(r.flights, key)
	r.flightMu.Unlock()
	close(f.done)
}

func classifierBudget(policy *Policy) time.Duration {
	timeout := policy.ClassifierTimeout
	if timeout <= 0 {
		timeout = DefaultClassifierTimeout
	}
	return timeout + classifierBudgetGrace
}

func (r *Router) callClassifierWithin(ctx context.Context, policy *Policy, state State) (Classification, error) {
	budget := classifierBudget(policy)
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	type result struct {
		cls Classification
		err error
	}
	out := make(chan result, 1)
	go func() {
		defer func() {
			if p := recover(); p != nil {
				out <- result{err: fmt.Errorf("classifier panicked: %v", p)}
			}
		}()
		cls, err := r.callClassifier(ctx, policy, state)
		out <- result{cls: cls, err: err}
	}()
	select {
	case res := <-out:
		if res.err != nil && errors.Is(res.err, context.DeadlineExceeded) {
			return Classification{}, &ClassifierTimeoutError{Timeout: budget}
		}
		return res.cls, res.err
	case <-ctx.Done():
		return Classification{}, &ClassifierTimeoutError{Timeout: budget}
	}
}

func (r *Router) callClassifier(ctx context.Context, policy *Policy, state State) (Classification, error) {
	if r.classifier == nil {
		return Classification{}, errors.New("no classifier is configured")
	}
	started := r.now()
	cls, err := r.classifier.Classify(ctx, ClassifyRequest{
		Model:    policy.ClassifierModel,
		State:    state,
		Question: TierQuestion(policy.Tiers),
		Extra:    extraQuestions(policy, state),
		Timeout:  policy.ClassifierTimeout,
	})
	if err != nil {
		return Classification{}, err
	}
	if cls == nil {
		return Classification{}, errors.New("classifier returned no answer")
	}
	if cls.Latency == 0 {
		cls.Latency = r.now().Sub(started)
	}
	return *cls, nil
}

func extraQuestions(policy *Policy, state State) map[string]ChoiceQuestion {
	var extra map[string]ChoiceQuestion
	add := func(id string, q ChoiceQuestion) {
		if extra == nil {
			extra = map[string]ChoiceQuestion{}
		}
		extra[id] = q
	}
	if len(policy.Tasks) > 0 {
		add(TaskQuestionID, TaskQuestion(policy.Tasks))
	}
	if policy.AsksCorrection() && len(state.EarlierRequests) > 0 {
		add(CorrectionQuestionID, CorrectionQuestion())
	}
	return extra
}

func (r *Router) backingOff(classifier string) (time.Time, bool) {
	r.backoffMu.Lock()
	defer r.backoffMu.Unlock()
	until, ok := r.backoff[classifier]
	if !ok {
		return time.Time{}, false
	}
	if !r.now().Before(until) {
		delete(r.backoff, classifier)
		return time.Time{}, false
	}
	return until, true
}

func backoffKey(policy *Policy) string {
	org := uint(0)
	if policy.OrganizationID != nil {
		org = *policy.OrganizationID
	}
	return fmt.Sprintf("%s|%d|%s", policy.Scope(), org, policy.ClassifierModel)
}

func (r *Router) startBackoff(key, classifier string, err error) {
	r.backoffMu.Lock()
	r.backoff[key] = r.now().Add(classifierBackoff)
	r.backoffMu.Unlock()
	log.Warn().Err(err).Str("classifier", classifier).Str("policy", key).Dur("backoff", classifierBackoff).
		Msg("[model-router] classifier failed; routing to the fallback tier until it is retried")
}

func cacheKey(policy *Policy, subject Subject, state State) string {
	h := sha256.New()
	policyOrg := uint(0)
	if policy.OrganizationID != nil {
		policyOrg = *policy.OrganizationID
	}
	if subject.OrganizationID != 0 {
		fmt.Fprintf(h, "org:%d|", subject.OrganizationID)
	} else {
		fmt.Fprintf(h, "caller:%d:%s|", subject.UserID, subject.APIKeyID)
	}
	fmt.Fprintf(h, "%s|%d|%d|%s|", policy.Scope(), policyOrg, policy.Version, policy.ClassifierModel)
	raw, _ := json.Marshal(state)
	h.Write(raw)
	return hex.EncodeToString(h.Sum(nil))
}

func observeDecision(d *Decision, err error) {
	switch {
	case err != nil:
		inferencemetrics.ObserveModelRouterDecision(inferencemetrics.RouterDecisionUnroutable)
	case d != nil:
		inferencemetrics.ObserveModelRouterDecision(string(d.Reason))
	}
}
