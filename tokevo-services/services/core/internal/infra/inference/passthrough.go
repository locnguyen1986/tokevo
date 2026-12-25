package inference

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptrace"
	"slices"
	"strconv"
	"strings"
	"time"

	"tokevo/contract/utils/platformerrors"
	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/limits/trafficlimit"
	"tokevo/core/internal/domain/routing/credentialsource"
	"tokevo/core/internal/domain/routing/inferencemetrics"
	"tokevo/core/internal/domain/routing/sessionrouting"

	"github.com/rs/zerolog/log"
	"go.opentelemetry.io/otel/trace"
)

type PassthroughUsage struct {
	ErrorClass         string
	FinishReason       string
	Found              bool
	PromptTokens       int
	CompletionTokens   int
	Images             int
	AudioSeconds       int
	CacheReadTokens    int
	CacheWriteTokens   int
	CacheWrite1hTokens int
	Inconsistent       bool
	Contradiction      string
	Model              string
	DurationMs         int
	FirstByteMs        int
	UpstreamStatus     int
	ResponseHeader     http.Header
	ErrorBody          string
	ResponseID         string
	BodyHead           []byte
	Credential         *credentialsource.Credential
	EarlyCommitted     bool
}

func (u *PassthroughUsage) TotalTokens() int {
	if u == nil {
		return 0
	}
	return u.PromptTokens + u.CompletionTokens + u.CacheReadTokens + u.CacheWriteTokens
}

func (u *PassthroughUsage) LimitTokens() int {
	if u == nil {
		return 0
	}
	if !u.Inconsistent {
		return u.TotalTokens()
	}
	return clampNonNegative(u.PromptTokens) + clampNonNegative(u.CompletionTokens) +
		clampNonNegative(u.CacheWriteTokens)
}

func clampNonNegative(n int) int {
	if n < 0 {
		return 0
	}
	return n
}

var hopByHopHeaders = []string{
	"Connection",
	"Keep-Alive",
	"Proxy-Authenticate",
	"Proxy-Authorization",
	"Te",
	"Trailer",
	"Transfer-Encoding",
	"Upgrade",
}

var callerAuthHeaders = []string{
	"Authorization",
	"X-Api-Key",
	"Cookie",
	"X-Auth-Method",
}

var callerIdentityHeaders = []string{
	"X-Principal-Id",
	"X-User-ID",
	"X-User-Subject",
	"X-User-Username",
	"X-User-Email",
	"X-Scopes",
	"X-Tokevo-Authz-Organization-ID",
}

var networkHeaders = []string{
	"Forwarded",
	"Via",
	"Cdn-Loop",
	"Client-Ip",
	"X-Client-Ip",
	"X-Cluster-Client-Ip",
	"X-Real-Ip",
	"X-Remote-Addr",
	"X-Remote-Ip",
	"X-Original-Forwarded-For",
	"X-Envoy-External-Address",
	"True-Client-Ip",
	"Fastly-Client-Ip",
	"Fly-Client-Ip",
	"X-Appengine-User-Ip",
	"X-Azure-Clientip",
}

var networkHeaderPrefixes = []string{"X-Forwarded-", "Cf-"}

var browserHeaders = []string{"Origin", "Referer"}

var browserHeaderPrefixes = []string{"Sec-Fetch-", "Sec-Ch-"}

var tokevoClientHeaders = []string{
	"X-Tokevo-Launch-Id",
	"X-Tokevo-Run-Id",
	"X-Tokevo-Workload-Class",
	"X-Client-Name",
	"X-Tokevo-Tag",
	"Tokevo-Tag",
	"X-Tokevo-Capture",
	"X-Tokevo-Fallback-Models",
}

const internalHeaderPrefix = "X-Tokevo-Authz-"

type PassthroughRequest struct {
	CapacityLease      *trafficlimit.Lease
	CapacityTokens     int64
	Provider           *domainmodel.Provider
	Path               string
	Body               []byte
	Header             http.Header
	Credential         *credentialsource.Credential
	Method             string
	ResponseHeader     http.Header
	RetryCredential    func(status int, header http.Header, errorBody string) (*credentialsource.Credential, bool)
	CaptureBody        int
	Model              string
	AbandonOnRejection func(status int) bool
	SessionKey         sessionrouting.Key
	Stream             bool
	OnUsage            func(PassthroughUsage)
	Output             ResponseFilter
}

type ResponseFilter interface {
	Body(status int, body []byte) (int, []byte)
	Stream(dst io.Writer) io.WriteCloser
	Unfilterable() (status int, body []byte, refuse bool)
}

type readCloser struct {
	io.Reader
	io.Closer
}

const maxFilteredBody = 32 << 20

type AbandonedError struct {
	Status    int
	Header    http.Header
	ErrorBody string
}

func (e *AbandonedError) Error() string {
	return fmt.Sprintf("passthrough abandoned after upstream %d", e.Status)
}

func isAbandonable(status int) bool {
	return isCredentialRejection(status) || status == http.StatusNotFound || status >= http.StatusInternalServerError
}

const rejectionBodyCap = 4096

const maxCredentialRotations = 2

func isCredentialRejection(status int) bool {
	return status == http.StatusUnauthorized || status == http.StatusForbidden || status == http.StatusTooManyRequests
}

type sessionPicker interface {
	Pick(providerID string, endpoints domainmodel.EndpointList, key sessionrouting.Key) (string, func(), error)
}

func (ip *InferenceProvider) pickEndpoint(providerID string, endpoints domainmodel.EndpointList, key sessionrouting.Key) (string, func(), error) {
	if p, ok := ip.router.(sessionPicker); ok {
		return p.Pick(providerID, endpoints, key)
	}
	url, err := ip.router.NextEndpoint(providerID, endpoints)
	return url, func() {}, err
}

func (ip *InferenceProvider) ForwardPassthrough(
	ctx context.Context,
	w http.ResponseWriter,
	req PassthroughRequest,
) (int, *PassthroughUsage, error) {
	if req.Provider == nil {
		return 0, nil, platformerrors.NewError(ctx, platformerrors.LayerInfrastructure, platformerrors.ErrorTypeValidation,
			"passthrough requires a provider", nil, "0c7d2f61-8f4a-4b1e-9a35-4a1d6f0b2c73")
	}

	drainCtx, stopDrain := trafficlimit.DetachedContext(ctx, ip.exchangeCeiling())
	defer stopDrain()
	upstreamCtx, cancelUpstream := context.WithTimeout(drainCtx, ip.exchangeCeiling())
	defer cancelUpstream()
	endpoints := req.Provider.GetEndpoints()
	selectedURL, releaseEndpoint, err := ip.pickEndpoint(req.Provider.PublicID, endpoints, req.SessionKey)
	defer releaseEndpoint()
	if err != nil || selectedURL == "" {
		selectedURL = req.Provider.BaseURL
		if selectedURL == "" {
			return 0, nil, platformerrors.NewError(ctx, platformerrors.LayerInfrastructure, platformerrors.ErrorTypeValidation,
				"provider has no endpoints configured", err, "1d8e3a72-9b5c-4c2f-8b46-5b2e7a1c3d84")
		}
	}

	base := strings.TrimRight(selectedURL, "/")
	path := "/" + strings.TrimLeft(req.Path, "/")
	if (base == "https://api.deepseek.com/v1" || base == "https://api.deepseek.com") &&
		(path == "/messages" || path == "/messages/count_tokens") {
		base = "https://api.deepseek.com/anthropic/v1"
	}
	target := base + path

	cred := req.Credential
	if cred == nil {
		apiKey, err := ip.providerAPIKeyClient.ResolveAPIKey(ctx, req.Provider.EncryptedAPIKey, req.Provider.PublicID)
		if err != nil {
			return 0, nil, platformerrors.AsError(ctx, platformerrors.LayerInfrastructure, err, "failed to resolve provider API key")
		}
		cred = credentialsource.ProviderKeyWithHeaders(apiKey, req.Provider.UpstreamHeaders)
	}

	method := req.Method
	if method == "" {
		method = http.MethodPost
	}

	client := ip.upstream
	idleTimeout := ip.idleTimeoutNow()
	endpoint := inferencemetrics.EndpointFamily(req.Path)
	var (
		headersAt   time.Time
		attempt     int
		attemptSpan trace.Span
	)
	dispatchStart := time.Now()
	var firstByteAt time.Time
	dataWriter := newFlushWriter(w, func() { firstByteAt = time.Now() })
	var commit *earlyCommit
	if req.Stream {
		keepAliveEvery := ip.keepAliveNow()
		if after := ip.earlyCommitNow(); after > 0 && keepAliveEvery > 0 {
			if d := streamDialectOf(req.Path); d != "" {
				commit = &earlyCommit{w: w, after: after, start: dispatchStart, dialect: d,
					interval: keepAliveEvery, header: req.ResponseHeader, data: dataWriter, model: req.Model}
				defer commit.stop()
			}
		}
	}
	var idle *idleWatch
	failed := func(err error, message string) (int, *PassthroughUsage, error) {
		if commit.committed() {
			inferencemetrics.ObserveStreamEnd(streamEndReason(ctx.Err() != nil, true, idle.Fired(), upstreamCtx.Err()))
			commit.fail(http.StatusBadGateway, nil, message)
			return 0, nil, &CommittedStreamError{Cause: err}
		}
		return 0, nil, err
	}
	var (
		resp      *http.Response
		replay    []byte
		rotations int
	)
	defer func() {
		status := 0
		if resp != nil {
			status = resp.StatusCode
		}
		endAttemptSpan(attemptSpan, status)
	}()
	lease := req.CapacityLease
	defer func() { lease.Release() }()
	for {
		if ip.capacity != nil && lease == nil {
			var capacityErr error
			cred, lease, capacityErr = ip.ReservePassthrough(upstreamCtx, req.Provider, cred, req.CapacityTokens, req.Model)
			if capacityErr != nil {
				return failed(capacityErr, "the provider has no capacity for this request right now")
			}
		}
		attemptCtx, stopAttempt := lease.KeepAlive(upstreamCtx)
		defer stopAttempt()
		attempt++
		attemptCtx, attemptSpan = startAttemptSpan(attemptCtx, attempt, endpoint, req.Stream, string(req.Provider.Kind))
		upstreamReq, err := http.NewRequestWithContext(httptrace.WithClientTrace(attemptCtx, upstreamConnTrace), method, target, bytes.NewReader(req.Body))
		if err != nil {
			return failed(platformerrors.AsError(ctx, platformerrors.LayerInfrastructure, err, "failed to build passthrough request"),
				"the request could not be sent to the provider")
		}
		copyForwardableHeaders(req.Header, upstreamReq.Header)
		applyProviderAuth(upstreamReq.Header, req.Provider, cred)
		upstreamReq.ContentLength = int64(len(req.Body))

		if idle == nil && idleTimeout > 0 {
			idle = newIdleWatch(idleTimeout, cancelUpstream)
			defer idle.Stop()
		} else {
			idle.Touch()
		}
		resp, err = commit.do(client, upstreamReq)
		if err != nil {
			endAttemptSpan(attemptSpan, 0)
			attemptSpan = nil
			message := "the provider did not answer"
			if idle.Fired() {
				err = errStreamIdle
				message = "the provider sent nothing for " + idleTimeout.String()
			}
			return failed(platformerrors.AsError(ctx, platformerrors.LayerInfrastructure, err, "passthrough request failed"), message)
		}
		idle.Touch()
		headersAt = time.Now()
		if ip.capacity != nil && resp.StatusCode == http.StatusTooManyRequests {
			buckets := ip.cooldownBuckets(req.Provider, cred, req.Model)
			park := retryDelay(resp.Header, ip.cooldownMaxNow())
			if cooldownErr := ip.capacity.Cooldown(upstreamCtx, buckets, park); cooldownErr != nil {
				log.Error().Err(cooldownErr).Msg("could not persist upstream capacity cooldown")
			} else {
				inferencemetrics.ObserveCooldownPark(string(req.Provider.Kind), trafficlimit.ClampCooldown(park))
			}
		}
		abandon := func() bool {
			return req.AbandonOnRejection != nil && !commit.committed() && isAbandonable(resp.StatusCode) && req.AbandonOnRejection(resp.StatusCode)
		}
		if req.RetryCredential == nil || !isCredentialRejection(resp.StatusCode) || rotations >= maxCredentialRotations {
			if abandon() {
				head, _ := io.ReadAll(io.LimitReader(resp.Body, rejectionBodyCap))
				header := resp.Header.Clone()
				_ = resp.Body.Close()
				return 0, nil, &AbandonedError{Status: resp.StatusCode, Header: header, ErrorBody: string(head)}
			}
			break
		}
		head, _ := io.ReadAll(io.LimitReader(resp.Body, rejectionBodyCap))
		next, ok := req.RetryCredential(resp.StatusCode, resp.Header, string(head))
		if !ok {
			if abandon() {
				header := resp.Header.Clone()
				_ = resp.Body.Close()
				return 0, nil, &AbandonedError{Status: resp.StatusCode, Header: header, ErrorBody: string(head)}
			}
			replay = head
			break
		}
		stopAttempt()
		lease.Release()
		lease = nil
		if next == nil {
			apiKey, kerr := ip.providerAPIKeyClient.ResolveAPIKey(ctx, req.Provider.EncryptedAPIKey, req.Provider.PublicID)
			if kerr != nil {
				replay = head
				break
			}
			next = credentialsource.ProviderKeyWithHeaders(apiKey, req.Provider.UpstreamHeaders)
		}
		if ip.capacity != nil {
			var capacityErr error
			next, lease, capacityErr = ip.ReservePassthrough(upstreamCtx, req.Provider, next, req.CapacityTokens, req.Model)
			if capacityErr != nil {
				replay = head
				break
			}
		}
		_ = resp.Body.Close()
		endAttemptSpan(attemptSpan, resp.StatusCode)
		attemptSpan = nil
		rotations++
		cred = next
	}
	defer resp.Body.Close()
	inferencemetrics.ObserveUpstreamHeaders(endpoint, req.Stream, headersAt.Sub(dispatchStart))

	var filteredBody []byte
	clientStatus := resp.StatusCode
	streamFiltered := false
	outputFiltered := false
	unfilterable := func(reason string, size int) {
		status, refusal, refuse := req.Output.Unfilterable()
		log.Warn().Int("bytes", size).Str("provider", req.Provider.DisplayName).Bool("refused", refuse).
			Msg("[passthrough] " + reason + " for output guardrails")
		if refuse && !commit.committed() {
			clientStatus, filteredBody = status, refusal
			inferencemetrics.ObserveReject(inferencemetrics.StageGuard, "guardrail_unavailable")
		}
	}
	if req.Output != nil && len(replay) == 0 && resp.StatusCode >= 200 && resp.StatusCode <= 299 {
		filterable := true
		if enc := resp.Header.Get("Content-Encoding"); !plainEncoding(enc) {
			decoded, closeDecoder, decodeErr := decodeResponseWithLimit(resp.Body, enc, 1<<62)
			if decodeErr != nil {
				filterable = false
				unfilterable("answer in an encoding core cannot decode ("+enc+")", 0)
			} else {
				defer closeDecoder()
				resp.Body = readCloser{Reader: decoded, Closer: resp.Body}
				resp.Header.Del("Content-Encoding")
				resp.Header.Del("Content-Length")
			}
		}
		switch {
		case !filterable:
		case isEventStream(resp.StatusCode, resp.Header):
			streamFiltered, outputFiltered = true, true
		case !commit.committed():
			held, readErr := io.ReadAll(io.LimitReader(resp.Body, maxFilteredBody+1))
			replay = held
			if readErr == nil && len(held) <= maxFilteredBody {
				clientStatus, filteredBody = req.Output.Body(resp.StatusCode, held)
				outputFiltered = true
			} else {
				unfilterable("answer too large or unreadable", len(held))
			}
		default:
			outputFiltered = true
		}
	}
	if !commit.committed() {
		if len(resp.Header.Values("Request-Id")) > 0 {
			w.Header().Del("Request-Id")
		}
		copyResponseHeaders(resp.Header, w.Header(), cred.IsPool())
		if resp.StatusCode >= http.StatusInternalServerError {
			capRelayedRetryAfter(w.Header(), time.Now())
		}
		for name, values := range req.ResponseHeader {
			w.Header().Del(name)
			for _, v := range values {
				w.Header().Add(name, v)
			}
		}
		if isEventStream(resp.StatusCode, resp.Header) {
			w.Header().Set("X-Accel-Buffering", "no")
		}
		if filteredBody != nil {
			w.Header().Set("Content-Length", strconv.Itoa(len(filteredBody)))
			if clientStatus != resp.StatusCode {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Del("Content-Encoding")
			} else if typed, ok := req.Output.(interface{ ContentType() string }); ok && typed.ContentType() != "" {
				w.Header().Set("Content-Type", typed.ContentType())
				w.Header().Del("Content-Encoding")
			}
		}
		if streamFiltered {
			w.Header().Del("Content-Length")
		}
		w.WriteHeader(clientStatus)
		if filteredBody != nil {
			_, _ = dataWriter.Write(filteredBody)
		}
	}
	relayCommitted := commit.committed() &&
		resp.StatusCode >= 200 && resp.StatusCode <= 299 && isEventStream(resp.StatusCode, resp.Header)

	scanner := newUsageScanner(resp.Header.Get("Content-Type"))
	scanner.captureError = resp.StatusCode >= http.StatusBadRequest
	scanner.headCap = req.CaptureBody
	var observer io.Writer = scanner
	var content *firstContentDetector
	if scanner.sse && resp.StatusCode >= 200 && resp.StatusCode <= 299 {
		content = newFirstContentDetector(endpoint)
		observer = &timedObserver{scanner: scanner, detector: content}
	}
	upstreamBody := idle.Reader(resp.Body)
	body := upstreamBody
	if len(replay) > 0 {
		body = io.MultiReader(bytes.NewReader(replay), upstreamBody)
	}
	encoding := resp.Header.Get("Content-Encoding")
	if commit.committed() && !plainEncoding(encoding) {
		decoded, closeDecoder, decodeErr := decodeResponseWithLimit(body, encoding, 1<<62)
		if decodeErr != nil {
			cancelUpstream()
			log.Warn().Err(decodeErr).Str("provider", req.Provider.DisplayName).Str("content_encoding", encoding).
				Msg("[passthrough] started stream got an encoding it cannot decode; ended it, not charged")
			failStatus, message := http.StatusBadGateway, "the provider's response encoding is not supported"
			if resp.StatusCode >= http.StatusBadRequest {
				failStatus, message = resp.StatusCode, fmt.Sprintf("the provider answered HTTP %d", resp.StatusCode)
			}
			inferencemetrics.ObserveStreamEnd(streamEndReason(ctx.Err() != nil, true, idle.Fired(), upstreamCtx.Err()))
			commit.fail(failStatus, nil, message)
			usage := &PassthroughUsage{
				ErrorClass:     "upstream_error",
				DurationMs:     int(time.Since(dispatchStart).Milliseconds()),
				UpstreamStatus: resp.StatusCode,
				ResponseHeader: resp.Header.Clone(),
				EarlyCommitted: true,
			}
			if cred != nil && cred.IsPool() {
				usage.Credential = cred
			}
			return resp.StatusCode, usage, nil
		}
		defer closeDecoder()
		body = decoded
		encoding = ""
	}
	clientWriter := dataWriter
	var keepAlive *sseKeepAlive
	var heldBody *cappedBuffer
	var outputStream io.WriteCloser
	switch {
	case filteredBody != nil:
		clientWriter = io.Discard
	case relayCommitted:
		keepAlive = commit.keepAlive
		clientWriter = keepAlive
		if streamFiltered {
			outputStream = req.Output.Stream(keepAlive)
			clientWriter = outputStream
		}
	case commit.committed():
		limit := rejectionBodyCap
		if resp.StatusCode < http.StatusBadRequest {
			limit = maxSynthesizedBody
		}
		heldBody = &cappedBuffer{limit: limit}
		clientWriter = heldBody
	default:
		if streamFiltered {
			outputStream = req.Output.Stream(clientWriter)
			clientWriter = outputStream
		}
		if d := ip.keepAliveNow(); d > 0 && isPlainEventStream(resp.StatusCode, resp.Header) {
			keepAlive = newSSEKeepAlive(w, clientWriter, d)
			clientWriter = keepAlive
		}
	}
	if content != nil && plainEncoding(encoding) {
		scanner.progress = newUsageProgress(req.OnUsage)
	}
	delivery := &meteredDelivery{writer: idle.Writer(clientWriter)}
	written, copyErr, observationErr := copyMeteredResponse(delivery, body, observer, encoding)
	if keepAlive != nil {
		keepAlive.Stop()
	}
	if outputStream != nil {
		if err := outputStream.Close(); err != nil && copyErr == nil {
			copyErr = err
		}
	}
	undelivered := false
	switch {
	case heldBody == nil:
	case resp.StatusCode >= http.StatusBadRequest:
		head := []byte(scanner.ErrorBody())
		if len(head) == 0 {
			head = heldBody.Bytes()
		}
		commit.fail(resp.StatusCode, head, fmt.Sprintf("the provider answered HTTP %d", resp.StatusCode))
	default:
		whole := heldBody.Bytes()
		if outputFiltered && !heldBody.Truncated() {
			status, filtered := req.Output.Body(resp.StatusCode, whole)
			if status < 200 || status > 299 {
				commit.fail(status, filtered, "the answer was blocked by a guardrail")
				break
			}
			whole = filtered
		}
		if events, ok := synthesizeStream(commit.dialect, whole); ok && !heldBody.Truncated() {
			commit.deliver(events)
			break
		}
		undelivered = true
		log.Warn().Str("provider", req.Provider.DisplayName).Str("content_type", resp.Header.Get("Content-Type")).
			Msg("[passthrough] provider answered a started stream with a body it could not be streamed as; sent an error event, not charged")
		commit.fail(http.StatusBadGateway, nil, errEarlyCommitNotStreamed.Error())
	}
	if copyErr != nil {
		log.Warn().Err(copyErr).
			Str("provider", req.Provider.DisplayName).
			Int64("bytes_written", written).
			Bool("idle_timeout", idle.Fired()).
			Msg("[passthrough] response copy interrupted")
	}

	usage := scanner.Usage()
	if observationErr != nil {
		log.Warn().Err(observationErr).Str("provider", req.Provider.DisplayName).
			Msg("[passthrough] response usage decoding failed")
		usage = nil
	}
	if usage == nil || undelivered {
		usage = &PassthroughUsage{}
	}
	if delivery.err != nil || ctx.Err() != nil {
		usage.ErrorClass = "client_cancelled"
	} else if copyErr != nil || undelivered {
		usage.ErrorClass = "upstream_error"
	}
	if commit.committed() || isEventStream(resp.StatusCode, resp.Header) {
		inferencemetrics.ObserveStreamEnd(streamEndReason(
			usage.ErrorClass == "client_cancelled",
			usage.ErrorClass == "upstream_error" || observationErr != nil || resp.StatusCode >= http.StatusBadRequest,
			idle.Fired(), upstreamCtx.Err(),
		))
	}
	usage.DurationMs = int(time.Since(dispatchStart).Milliseconds())
	if !firstByteAt.IsZero() {
		usage.FirstByteMs = int(firstByteAt.Sub(dispatchStart).Milliseconds())
		inferencemetrics.ObserveUpstreamFirstByte(endpoint, req.Stream, firstByteAt.Sub(headersAt))
	}
	if at, ok := content.Found(); ok {
		inferencemetrics.ObserveUpstreamFirstContent(endpoint, req.Stream, at.Sub(dispatchStart))
	}

	usage.UpstreamStatus = resp.StatusCode
	usage.ResponseHeader = resp.Header.Clone()
	usage.EarlyCommitted = commit.committed()
	usage.ErrorBody = scanner.ErrorBody()
	usage.BodyHead = scanner.Head()
	if cred != nil && (cred.IsPool() || cred.IsOrgKey()) {
		usage.Credential = cred
	}
	return resp.StatusCode, usage, nil
}

func copyForwardableHeaders(src, dst http.Header) {
	skip := make(map[string]struct{}, len(hopByHopHeaders)+len(callerAuthHeaders)+len(callerIdentityHeaders)+len(networkHeaders)+len(browserHeaders)+len(tokevoClientHeaders))
	for _, list := range [][]string{hopByHopHeaders, callerAuthHeaders, callerIdentityHeaders, networkHeaders, browserHeaders, tokevoClientHeaders} {
		for _, h := range list {
			skip[http.CanonicalHeaderKey(h)] = struct{}{}
		}
	}
	for name, values := range src {
		canonical := http.CanonicalHeaderKey(name)
		if _, blocked := skip[canonical]; blocked {
			continue
		}
		if strings.HasPrefix(canonical, internalHeaderPrefix) ||
			hasAnyPrefix(canonical, networkHeaderPrefixes) || hasAnyPrefix(canonical, browserHeaderPrefixes) {
			continue
		}
		if http.CanonicalHeaderKey(name) == "Content-Length" {
			continue
		}
		for _, v := range values {
			dst.Add(name, v)
		}
	}
}

func hasAnyPrefix(name string, prefixes []string) bool {
	return slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(name, p) })
}

func copyResponseHeaders(src, dst http.Header, pooled bool) {
	skip := make(map[string]struct{}, len(hopByHopHeaders))
	for _, h := range hopByHopHeaders {
		skip[http.CanonicalHeaderKey(h)] = struct{}{}
	}
	for name, values := range src {
		if _, blocked := skip[http.CanonicalHeaderKey(name)]; blocked {
			continue
		}
		if pooled && isPooledAccountHeader(name) {
			continue
		}
		for _, v := range values {
			dst.Add(name, v)
		}
	}
}

const maxRelayedRetryAfter = 60 * time.Second

func capRelayedRetryAfter(h http.Header, now time.Time) {
	raw := strings.TrimSpace(h.Get("Retry-After"))
	if raw == "" {
		return
	}
	limit := int64(maxRelayedRetryAfter / time.Second)
	if seconds, err := strconv.ParseInt(raw, 10, 64); err == nil {
		if seconds > limit {
			h.Set("Retry-After", strconv.FormatInt(limit, 10))
		}
		return
	}
	if at, err := http.ParseTime(raw); err == nil && at.Sub(now) > maxRelayedRetryAfter {
		h.Set("Retry-After", strconv.FormatInt(limit, 10))
	}
}

func isPooledAccountHeader(name string) bool {
	n := strings.ToLower(name)
	return strings.HasPrefix(n, "anthropic-ratelimit-") ||
		n == "anthropic-organization-id" ||
		n == "anthropic-workspace-id"
}

func applyProviderAuth(h http.Header, provider *domainmodel.Provider, cred *credentialsource.Credential) {
	if cred == nil {
		return
	}
	credentialsource.ApplyUpstreamHeaders(h, cred.Headers)
	apiKey := strings.TrimSpace(cred.Secret)
	if apiKey == "" || strings.EqualFold(apiKey, "none") {
		return
	}
	if cred.Scheme == credentialsource.SchemeBearer {
		h.Set("Authorization", fmt.Sprintf("Bearer %s", apiKey))
		if provider.Kind == domainmodel.ProviderAnthropic && h.Get("Anthropic-Version") == "" {
			h.Set("Anthropic-Version", "2023-06-01")
		}
		return
	}
	switch provider.Kind {
	case domainmodel.ProviderAzureOpenAI:
		h.Set("api-key", apiKey)
	case domainmodel.ProviderAnthropic:
		h.Set("X-API-Key", apiKey)
		if h.Get("Anthropic-Version") == "" {
			h.Set("Anthropic-Version", "2023-06-01")
		}
	default:
		h.Set("Authorization", fmt.Sprintf("Bearer %s", apiKey))
	}
}

type flushWriter struct {
	w       io.Writer
	flusher http.Flusher
	onFirst func()
}

func newFlushWriter(w http.ResponseWriter, onFirst func()) io.Writer {
	fw := &flushWriter{w: w, onFirst: onFirst}
	if f, ok := w.(http.Flusher); ok {
		fw.flusher = f
	}
	return fw
}

func (f *flushWriter) Write(p []byte) (int, error) {
	if f.onFirst != nil {
		f.onFirst()
		f.onFirst = nil
	}
	n, err := f.w.Write(p)
	if f.flusher != nil {
		f.flusher.Flush()
	}
	return n, err
}

type meteredDelivery struct {
	writer io.Writer
	err    error
}

func (w *meteredDelivery) Write(p []byte) (int, error) {
	if w.err == nil {
		n, err := w.writer.Write(p)
		if err != nil {
			w.err = err
		} else if n != len(p) {
			w.err = io.ErrShortWrite
		}
	}
	return len(p), nil
}
