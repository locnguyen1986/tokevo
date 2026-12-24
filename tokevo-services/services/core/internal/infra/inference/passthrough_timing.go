package inference

import (
	"bytes"
	"context"
	"io"
	"strconv"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"tokevo/core/internal/domain/routing/inferencemetrics"
)

var upstreamTracer = otel.Tracer("tokevo-core/inference")

var attemptSpanKind = trace.WithSpanKind(trace.SpanKindClient)

func startAttemptSpan(ctx context.Context, attempt int, endpoint inferencemetrics.Endpoint, stream bool, providerKind string) (context.Context, trace.Span) {
	ctx, span := upstreamTracer.Start(ctx, "inference.upstream_attempt", attemptSpanKind)
	if span.IsRecording() {
		span.SetAttributes(
			attribute.Int("tokevo.inference.attempt", attempt),
			attribute.String("tokevo.inference.endpoint", endpoint.String()),
			attribute.Bool("tokevo.inference.stream", stream),
			attribute.String("tokevo.inference.provider_kind", inferencemetrics.ProviderKindLabel(providerKind)),
		)
	}
	return ctx, span
}

func endAttemptSpan(span trace.Span, status int) {
	if span == nil {
		return
	}
	if span.IsRecording() {
		span.SetAttributes(attribute.String("tokevo.inference.status_class", statusClassOf(status)))
		if status == 0 {
			span.SetStatus(codes.Error, "no response from the provider")
		} else if status >= 500 {
			span.SetStatus(codes.Error, "provider answered "+strconv.Itoa(status/100)+"xx")
		}
	}
	span.End()
}

func statusClassOf(status int) string {
	switch {
	case status <= 0:
		return "none"
	case status < 200:
		return "1xx"
	case status < 300:
		return "2xx"
	case status < 400:
		return "3xx"
	case status < 500:
		return "4xx"
	case status < 600:
		return "5xx"
	}
	return inferencemetrics.Other
}

const firstContentScanCap = 1024

type firstContentDetector struct {
	generic    bool
	found      bool
	at         time.Time
	buf        [firstContentScanCap]byte
	n          int
	classified bool
}

func newFirstContentDetector(endpoint inferencemetrics.Endpoint) *firstContentDetector {
	switch endpoint {
	case inferencemetrics.EndpointChat, inferencemetrics.EndpointMessages, inferencemetrics.EndpointResponses:
		return &firstContentDetector{}
	default:
	}
	return &firstContentDetector{generic: true}
}

func (d *firstContentDetector) Found() (time.Time, bool) {
	if d == nil || !d.found {
		return time.Time{}, false
	}
	return d.at, true
}

func (d *firstContentDetector) Write(p []byte) (int, error) {
	n := len(p)
	for len(p) > 0 && !d.found {
		nl := bytes.IndexByte(p, '\n')
		chunk := p
		if nl >= 0 {
			chunk = p[:nl]
		}
		if !d.classified {
			copied := copy(d.buf[d.n:], chunk)
			d.n += copied
			if d.n == len(d.buf) && (nl < 0 || copied < len(chunk)) {
				d.classified = true
				d.classify()
			}
		}
		if nl < 0 {
			break
		}
		if !d.classified {
			d.classify()
		}
		d.n, d.classified = 0, false
		p = p[nl+1:]
	}
	return n, nil
}

func (d *firstContentDetector) classify() {
	if d.found {
		return
	}
	line := bytes.TrimRight(d.buf[:d.n], "\r")
	if !bytes.HasPrefix(line, sseDataPrefix) {
		return
	}
	payload := bytes.TrimSpace(line[len(sseDataPrefix):])
	if len(payload) == 0 || bytes.Equal(payload, sseDone) {
		return
	}
	if d.generic || sseEventCarriesContent(payload) {
		d.found, d.at = true, time.Now()
	}
}

var (
	sseDataPrefix = []byte("data:")
	sseDone       = []byte("[DONE]")
)

func sseEventCarriesContent(payload []byte) bool {
	if t, ok := jsonStringValue(payload, `"type"`); ok {
		if bytes.Equal(t, []byte("content_block_delta")) {
			return true
		}
		if bytes.HasPrefix(t, []byte("response.")) && bytes.HasSuffix(t, []byte(".delta")) {
			return true
		}
	}
	i := bytes.Index(payload, []byte(`"delta"`))
	if i < 0 {
		return false
	}
	delta := payload[i:]
	for _, key := range chatContentKeys {
		if v, ok := jsonStringValue(delta, key); ok && len(v) > 0 {
			return true
		}
	}
	if j := bytes.Index(delta, []byte(`"tool_calls"`)); j >= 0 {
		rest := skipJSONSpace(delta[j+len(`"tool_calls"`):])
		if len(rest) > 0 && rest[0] == ':' {
			rest = skipJSONSpace(rest[1:])
			if len(rest) > 0 && rest[0] == '[' {
				if inner := skipJSONSpace(rest[1:]); len(inner) > 0 && inner[0] != ']' {
					return true
				}
			}
		}
	}
	return false
}

var chatContentKeys = []string{`"content"`, `"reasoning_content"`, `"reasoning"`, `"refusal"`}

func jsonStringValue(b []byte, key string) ([]byte, bool) {
	for {
		i := bytes.Index(b, []byte(key))
		if i < 0 {
			return nil, false
		}
		b = b[i+len(key):]
		rest := skipJSONSpace(b)
		if len(rest) == 0 || rest[0] != ':' {
			continue
		}
		rest = skipJSONSpace(rest[1:])
		if len(rest) == 0 || rest[0] != '"' {
			continue
		}
		rest = rest[1:]
		for j := 0; j < len(rest); j++ {
			switch rest[j] {
			case '\\':
				j++
			case '"':
				return rest[:j], true
			}
		}
		return rest, true
	}
}

func skipJSONSpace(b []byte) []byte {
	for len(b) > 0 && (b[0] == ' ' || b[0] == '\t' || b[0] == '\r' || b[0] == '\n') {
		b = b[1:]
	}
	return b
}

type timedObserver struct {
	scanner  io.Writer
	detector *firstContentDetector
}

func (o *timedObserver) Write(p []byte) (int, error) {
	n, err := o.scanner.Write(p)
	if !o.detector.found {
		_, _ = o.detector.Write(p)
	}
	return n, err
}
