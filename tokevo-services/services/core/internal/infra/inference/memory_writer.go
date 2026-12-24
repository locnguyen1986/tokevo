package inference

import (
	"bytes"
	"net/http"
)

type MemoryWriter struct {
	header http.Header
	buf    bytes.Buffer
	limit  int
}

func NewMemoryWriter(limit int) *MemoryWriter {
	return &MemoryWriter{header: http.Header{}, limit: limit}
}

func (m *MemoryWriter) Header() http.Header { return m.header }
func (m *MemoryWriter) WriteHeader(int)     {}

func (m *MemoryWriter) Bytes() []byte { return m.buf.Bytes() }

func (m *MemoryWriter) Write(p []byte) (int, error) {
	if room := m.limit - m.buf.Len(); room > 0 {
		m.buf.Write(p[:min(room, len(p))])
	}
	return len(p), nil
}
