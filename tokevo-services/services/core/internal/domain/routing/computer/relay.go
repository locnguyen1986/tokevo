package computer

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	onlineFor   = 45 * time.Second
	queueFor    = 30 * time.Second
	pickUpFor   = 20 * time.Second
	silentFor   = 45 * time.Second
	maxRequest  = 32 << 20
	maxHeadLine = 16 << 10
)

var ErrNoJob = errors.New("nobody is waiting for this answer any more")

var forwardedRequestHeaders = []string{"Content-Type", "Accept", "Anthropic-Version", "Anthropic-Beta"}

var forwardedResponseHeaders = []string{"Content-Type", "Retry-After"}

type reply struct {
	status int
	header http.Header
	body   io.ReadCloser
}

type Job struct {
	ID     string
	Method string
	Path   string
	Header http.Header
	Body   []byte

	computer string
	ctx      context.Context
	answered chan *reply
	taken    chan struct{}
}

type Stream interface {
	io.Reader
	SetReadDeadline(time.Time) error
}

type line struct {
	jobs    chan *Job
	seen    time.Time
	busy    int
	waiting int
}

type Relay struct {
	mu    sync.Mutex
	lines map[string]*line
	jobs  map[string]*Job
}

func NewRelay() *Relay {
	return &Relay{lines: map[string]*line{}, jobs: map[string]*Job{}}
}

func (r *Relay) line(id string) *line {
	l := r.lines[id]
	if l == nil {
		l = &line{jobs: make(chan *Job)}
		r.lines[id] = l
	}
	return l
}

func (l *line) left(hungUp bool) {
	l.seen = time.Now()
	if hungUp && l.waiting+l.busy == 0 {
		l.seen = time.Time{}
	}
}

func (r *Relay) online(id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	l := r.lines[id]
	return l != nil && (l.busy+l.waiting > 0 || time.Since(l.seen) < onlineFor)
}

func (r *Relay) drop(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.lines, id)
}

func (r *Relay) next(ctx context.Context, id string, wait time.Duration) *Job {
	r.mu.Lock()
	l := r.line(id)
	l.waiting++
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		l.waiting--
		l.left(ctx.Err() != nil)
	}()
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case job := <-l.jobs:
		return job
	case <-ctx.Done():
	case <-timer.C:
	}
	return nil
}

func (r *Relay) Serves(host string) bool {
	return strings.HasSuffix(strings.ToLower(host), hostSuffix)
}

func (r *Relay) RoundTrip(req *http.Request) (*http.Response, error) {
	id := strings.TrimSuffix(strings.ToLower(req.URL.Host), hostSuffix)
	body, err := readRequest(req)
	if err != nil {
		return nil, err
	}
	if !r.online(id) {
		return refusal(req, "computer_offline", "the computer that serves this model is not connected"), nil
	}
	ctx := req.Context()
	job := &Job{ID: random(16), Method: req.Method, Path: relativePath(req.URL), Header: pick(req.Header, forwardedRequestHeaders),
		Body: body, computer: id, ctx: ctx, answered: make(chan *reply, 1), taken: make(chan struct{})}
	r.mu.Lock()
	r.jobs[job.ID] = job
	l := r.line(id)
	r.mu.Unlock()
	forget := func() {
		r.mu.Lock()
		delete(r.jobs, job.ID)
		r.mu.Unlock()
	}

	timer := time.NewTimer(queueFor)
	defer timer.Stop()
	select {
	case l.jobs <- job:
	case <-ctx.Done():
		forget()
		return nil, ctx.Err()
	case <-timer.C:
		forget()
		return refusal(req, "computer_busy", "the computer that serves this model is busy"), nil
	}
	timer.Reset(pickUpFor)
	taken := job.taken
	for {
		select {
		case <-taken:
			timer.Stop()
			taken = nil
		case <-timer.C:
			forget()
			return nil, errors.New("the computer took the request and did not answer")
		case <-ctx.Done():
			forget()
			return nil, ctx.Err()
		case got := <-job.answered:
			if got == nil {
				return nil, errors.New("the computer stopped before it answered")
			}
			resp := response(got.status, got.header, got.body)
			resp.Request = req
			return resp, nil
		}
	}
}

func (r *Relay) answer(ctx context.Context, id, jobID string, body Stream) (failed error) {
	r.mu.Lock()
	job := r.jobs[jobID]
	if job == nil || job.computer != id {
		r.mu.Unlock()
		return ErrNoJob
	}
	delete(r.jobs, jobID)
	l := r.line(id)
	l.busy++
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		l.busy--
		l.left(failed != nil && job.ctx.Err() == nil)
	}()
	close(job.taken)

	stop := context.AfterFunc(job.ctx, func() { _ = body.SetReadDeadline(time.Now()) })
	defer stop()
	reader := bufio.NewReaderSize(body, maxHeadLine)
	status, header, err := readHead(job.ctx, reader, body)
	if err != nil {
		job.answered <- nil
		return err
	}
	pr, pw := io.Pipe()
	closed := context.AfterFunc(job.ctx, func() { _ = pr.CloseWithError(job.ctx.Err()) })
	defer closed()
	job.answered <- &reply{status: status, header: header, body: pr}
	if job.ctx.Err() != nil {
		return ErrNoJob
	}
	_, err = io.Copy(pw, reader)
	_ = pw.CloseWithError(err)
	if job.ctx.Err() != nil || errors.Is(err, io.ErrClosedPipe) {
		return ErrNoJob
	}
	if err != nil {
		return fmt.Errorf("the answer broke off: %w", err)
	}
	return ctx.Err()
}

func readHead(ctx context.Context, reader *bufio.Reader, body Stream) (int, http.Header, error) {
	for {
		if ctx.Err() != nil {
			return 0, nil, ErrNoJob
		}
		_ = body.SetReadDeadline(time.Now().Add(silentFor))
		raw, err := reader.ReadSlice('\n')
		if err != nil {
			return 0, nil, fmt.Errorf("the answer has no first line: %w", err)
		}
		if len(strings.TrimSpace(string(raw))) == 0 {
			continue
		}
		var head struct {
			Status  int               `json:"status"`
			Headers map[string]string `json:"headers"`
		}
		if err := json.Unmarshal(raw, &head); err != nil || head.Status < 200 || head.Status > 599 {
			return 0, nil, errors.New("the first line of the answer is not a status")
		}
		_ = body.SetReadDeadline(time.Time{})
		header := http.Header{}
		for name, value := range head.Headers {
			header.Set(name, value)
		}
		return head.Status, pick(header, forwardedResponseHeaders), nil
	}
}

func readRequest(req *http.Request) ([]byte, error) {
	if req.Body == nil {
		return nil, nil
	}
	defer func() { _ = req.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(req.Body, maxRequest+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxRequest {
		return nil, errors.New("the request is too large for a connected computer")
	}
	return body, nil
}

func relativePath(u *url.URL) string {
	return "/" + strings.TrimLeft(strings.TrimPrefix(u.EscapedPath(), "/v1"), "/")
}

func pick(from http.Header, names []string) http.Header {
	out := http.Header{}
	for _, name := range names {
		if v := from.Get(name); v != "" {
			out.Set(name, v)
		}
	}
	return out
}

func response(status int, header http.Header, body io.ReadCloser) *http.Response {
	return &http.Response{Status: strconv.Itoa(status) + " " + http.StatusText(status), StatusCode: status, Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1,
		Header: header, Body: body, ContentLength: -1}
}

func refusal(req *http.Request, code, message string) *http.Response {
	body, _ := json.Marshal(map[string]any{"error": map[string]string{"message": message, "type": "server_error", "code": code}})
	resp := response(http.StatusServiceUnavailable, http.Header{"Content-Type": {"application/json"}}, io.NopCloser(strings.NewReader(string(body))))
	resp.Request, resp.ContentLength = req, int64(len(body))
	return resp
}
