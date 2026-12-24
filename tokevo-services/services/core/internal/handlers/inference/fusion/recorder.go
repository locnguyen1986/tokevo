package fusion

import (
	"bytes"
	"net/http"
)

const maxPanelResponseBytes = 8 << 20

type recorder struct {
	header   http.Header
	code     int
	body     bytes.Buffer
	overflow bool
}

func newRecorder() *recorder { return &recorder{header: http.Header{}} }

func (r *recorder) Header() http.Header { return r.header }

func (r *recorder) WriteHeader(code int) {
	if r.code == 0 {
		r.code = code
	}
}

func (r *recorder) Write(p []byte) (int, error) {
	r.WriteHeader(http.StatusOK)
	if r.overflow || r.body.Len()+len(p) > maxPanelResponseBytes {
		r.overflow = true
		return len(p), nil
	}
	return r.body.Write(p)
}

func (r *recorder) Flush() {}

func (r *recorder) status() int {
	if r.code == 0 {
		return http.StatusOK
	}
	return r.code
}

func (r *recorder) succeeded() bool { return r.status() == http.StatusOK && !r.overflow }

func (r *recorder) relay(w http.ResponseWriter) {
	if r.status() < http.StatusBadRequest || r.overflow {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"error":{"type":"api_error","message":"no model of this fusion model gave an answer"}}`))
		return
	}
	for _, name := range []string{"Content-Type", "Retry-After"} {
		if v := r.header.Get(name); v != "" {
			w.Header().Set(name, v)
		}
	}
	w.WriteHeader(r.status())
	_, _ = w.Write(r.body.Bytes())
}
