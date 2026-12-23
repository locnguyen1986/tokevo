package clienttelemetry

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"tokevo/core/internal/domain/insights/clientidentity"

	logs "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	metrics "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	traces "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	common "go.opentelemetry.io/proto/otlp/common/v1"
	metricpb "go.opentelemetry.io/proto/otlp/metrics/v1"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

var labelShape = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:/@+\[\]-]*$`)

func label(s string, limit int) string {
	if len(s) > limit || !labelShape.MatchString(s) {
		return ""
	}
	return s
}
func attribute(attrs []*common.KeyValue, key string) string {
	for _, a := range attrs {
		if a.GetKey() == key {
			return a.GetValue().GetStringValue()
		}
	}
	return ""
}

func intAttribute(attrs []*common.KeyValue, key string) (int64, bool) {
	for _, a := range attrs {
		if a.GetKey() != key {
			continue
		}
		switch v := a.GetValue().GetValue().(type) {
		case *common.AnyValue_IntValue:
			return v.IntValue, true
		case *common.AnyValue_DoubleValue:
			if math.IsNaN(v.DoubleValue) || math.IsInf(v.DoubleValue, 0) || v.DoubleValue > math.MaxInt64 {
				return 0, false
			}
			return int64(v.DoubleValue), true
		case *common.AnyValue_StringValue:
			n, err := strconv.ParseInt(strings.TrimSpace(v.StringValue), 10, 64)
			return n, err == nil
		}
		return 0, false
	}
	return 0, false
}
func operation(attrs []*common.KeyValue) string {
	op := attribute(attrs, "gen_ai.operation.name")
	switch op {
	case "chat", "generate_content", "text_completion", "execute_tool", "invoke_agent", "invoke_workflow", "embeddings", "plan":
		return op
	default:
		return "unknown"
	}
}
func client(declared string, attrs []*common.KeyValue) string {
	if c := clientidentity.Normalize(declared); c != "unknown" {
		return c
	}
	return clientidentity.Normalize(attribute(attrs, "service.name"))
}
func timestamp(n uint64, now time.Time) (time.Time, bool) {
	if n == 0 || n > math.MaxInt64 {
		return time.Time{}, false
	}
	t := time.Unix(0, int64(n)).UTC()
	return t, !t.Before(now.AddDate(0, 0, -92)) && !t.After(now.Add(5*time.Minute))
}
func fingerprint(resource []*common.KeyValue, record proto.Message) string {
	raw, _ := proto.MarshalOptions{Deterministic: true}.Marshal(record)
	h := sha256.New()
	h.Write(raw)
	for _, a := range resource {
		b, _ := proto.MarshalOptions{Deterministic: true}.Marshal(a)
		h.Write(b)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func eventName(name string) string {
	if generic.known(name) {
		return name
	}
	return "other"
}

var AllowedAttributes = map[string]struct {
	Name  string
	Limit int
}{
	"start_type":          {"start_type", 32},
	"terminal.type":       {"terminal_type", 64},
	"app.entrypoint":      {"entrypoint", 32},
	"app.version":         {"app_version", 64},
	"service.version":     {"app_version", 64},
	"vcs.repository.name": {"repository", 200},
	"type":                {"type", 32},
	"token_type":          {"type", 32},
	"gen_ai.token.type":   {"type", 32},
	"tool_name":           {"tool_name", 64},
	"gen_ai.tool.name":    {"tool_name", 64},
	"decision":            {"decision", 32},
	"tokevo.tags":         {"tags", 16 * 65},
}

const MaxSessionIDLength = 64

func tagsLabel(raw string, limit int) string {
	var out []string
	for _, part := range strings.FieldsFunc(raw, func(r rune) bool { return r == ';' || r == ',' }) {
		v := strings.ToLower(strings.TrimSpace(part))
		if v == "" || len(v) > 64 || !tagShape.MatchString(v) {
			continue
		}
		out = append(out, v)
		if len(out) == 16 {
			break
		}
	}
	joined := strings.Join(out, ",")
	if len(joined) > limit {
		return ""
	}
	return joined
}

var tagShape = regexp.MustCompile(`^[a-z0-9][a-z0-9._:/@-]{0,63}$`)

func allowlisted(sets ...[]*common.KeyValue) map[string]string {
	var out map[string]string
	for _, attrs := range sets {
		for _, a := range attrs {
			rule, ok := AllowedAttributes[a.GetKey()]
			if !ok {
				continue
			}
			if out != nil {
				if _, seen := out[rule.Name]; seen {
					continue
				}
			}
			v := label(a.GetValue().GetStringValue(), rule.Limit)
			if rule.Name == "tags" {
				v = tagsLabel(a.GetValue().GetStringValue(), rule.Limit)
			}
			if v == "" {
				continue
			}
			if out == nil {
				out = map[string]string{}
			}
			out[rule.Name] = v
		}
	}
	return out
}

func modelOf(attrs []*common.KeyValue) string {
	if m := label(attribute(attrs, "gen_ai.request.model"), 200); m != "" {
		return m
	}
	return label(attribute(attrs, "model"), 200)
}

func numberValue(p *metricpb.NumberDataPoint) *float64 {
	switch v := p.Value.(type) {
	case *metricpb.NumberDataPoint_AsInt:
		f := float64(v.AsInt)
		return &f
	case *metricpb.NumberDataPoint_AsDouble:
		if math.IsNaN(v.AsDouble) || math.IsInf(v.AsDouble, 0) {
			return nil
		}
		f := v.AsDouble
		return &f
	}
	return nil
}

func histogramSum(sum *float64) *float64 {
	if sum == nil || math.IsNaN(*sum) || math.IsInf(*sum, 0) {
		return nil
	}
	v := *sum
	return &v
}

func Parse(signal string, body []byte, binary bool, declared string, now time.Time) ([]Event, int64, error) {
	result, err := ParseExport(signal, body, binary, ExportContext{Client: declared}, now)
	if err != nil {
		return nil, 0, err
	}
	return result.Events, result.Rejected, nil
}

type sampler struct {
	seen map[Sample]int64
}

const maxSamplesPerExport = 64

func (s *sampler) note(client, signal, name string, kind Kind) {
	if name == "" {
		return
	}
	key := Sample{Client: client, Signal: signal, Name: name, Kind: kind}
	if _, ok := s.seen[key]; !ok && len(s.seen) >= maxSamplesPerExport {
		return
	}
	s.seen[key]++
}

func (s *sampler) list() []Sample {
	out := make([]Sample, 0, len(s.seen))
	for k, n := range s.seen {
		k.Count = n
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Client != b.Client {
			return a.Client < b.Client
		}
		if a.Signal != b.Signal {
			return a.Signal < b.Signal
		}
		return a.Name < b.Name
	})
	return out
}

func ParseExport(signal string, body []byte, binary bool, export ExportContext, now time.Time) (*ParseResult, error) {
	var request proto.Message
	switch signal {
	case "logs":
		request = &logs.ExportLogsServiceRequest{}
	case "metrics":
		request = &metrics.ExportMetricsServiceRequest{}
	case "traces":
		request = &traces.ExportTraceServiceRequest{}
	default:
		return nil, errors.New("unknown telemetry signal")
	}
	var err error
	if binary {
		err = proto.Unmarshal(body, request)
	} else {
		err = protojson.UnmarshalOptions{DiscardUnknown: true}.Unmarshal(body, request)
	}
	if err != nil {
		return nil, errors.New("invalid OTLP export")
	}
	if countRecords(request) > MaxRecords {
		return nil, errors.New("OTLP export exceeds 2000 records")
	}
	result := &ParseResult{Events: []Event{}}
	samples := &sampler{seen: map[Sample]int64{}}
	total := 0
	add := func(e Event, n uint64) {
		total++
		t, ok := timestamp(n, now)
		if !ok || len(e.Data) > 16384 || total > MaxRecords {
			result.Rejected++
			return
		}
		e.OccurredAt = t
		if e.Data == nil {
			e.Data = json.RawMessage(`{}`)
		}
		result.Events = append(result.Events, e)
	}
	decorate := func(e *Event, a *Adapter, name string, kind Kind, attrs, resource []*common.KeyValue) {
		e.Name = name
		e.Kind = kind
		e.LaunchID = launchIDOf(export.LaunchID, attrs, resource)
		e.SessionID = a.SessionID(attrs, resource, e.LaunchID)
		e.Attrs = allowlisted(attrs, resource)
		if r, ok := a.lookup(name); ok && r.TypeAttr != "" {
			if t := a.TypeOf(r, attrs); t != "" {
				if e.Attrs == nil {
					e.Attrs = map[string]string{}
				}
				e.Attrs["type"] = t
			}
		}
		e.PromptID = firstLabel(attrs, promptIDAttrs, MaxPromptIDLength)
		e.RequestRef = firstLabel(attrs, requestRefAttrs, MaxRequestRefLength)
	}
	switch r := request.(type) {
	case *logs.ExportLogsServiceRequest:
		for _, resource := range r.ResourceLogs {
			attrs := resource.GetResource().GetAttributes()
			c := client(export.Client, attrs)
			a := AdapterFor(c)
			for _, scope := range resource.ScopeLogs {
				for _, record := range scope.LogRecords {
					name, kind := a.Classify(record.GetEventName(), attribute(record.Attributes, "event.name"), record.GetBody().GetStringValue())
					samples.note(c, signal, name, kind)
					e := Event{ID: fingerprint(attrs, record), Signal: signal, Client: c, Operation: operation(record.Attributes), Model: modelOf(record.Attributes), Failed: record.GetSeverityNumber() >= 17}
					if r, ok := a.Rule(name); ok {
						if r.ErrorAttr != "" && attribute(record.Attributes, r.ErrorAttr) != "" {
							kind = KindAPIError
							e.Failed = true
						}
						e.Tokens = a.Tokens(r, record.Attributes)
					}
					decorate(&e, a, name, kind, record.Attributes, attrs)
					if kind == KindUserPrompt {
						e.PromptText = a.PromptText(record.Attributes)
					}
					n := record.TimeUnixNano
					if n == 0 {
						n = record.ObservedTimeUnixNano
					}
					add(e, n)
				}
			}
		}
	case *traces.ExportTraceServiceRequest:
		for _, resource := range r.ResourceSpans {
			attrs := resource.GetResource().GetAttributes()
			c := client(export.Client, attrs)
			a := AdapterFor(c)
			for _, scope := range resource.ScopeSpans {
				for _, span := range scope.Spans {
					op := operation(span.Attributes)
					kind := SpanKind(op)
					if a.IgnoreSpanOps {
						kind = KindSpan
					}
					e := Event{ID: fingerprint(attrs, span), Signal: signal, Client: c, Operation: op, Model: modelOf(span.Attributes), Failed: span.GetStatus().GetCode() == 2}
					decorate(&e, a, "span", kind, span.Attributes, attrs)
					samples.note(c, signal, "span:"+op, e.Kind)
					if span.StartTimeUnixNano > 0 && span.EndTimeUnixNano >= span.StartTimeUnixNano {
						ms := float64(span.EndTimeUnixNano-span.StartTimeUnixNano) / 1e6
						e.DurationMS = &ms
					}
					if len(span.TraceId) != 16 || len(span.SpanId) != 8 || bytes.Equal(span.TraceId, make([]byte, 16)) || bytes.Equal(span.SpanId, make([]byte, 8)) || span.StartTimeUnixNano == 0 || span.StartTimeUnixNano > span.EndTimeUnixNano {
						total++
						result.Rejected++
						continue
					}
					e.ID = hex.EncodeToString(span.TraceId) + hex.EncodeToString(span.SpanId)
					add(e, span.EndTimeUnixNano)
				}
			}
		}
	case *metrics.ExportMetricsServiceRequest:
		for _, resource := range r.ResourceMetrics {
			attrs := resource.GetResource().GetAttributes()
			c := client(export.Client, attrs)
			a := AdapterFor(c)
			for _, scope := range resource.ScopeMetrics {
				for _, metric := range scope.Metrics {
					name, kind := a.Classify(metric.Name)
					samples.note(c, signal, name, kind)
					put := func(point proto.Message, at uint64, pointAttrs []*common.KeyValue, shape string, temporality int32, monotonic bool, numeric *float64) {
						clean := proto.Clone(point)
						reflection := clean.ProtoReflect()
						for _, field := range []string{"attributes", "exemplars"} {
							if f := reflection.Descriptor().Fields().ByName(protoreflect.Name(field)); f != nil {
								reflection.Clear(f)
							}
						}
						pointJSON, _ := protojson.Marshal(clean)
						data, _ := json.Marshal(map[string]interface{}{"kind": shape, "temporality": temporality, "monotonic": monotonic, "point": json.RawMessage(pointJSON)})
						if r, ok := a.Rule(name); ok && r.Scale != 0 && numeric != nil {
							scaled := *numeric * r.Scale
							numeric = &scaled
						}
						e := Event{ID: fingerprint(attrs, point) + metric.Name, Signal: signal, Client: c, Operation: operation(pointAttrs), Model: modelOf(pointAttrs), Data: data, Numeric: numeric, Delta: temporality == int32(metricpb.AggregationTemporality_AGGREGATION_TEMPORALITY_DELTA)}
						decorate(&e, a, name, kind, pointAttrs, attrs)
						add(e, at)
					}
					switch m := metric.Data.(type) {
					case *metricpb.Metric_Gauge:
						for _, p := range m.Gauge.DataPoints {
							put(p, p.TimeUnixNano, p.Attributes, "gauge", 0, false, numberValue(p))
						}
					case *metricpb.Metric_Sum:
						for _, p := range m.Sum.DataPoints {
							put(p, p.TimeUnixNano, p.Attributes, "sum", int32(m.Sum.AggregationTemporality), m.Sum.IsMonotonic, numberValue(p))
						}
					case *metricpb.Metric_Histogram:
						for _, p := range m.Histogram.DataPoints {
							put(p, p.TimeUnixNano, p.Attributes, "histogram", int32(m.Histogram.AggregationTemporality), false, histogramSum(p.Sum))
						}
					case *metricpb.Metric_ExponentialHistogram:
						for _, p := range m.ExponentialHistogram.DataPoints {
							put(p, p.TimeUnixNano, p.Attributes, "exponential_histogram", int32(m.ExponentialHistogram.AggregationTemporality), false, histogramSum(p.Sum))
						}
					case *metricpb.Metric_Summary:
						for _, p := range m.Summary.DataPoints {
							put(p, p.TimeUnixNano, p.Attributes, "summary", 0, false, nil)
						}
					default:
						total++
						result.Rejected++
					}
				}
			}
		}
	}
	if total > MaxRecords {
		return nil, errors.New("OTLP export exceeds 2000 records")
	}
	result.Samples = samples.list()
	return result, nil
}

func countRecords(request proto.Message) int {
	count := 0
	switch r := request.(type) {
	case *logs.ExportLogsServiceRequest:
		for _, resource := range r.ResourceLogs {
			for _, scope := range resource.ScopeLogs {
				count += len(scope.LogRecords)
				if count > MaxRecords {
					return count
				}
			}
		}
	case *traces.ExportTraceServiceRequest:
		for _, resource := range r.ResourceSpans {
			for _, scope := range resource.ScopeSpans {
				count += len(scope.Spans)
				if count > MaxRecords {
					return count
				}
			}
		}
	case *metrics.ExportMetricsServiceRequest:
		for _, resource := range r.ResourceMetrics {
			for _, scope := range resource.ScopeMetrics {
				for _, metric := range scope.Metrics {
					switch m := metric.Data.(type) {
					case *metricpb.Metric_Gauge:
						count += len(m.Gauge.DataPoints)
					case *metricpb.Metric_Sum:
						count += len(m.Sum.DataPoints)
					case *metricpb.Metric_Histogram:
						count += len(m.Histogram.DataPoints)
					case *metricpb.Metric_ExponentialHistogram:
						count += len(m.ExponentialHistogram.DataPoints)
					case *metricpb.Metric_Summary:
						count += len(m.Summary.DataPoints)
					default:
						count++
					}
					if count > MaxRecords {
						return count
					}
				}
			}
		}
	}
	return count
}
