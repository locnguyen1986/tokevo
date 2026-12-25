package langfuse

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"syscall"
	"time"

	"tokevo/core/internal/domain/content/capture"
	"tokevo/core/internal/infra/capturestore"
)

const (
	requestTimeout   = 60 * time.Second
	maxResponseBytes = 8 << 20
	generation       = "GENERATION"
	timeFormat       = "2006-01-02T15:04:05.000Z"
)

type Client struct {
	http *http.Client
	max  int64
}

func New(allowPrivate bool) *Client {
	control := capturestore.GuardedControl
	if allowPrivate {
		control = capturestore.MetadataControl
	}
	return newClient(control)
}

func newClient(control func(network, address string, c syscall.RawConn) error) *Client {
	dialer := &net.Dialer{Timeout: 10 * time.Second, Control: control}
	return &Client{max: maxResponseBytes, http: &http.Client{Timeout: requestTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{DialContext: dialer.DialContext, TLSHandshakeTimeout: 10 * time.Second,
			MaxResponseHeaderBytes: 64 << 10, MaxIdleConnsPerHost: 1, IdleConnTimeout: 30 * time.Second, ForceAttemptHTTP2: true}}}
}

type observation struct {
	ID                  string                 `json:"id"`
	TraceID             string                 `json:"traceId"`
	ProjectID           string                 `json:"projectId"`
	Type                string                 `json:"type"`
	Name                string                 `json:"name"`
	TraceName           string                 `json:"traceName"`
	Level               string                 `json:"level"`
	StatusMessage       string                 `json:"statusMessage"`
	Environment         string                 `json:"environment"`
	UserID              string                 `json:"userId"`
	SessionID           string                 `json:"sessionId"`
	Model               string                 `json:"model"`
	ModelParameters     json.RawMessage        `json:"modelParameters"`
	Tags                []string               `json:"tags"`
	Input               json.RawMessage        `json:"input"`
	Output              json.RawMessage        `json:"output"`
	UsageDetails        map[string]json.Number `json:"usageDetails"`
	TotalCost           json.Number            `json:"totalCost"`
	StartTime           time.Time              `json:"startTime"`
	EndTime             *time.Time             `json:"endTime"`
	CompletionStartTime *time.Time             `json:"completionStartTime"`
}

func (o observation) domain() capture.LangfuseObservation {
	at := func(t *time.Time) time.Time {
		if t == nil {
			return time.Time{}
		}
		return *t
	}
	return capture.LangfuseObservation{ID: o.ID, TraceID: o.TraceID, ProjectID: o.ProjectID, Type: o.Type, Name: o.Name,
		TraceName: o.TraceName, Level: o.Level, StatusMessage: o.StatusMessage, Environment: o.Environment, UserID: o.UserID,
		SessionID: o.SessionID, Model: o.Model, ModelParameters: o.ModelParameters, Tags: o.Tags, Input: o.Input, Output: o.Output,
		Usage: o.UsageDetails, TotalCost: o.TotalCost, StartTime: o.StartTime, EndTime: at(o.EndTime), CompletionStartTime: at(o.CompletionStartTime)}
}

func (c *Client) Observations(ctx context.Context, access capture.LangfuseAccess, q capture.LangfuseQuery) (capture.LangfusePage, error) {
	params := url.Values{"type": {generation}, "fields": {q.Fields}, "limit": {strconv.Itoa(q.Limit)},
		"fromStartTime": {q.From.UTC().Format(timeFormat)}, "toStartTime": {q.To.UTC().Format(timeFormat)}}
	if q.Cursor != "" {
		params.Set("cursor", q.Cursor)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, access.BaseURL+"/api/public/v2/observations?"+params.Encode(), nil)
	if err != nil {
		return capture.LangfusePage{}, fail(capture.LangfuseBadAnswer)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "tokevo-import")
	if access.ProjectID != "" {
		req.Header.Set("Authorization", "Bearer "+access.SecretKey)
		req.Header.Set("Langfuse-Project-Id", access.ProjectID)
	} else {
		req.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(access.PublicKey+":"+access.SecretKey)))
	}
	res, err := c.http.Do(req) //nolint:gosec // G704: the address is validated by capture.NormalizeLangfuseURL and every dial is guarded
	if err != nil {
		if errors.Is(err, capture.ErrEndpointBlocked) {
			return capture.LangfusePage{}, fail(capture.LangfuseBlocked)
		}
		return capture.LangfusePage{}, fail(capture.LangfuseUnavailable)
	}
	defer res.Body.Close()
	if err := refusal(res); err != nil {
		return capture.LangfusePage{}, err
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, c.max+1))
	if err != nil {
		return capture.LangfusePage{}, fail(capture.LangfuseUnavailable)
	}
	if int64(len(body)) > c.max {
		return capture.LangfusePage{}, fail(capture.LangfuseTooLarge)
	}
	return parse(body)
}

func parse(body []byte) (capture.LangfusePage, error) {
	var answer struct {
		Data []json.RawMessage `json:"data"`
		Meta *struct {
			Cursor string `json:"cursor"`
		} `json:"meta"`
	}
	if json.Unmarshal(body, &answer) != nil || answer.Data == nil || answer.Meta == nil {
		return capture.LangfusePage{}, fail(capture.LangfuseBadAnswer)
	}
	page := capture.LangfusePage{Cursor: answer.Meta.Cursor, Rows: make([]capture.LangfuseObservation, 0, len(answer.Data))}
	for _, raw := range answer.Data {
		var o observation
		if json.Unmarshal(raw, &o) != nil {
			page.Unreadable++
			continue
		}
		page.Rows = append(page.Rows, o.domain())
	}
	return page, nil
}

func refusal(res *http.Response) error {
	switch code := res.StatusCode; {
	case code == http.StatusOK:
		return nil
	case code >= 300 && code < 400:
		return fail(capture.LangfuseRedirected)
	case code == http.StatusUnauthorized, code == http.StatusForbidden:
		return fail(capture.LangfuseRefused)
	case code == http.StatusNotFound, code == http.StatusMethodNotAllowed, code == http.StatusGone, code == http.StatusNotImplemented:
		return fail(capture.LangfuseUnsupported)
	case code == http.StatusRequestEntityTooLarge:
		return fail(capture.LangfuseTooLarge)
	case code == http.StatusTooManyRequests:
		return &capture.LangfuseError{Code: capture.LangfuseLimited, RetryAfter: retryAfter(res.Header.Get("Retry-After"), time.Now())}
	case code >= 500, code == http.StatusRequestTimeout:
		return fail(capture.LangfuseUnavailable)
	}
	return fail(capture.LangfuseBadAnswer)
}

func retryAfter(v string, now time.Time) time.Duration {
	v = strings.TrimSpace(v)
	if n, err := strconv.ParseFloat(v, 64); err == nil && n >= 0 && n < 1e6 {
		return time.Duration(n * float64(time.Second))
	}
	if at, err := http.ParseTime(v); err == nil && at.After(now) {
		return at.Sub(now)
	}
	return 10 * time.Second
}

func fail(code string) error { return &capture.LangfuseError{Code: code} }
