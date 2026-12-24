package inference

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rs/zerolog/log"

	"tokevo/core/internal/config"
)

const (
	defaultStreamTimeout     = time.Hour
	defaultStreamIdleTimeout = 5 * time.Minute
	defaultStreamKeepAlive   = 15 * time.Second
)

const sseKeepAliveComment = ": keep-alive\n\n"

var errStreamIdle = errors.New("upstream sent nothing within the stream idle timeout")

func runtimeStreamKeepAlive() time.Duration {
	if cfg := config.Runtime(); cfg != nil {
		return config.ClampStreamSetting(cfg.StreamKeepAliveInterval, config.MinStreamKeepAliveInterval, config.MaxStreamKeepAliveInterval)
	}
	return defaultStreamKeepAlive
}

func runtimeStreamIdleTimeout() time.Duration {
	if cfg := config.Runtime(); cfg != nil {
		return config.ClampStreamSetting(cfg.StreamIdleTimeout, config.MinStreamIdleTimeout, config.MaxStreamIdleTimeout)
	}
	return defaultStreamIdleTimeout
}

func (ip *InferenceProvider) exchangeCeiling() time.Duration {
	if ip == nil || ip.streamTimeout <= 0 {
		return defaultStreamTimeout
	}
	return ip.streamTimeout
}

func warnClampedStreamSetting(key string, d, lo, hi time.Duration) {
	if in := config.ClampStreamSetting(d, lo, hi); in != d && d > 0 {
		log.Warn().Str("setting", key).Dur("configured", d).Dur("in_effect", in).
			Msg("stream setting outside its bounds; clamped")
	}
}

func (ip *InferenceProvider) keepAliveNow() time.Duration {
	if ip == nil || ip.keepAlive == nil {
		return defaultStreamKeepAlive
	}
	return ip.keepAlive()
}

func (ip *InferenceProvider) idleTimeoutNow() time.Duration {
	if ip == nil || ip.idleTimeout == nil {
		return defaultStreamIdleTimeout
	}
	return ip.idleTimeout()
}

func isEventStream(status int, h http.Header) bool {
	if status < 200 || status > 299 {
		return false
	}
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(h.Get("Content-Type"))), "text/event-stream")
}

func isPlainEventStream(status int, h http.Header) bool {
	if !isEventStream(status, h) {
		return false
	}
	return plainEncoding(h.Get("Content-Encoding"))
}

func plainEncoding(enc string) bool {
	enc = strings.TrimSpace(enc)
	return enc == "" || strings.EqualFold(enc, "identity")
}

type sseKeepAlive struct {
	mu       sync.Mutex
	next     io.Writer
	client   io.Writer
	flusher  http.Flusher
	interval time.Duration
	last     time.Time
	tail     []byte
	failed   bool
	sent     int

	stopOnce sync.Once
	stop     chan struct{}
	done     chan struct{}
}

func newSSEKeepAlive(client http.ResponseWriter, next io.Writer, interval time.Duration) *sseKeepAlive {
	k := &sseKeepAlive{
		next:     next,
		client:   client,
		interval: interval,
		last:     time.Now(),
		stop:     make(chan struct{}),
		done:     make(chan struct{}),
	}
	if f, ok := client.(http.Flusher); ok {
		k.flusher = f
	}
	go k.run()
	return k
}

func (k *sseKeepAlive) Write(p []byte) (int, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	n, err := k.next.Write(p)
	k.last = time.Now()
	k.tail = append(k.tail, p[:n]...)
	if len(k.tail) > 4 {
		k.tail = k.tail[len(k.tail)-4:]
	}
	if err != nil {
		k.failed = true
	}
	return n, err
}

func (k *sseKeepAlive) atBoundary() bool {
	t := string(k.tail)
	return t == "" || strings.HasSuffix(t, "\n\n") || strings.HasSuffix(t, "\r\r") || strings.HasSuffix(t, "\r\n\r\n")
}

func (k *sseKeepAlive) run() {
	defer close(k.done)
	timer := time.NewTimer(k.interval)
	defer timer.Stop()
	for {
		select {
		case <-k.stop:
			return
		case <-timer.C:
		}
		k.mu.Lock()
		if k.failed {
			k.mu.Unlock()
			return
		}
		wait := k.interval - time.Since(k.last)
		if wait <= 0 {
			if k.atBoundary() {
				if _, err := io.WriteString(k.client, sseKeepAliveComment); err != nil {
					k.failed = true
					k.mu.Unlock()
					return
				}
				if k.flusher != nil {
					k.flusher.Flush()
				}
				k.sent++
			}
			k.last = time.Now()
			wait = k.interval
		}
		k.mu.Unlock()
		timer.Reset(wait)
	}
}

func (k *sseKeepAlive) Stop() {
	k.stopOnce.Do(func() { close(k.stop) })
	<-k.done
}

func (k *sseKeepAlive) Sent() int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.sent
}

type idleWatch struct {
	d     time.Duration
	timer *time.Timer
	fired atomic.Bool
}

func newIdleWatch(d time.Duration, onIdle func()) *idleWatch {
	iw := &idleWatch{d: d}
	iw.timer = time.AfterFunc(d, func() {
		iw.fired.Store(true)
		onIdle()
	})
	return iw
}

func (iw *idleWatch) Touch() {
	if iw != nil && !iw.fired.Load() {
		iw.timer.Reset(iw.d)
	}
}

func (iw *idleWatch) Pause() {
	if iw != nil && !iw.fired.Load() {
		iw.timer.Stop()
	}
}

func (iw *idleWatch) Writer(w io.Writer) io.Writer {
	if iw == nil {
		return w
	}
	return idleWriter{w: w, watch: iw}
}

type idleWriter struct {
	w     io.Writer
	watch *idleWatch
}

func (iw idleWriter) Write(p []byte) (int, error) {
	iw.watch.Pause()
	defer iw.watch.Touch()
	return iw.w.Write(p)
}

func (iw *idleWatch) Stop() {
	if iw != nil {
		iw.timer.Stop()
	}
}

func (iw *idleWatch) Fired() bool { return iw != nil && iw.fired.Load() }

func (iw *idleWatch) Reader(r io.Reader) io.Reader {
	if iw == nil {
		return r
	}
	return idleReader{r: r, watch: iw}
}

type idleReader struct {
	r     io.Reader
	watch *idleWatch
}

func (ir idleReader) Read(p []byte) (int, error) {
	n, err := ir.r.Read(p)
	if n > 0 {
		ir.watch.Touch()
	}
	if err != nil && err != io.EOF && ir.watch.Fired() {
		err = errStreamIdle
	}
	return n, err
}
