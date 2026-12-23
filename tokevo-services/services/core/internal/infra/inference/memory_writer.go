package inference

import (
	"bytes"
	"net/http"
)

// MemoryWriter is the http.ResponseWriter a server-made call streams into: the
// answer collected in memory, capped at a limit. Writes past the cap report
// success so the copy runs to completion and usage is still measured; the
// surplus is dropped. It is not safe for concurrent use: read it only once the
// forward has returned.
type MemoryWriter struct {
	header http.Header
	buf    bytes.Buffer
	limit  int
}

// NewMemoryWriter returns a writer that keeps at most limit bytes.
func NewMemoryWriter(limit int) *MemoryWriter {
	return &MemoryWriter{header: http.Header{}, limit: limit}
}

func (m *MemoryWriter) Header() http.Header { return m.header }
func (m *MemoryWriter) WriteHeader(int)     {}

// Bytes is what was kept.
func (m *MemoryWriter) Bytes() []byte { return m.buf.Bytes() }

func (m *MemoryWriter) Write(p []byte) (int, error) {
	if room := m.limit - m.buf.Len(); room > 0 {
		m.buf.Write(p[:min(room, len(p))])
	}
	return len(p), nil
}
