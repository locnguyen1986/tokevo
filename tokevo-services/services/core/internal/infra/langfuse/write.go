package langfuse

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"tokevo/core/internal/domain/content/capture"
)

const (
	tracesPath    = "/api/public/otel/v1/traces"
	projectsPath  = "/api/public/projects"
	maxWriteReply = 1 << 20
)

var _ capture.LangfuseWriter = (*Client)(nil)

func (c *Client) Project(ctx context.Context, access capture.LangfuseAccess) (capture.LangfuseProject, error) {
	body, err := c.call(ctx, access, http.MethodGet, projectsPath, nil)
	if err != nil {
		return capture.LangfuseProject{}, err
	}
	var answer struct {
		Data []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"data"`
	}
	if json.Unmarshal(body, &answer) != nil || len(answer.Data) == 0 {
		return capture.LangfuseProject{}, fail(capture.LangfuseBadAnswer)
	}
	found := answer.Data[0]
	for _, p := range answer.Data {
		if access.ProjectID != "" && p.ID == access.ProjectID {
			found = p
		}
	}
	if err := c.Send(ctx, access, nil); err != nil {
		var refused *capture.LangfuseError
		if !errors.As(err, &refused) || refused.Code != capture.LangfuseBadAnswer {
			return capture.LangfuseProject{}, err
		}
	}
	return capture.LangfuseProject{ID: found.ID, Name: found.Name}, nil
}

type attribute struct {
	Key   string `json:"key"`
	Value any    `json:"value"`
}

type text struct {
	StringValue string `json:"stringValue"`
}

type list struct {
	ArrayValue struct {
		Values []text `json:"values"`
	} `json:"arrayValue"`
}

type span struct {
	TraceID    string      `json:"traceId"`
	SpanID     string      `json:"spanId"`
	Name       string      `json:"name"`
	Kind       int         `json:"kind"`
	Start      string      `json:"startTimeUnixNano"`
	End        string      `json:"endTimeUnixNano"`
	Attributes []attribute `json:"attributes"`
	Status     status      `json:"status"`
}

type status struct {
	Code    int    `json:"code,omitempty"`
	Message string `json:"message,omitempty"`
}

func encode(spans []capture.LangfuseSpan) ([]byte, error) {
	out := make([]span, 0, len(spans))
	for _, s := range spans {
		o := span{TraceID: s.TraceID, SpanID: s.SpanID, Name: s.Name, Kind: 3, Attributes: []attribute{},
			Start: nanos(s.Start), End: nanos(s.End)}
		if s.Error != "" {
			o.Status = status{Code: 2, Message: s.Error}
		}
		for k, v := range s.Text {
			o.Attributes = append(o.Attributes, attribute{k, text{v}})
		}
		for k, values := range s.Lists {
			var l list
			for _, v := range values {
				l.ArrayValue.Values = append(l.ArrayValue.Values, text{v})
			}
			o.Attributes = append(o.Attributes, attribute{k, l})
		}
		sort.Slice(o.Attributes, func(i, j int) bool { return o.Attributes[i].Key < o.Attributes[j].Key })
		out = append(out, o)
	}
	groups := []any{}
	if len(out) > 0 {
		groups = append(groups, map[string]any{
			"resource":   map[string]any{"attributes": []attribute{{"service.name", text{"tokevo"}}}},
			"scopeSpans": []any{map[string]any{"scope": map[string]string{"name": "tokevo"}, "spans": out}}})
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	err := enc.Encode(map[string]any{"resourceSpans": groups})
	return buf.Bytes(), err
}

func nanos(t time.Time) string { return strconv.FormatInt(t.UnixNano(), 10) }

func (c *Client) Send(ctx context.Context, access capture.LangfuseAccess, spans []capture.LangfuseSpan) error {
	body, err := encode(spans)
	if err != nil {
		return fail(capture.LangfuseBadAnswer)
	}
	answer, err := c.call(ctx, access, http.MethodPost, tracesPath, body)
	if err != nil {
		return err
	}
	var partial struct {
		PartialSuccess struct {
			RejectedSpans json.Number `json:"rejectedSpans"`
		} `json:"partialSuccess"`
	}
	dec := json.NewDecoder(bytes.NewReader(answer))
	if dec.Decode(&partial) == nil {
		if n, _ := strconv.Atoi(strings.Trim(partial.PartialSuccess.RejectedSpans.String(), `"`)); n > 0 {
			return fail(capture.LangfuseBadAnswer)
		}
	}
	return nil
}

func (c *Client) call(ctx context.Context, access capture.LangfuseAccess, method, path string, body []byte) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, access.BaseURL+path, bytes.NewReader(body))
	if err != nil {
		return nil, fail(capture.LangfuseBadAnswer)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "tokevo-sync")
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Langfuse-Ingestion-Version", "4")
	}
	authorize(req, access)
	res, err := c.http.Do(req)
	if err != nil {
		if errors.Is(err, capture.ErrEndpointBlocked) {
			return nil, fail(capture.LangfuseBlocked)
		}
		return nil, fail(capture.LangfuseUnavailable)
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return nil, refusal(res)
	}
	answer, err := io.ReadAll(io.LimitReader(res.Body, maxWriteReply))
	if err != nil {
		return nil, fail(capture.LangfuseUnavailable)
	}
	return answer, nil
}

func authorize(req *http.Request, access capture.LangfuseAccess) {
	if access.ProjectID != "" {
		req.Header.Set("Authorization", "Bearer "+access.SecretKey)
		req.Header.Set("Langfuse-Project-Id", access.ProjectID)
		return
	}
	req.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(access.PublicKey+":"+access.SecretKey)))
}
