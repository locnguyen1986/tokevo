package server

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"
)

var scopePeekLimit atomic.Int64

func init() { scopePeekLimit.Store(1 << 20) }

func setScopePeekLimit(n int64) {
	if n > 0 {
		scopePeekLimit.Store(n)
	}
}

func limitRequestBody(cfg Config) gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Body == nil || c.Request.Body == http.NoBody {
			c.Next()
			return
		}
		if isHealthProbe(c.Request.Method, c.Request.URL.Path) {
			c.Next()
			return
		}
		class := classForContext(c)
		limit := cfg.maxBodyBytes(class)
		if limit <= 0 {
			c.Next()
			return
		}
		if c.Request.ContentLength > limit {
			rejectOversizedBody(c, class, limit)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit)
		stopDeadline := setBodyReadDeadline(c, cfg.bodyReadDeadline(class))
		defer stopDeadline()
		c.Next()
	}
}

type bodyDeadlineKeyType struct{}

var bodyDeadlineKey bodyDeadlineKeyType

var errRequestBodyDeadline = errors.New("request body read deadline exceeded")

type bodyDeadline struct {
	io.ReadCloser
	state     atomic.Int32
	remaining int64
	timer     *time.Timer
}

func (body *bodyDeadline) Read(buffer []byte) (int, error) {
	count, err := body.ReadCloser.Read(buffer)
	if body.remaining > 0 {
		body.remaining -= int64(count)
	}
	if err == io.EOF || body.remaining == 0 { //nolint:errorlint // io.Reader contract: EOF is returned unwrapped
		body.finish()
	}
	var timeout net.Error
	if body.state.Load() == 1 && errors.As(err, &timeout) && timeout.Timeout() {
		err = errors.Join(errRequestBodyDeadline, err)
	}
	return count, err
}

type bodyDeadlineWriter struct {
	gin.ResponseWriter
	body *bodyDeadline
}

func (writer *bodyDeadlineWriter) Unwrap() http.ResponseWriter { return writer.ResponseWriter }

func (writer *bodyDeadlineWriter) WriteHeader(status int) {
	if status >= http.StatusOK {
		writer.body.finish()
	}
	writer.ResponseWriter.WriteHeader(status)
}

func (writer *bodyDeadlineWriter) WriteHeaderNow() {
	writer.body.finish()
	writer.ResponseWriter.WriteHeaderNow()
}

func (writer *bodyDeadlineWriter) Write(data []byte) (int, error) {
	writer.body.finish()
	return writer.ResponseWriter.Write(data)
}

func (writer *bodyDeadlineWriter) WriteString(data string) (int, error) {
	writer.body.finish()
	return writer.ResponseWriter.WriteString(data)
}

func (writer *bodyDeadlineWriter) Flush() {
	writer.body.finish()
	writer.ResponseWriter.Flush()
}

func (body *bodyDeadline) finish() {
	if body.state.CompareAndSwap(0, 2) {
		body.timer.Stop()
	}
}

func setBodyReadDeadline(c *gin.Context, d time.Duration) func() {
	if d <= 0 {
		return func() {}
	}
	body := &bodyDeadline{ReadCloser: c.Request.Body, remaining: c.Request.ContentLength}
	ctx, cancel := context.WithCancel(c.Request.Context())
	controller := http.NewResponseController(c.Writer)
	fired := make(chan struct{})
	body.timer = time.AfterFunc(d, func() {
		defer close(fired)
		if body.state.CompareAndSwap(0, 1) {
			_ = controller.SetReadDeadline(time.Now())
			cancel()
		}
	})
	c.Request = c.Request.WithContext(context.WithValue(ctx, bodyDeadlineKey, body))
	c.Request.Body = body
	c.Writer = &bodyDeadlineWriter{ResponseWriter: c.Writer, body: body}
	return func() {
		body.finish()
		if body.state.Load() == 1 {
			<-fired
		}
		cancel()
	}
}

func bodyDeadlineFired(r *http.Request) bool {
	if r == nil {
		return false
	}
	body, ok := r.Context().Value(bodyDeadlineKey).(*bodyDeadline)
	return ok && body.state.Load() == 1
}

func rejectOversizedBody(c *gin.Context, class routeClass, limit int64) {
	metricBodyRejections.WithLabelValues(string(class)).Inc()
	log.Warn().
		Str("path", c.Request.URL.Path).
		Str("class", string(class)).
		Int64("limit_bytes", limit).
		Int64("content_length", c.Request.ContentLength).
		Msg("gateway refused request: body exceeds class limit")
	c.AbortWithStatusJSON(http.StatusRequestEntityTooLarge, gin.H{
		"error":       "request body too large",
		"code":        "body_too_large",
		"limit_bytes": limit,
	})
}
