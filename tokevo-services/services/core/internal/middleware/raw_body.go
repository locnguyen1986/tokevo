package middlewares

import (
	"bytes"
	"io"

	"github.com/gin-gonic/gin"
)

const rawBodyContextKey = "tokevo_raw_request_body"

const rawBodyTooLargeKey = rawBodyContextKey + ".too_large"

const MaxRawBodyBytes = 32 << 20

func CaptureRawBody(c *gin.Context) {
	if c.Request == nil || c.Request.Body == nil {
		return
	}
	if _, done := c.Get(rawBodyContextKey); done || RawBodyTooLarge(c) {
		return
	}
	raw, err := io.ReadAll(io.LimitReader(c.Request.Body, MaxRawBodyBytes+1))
	if err != nil {
		c.Request.Body = io.NopCloser(bytes.NewReader(raw))
		return
	}
	c.Request.Body = io.NopCloser(bytes.NewReader(raw))
	if len(raw) > MaxRawBodyBytes {
		c.Set(rawBodyTooLargeKey, true)
		return
	}
	c.Set(rawBodyContextKey, raw)
}

func RawBodyTooLarge(c *gin.Context) bool {
	if c == nil {
		return false
	}
	v, ok := c.Get(rawBodyTooLargeKey)
	return ok && v == true
}

func RawBody(c *gin.Context) ([]byte, bool) {
	if c == nil {
		return nil, false
	}
	value, exists := c.Get(rawBodyContextKey)
	if !exists {
		return nil, false
	}
	raw, ok := value.([]byte)
	if !ok || len(raw) == 0 {
		return nil, false
	}
	return raw, true
}
