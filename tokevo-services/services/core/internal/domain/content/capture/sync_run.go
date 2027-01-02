package capture

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/rs/zerolog"
)

const (
	syncInterval    = 2 * time.Second
	syncOrgsAtOnce  = 4
	syncClaimRows   = 40
	syncClaimLease  = 5 * time.Minute
	syncBatchBytes  = 3 << 20
	syncMediaBytes  = 8 << 20
	syncCostWait    = 2 * time.Minute
	syncCostPoll    = 15 * time.Second
	syncMaxAttempts = 5
	syncHoldMax     = time.Hour
	syncSendTimeout = 2 * time.Minute
)

type Syncer struct {
	svc    *Service
	writer LangfuseWriter
	log    zerolog.Logger
	now    func() time.Time
	cancel context.CancelFunc
	done   chan struct{}
}

func NewSyncer(svc *Service, writer LangfuseWriter, log zerolog.Logger) *Syncer {
	return &Syncer{svc: svc, writer: writer, log: log.With().Str("component", "langfuse-sync").Logger(),
		now: func() time.Time { return time.Now().UTC() }, done: make(chan struct{})}
}

func (m *Syncer) Start() {
	if _, err := m.svc.syncs(); err != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	go func() {
		defer close(m.done)
		t := time.NewTicker(syncInterval)
		defer t.Stop()
		for {
			for ctx.Err() == nil && m.Pass(ctx) > 0 {
			}
			select {
			case <-t.C:
			case <-ctx.Done():
				return
			}
		}
	}()
}

func (m *Syncer) Stop() {
	if m.cancel == nil {
		return
	}
	m.cancel()
	<-m.done
}

func (m *Syncer) Pass(ctx context.Context) int {
	r, err := m.svc.syncs()
	if err != nil {
		return 0
	}
	due, err := r.DueSyncs(ctx, syncOrgsAtOnce)
	if err != nil {
		if ctx.Err() == nil {
			m.log.Warn().Err(err).Msg("langfuse sync: due organizations could not be read")
		}
		return 0
	}
	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		sent int
	)
	for _, y := range due {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() {
				if p := recover(); p != nil {
					m.log.Error().Interface("panic", p).Uint("org", y.OrganizationID).Msg("langfuse sync panicked")
				}
			}()
			n := m.organization(ctx, r, y)
			mu.Lock()
			sent += n
			mu.Unlock()
		}()
	}
	wg.Wait()
	return sent
}

func (m *Syncer) hold(r SyncRepository, y Sync, code string, wait time.Duration) {
	backoff := min(time.Duration(1<<min(y.Failures, 10))*15*time.Second, syncHoldMax)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := r.HoldSync(ctx, y.OrganizationID, code, m.now().Add(max(wait, backoff))); err != nil {
		m.log.Warn().Err(err).Uint("org", y.OrganizationID).Msg("langfuse sync: hold not recorded")
	}
}

func (m *Syncer) organization(ctx context.Context, r SyncRepository, y Sync) int {
	if f := m.svc.features; f != nil {
		if on, err := f.FeatureEnabled(ctx, y.OrganizationID, FeatureKey); err != nil || !on {
			if err == nil {
				m.hold(r, y, "", syncHoldMax)
			}
			return 0
		}
	}
	access, err := m.svc.syncAccess(y)
	if err != nil {
		m.hold(r, y, syncSecret, 0)
		return 0
	}
	items, err := r.ClaimSync(ctx, y.OrganizationID, syncClaimRows, syncClaimLease)
	if err != nil || len(items) == 0 {
		return 0
	}
	open := map[string]bool{}
	for _, it := range items {
		open[it.ExecutionID] = true
	}
	defer func() {
		ids := make([]string, 0, len(open))
		for id := range open {
			ids = append(ids, id)
		}
		if len(ids) > 0 {
			rctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = r.PostponeSync(rctx, ids, m.now())
		}
	}()

	loader := syncLoader{svc: m.svc, orgID: y.OrganizationID, stores: map[string]ObjectStore{}}
	sent, bytes := 0, 0
	var batch []LangfuseSpan
	flush := func() bool {
		if len(batch) == 0 {
			return true
		}
		sctx, cancel := context.WithTimeout(ctx, syncSendTimeout)
		defer cancel()
		done, failed, err := m.deliver(sctx, access, batch)
		batch, bytes = nil, 0
		if len(done) > 0 {
			mctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			defer cancel()
			if err := r.MarkSent(mctx, y.OrganizationID, done); err != nil {
				m.log.Warn().Err(err).Uint("org", y.OrganizationID).Int("calls", len(done)).Msg("langfuse sync: sent calls not recorded; they may be sent again")
			}
			sent += len(done)
		}
		for _, id := range done {
			delete(open, id)
		}
		for id, code := range failed {
			_ = r.FailSync(ctx, id, code, m.now(), true)
			delete(open, id)
		}
		if err != nil && ctx.Err() == nil {
			var le *LangfuseError
			wait := time.Duration(0)
			if errors.As(err, &le) {
				wait = le.RetryAfter
			}
			m.hold(r, y, syncCode(err), wait)
		}
		return err == nil
	}
	for _, it := range items {
		if ctx.Err() != nil {
			return sent
		}
		row, env, err := loader.load(ctx, it.ExecutionID, y.Content == SyncFull)
		switch {
		case errors.Is(err, errSyncStore):
			if ctx.Err() == nil {
				m.hold(r, y, syncStorage, 0)
			}
			return sent
		case err != nil:
			if ctx.Err() != nil {
				return sent
			}
			final := it.Attempts+1 >= syncMaxAttempts
			_ = r.FailSync(ctx, it.ExecutionID, syncUnreadable, m.now().Add(time.Duration(1<<it.Attempts)*time.Minute), final)
			delete(open, it.ExecutionID)
			continue
		}
		if row.CostUSD == nil && row.PromptTokens+row.CompletionTokens > 0 && m.now().Sub(it.QueuedAt) < syncCostWait {
			_ = r.PostponeSync(ctx, []string{it.ExecutionID}, m.now().Add(syncCostPoll))
			delete(open, it.ExecutionID)
			continue
		}
		span := langfuseSpan(y, row, env)
		size := span.size()
		if len(batch) > 0 && bytes+size > syncBatchBytes {
			if !flush() {
				return sent
			}
		}
		batch, bytes = append(batch, span), bytes+size
	}
	flush()
	return sent
}

func (m *Syncer) deliver(ctx context.Context, access LangfuseAccess, spans []LangfuseSpan) (done []string, failed map[string]string, err error) {
	failed = map[string]string{}
	err = m.writer.Send(ctx, access, spans)
	if err == nil {
		for _, s := range spans {
			done = append(done, s.ExecutionID)
		}
		return done, failed, nil
	}
	code := syncCode(err)
	if code != LangfuseTooLarge && code != LangfuseBadAnswer {
		return nil, failed, err
	}
	if len(spans) > 1 {
		half := len(spans) / 2
		for _, part := range [][]LangfuseSpan{spans[:half], spans[half:]} {
			d, f, err := m.deliver(ctx, access, part)
			done = append(done, d...)
			for id, c := range f {
				failed[id] = c
			}
			if err != nil {
				return done, failed, err
			}
		}
		return done, failed, nil
	}
	if smaller, ok := spans[0].smaller(); ok && code == LangfuseTooLarge {
		return m.deliver(ctx, access, []LangfuseSpan{smaller})
	}
	failed[spans[0].ExecutionID] = code
	return nil, failed, nil
}

var errSyncStore = errors.New("capture storage is not available")

type syncLoader struct {
	svc    *Service
	orgID  uint
	stores map[string]ObjectStore
}

func (l syncLoader) load(ctx context.Context, id string, full bool) (Row, map[string]any, error) {
	br, err := l.svc.browse()
	if err != nil {
		return Row{}, nil, err
	}
	row, err := br.Record(ctx, l.orgID, id)
	if err != nil {
		return Row{}, nil, err
	}
	store, ok := l.stores[row.StorageProvider]
	if !ok {
		if store, err = l.svc.StoreFor(ctx, l.orgID, row.StorageProvider); err != nil {
			return Row{}, nil, errSyncStore
		}
		l.stores[row.StorageProvider] = store
	}
	env, _, err := l.svc.loadEnvelope(ctx, store, l.orgID, row.ObjectKey, newBlockCache())
	if err != nil {
		return Row{}, nil, err
	}
	if full {
		left := syncMediaBytes
		for _, part := range []string{"request", "response"} {
			if m, ok := env[part].(map[string]any); ok {
				env[part] = l.media(ctx, store, m, &left)
			}
		}
	}
	return row, env, nil
}

func (l syncLoader) media(ctx context.Context, store ObjectStore, v any, left *int) any {
	switch t := v.(type) {
	case []any:
		for i := range t {
			t[i] = l.media(ctx, store, t[i], left)
		}
	case map[string]any:
		if sha := str(t["$tokevo_blob"]); sha != "" {
			n, _ := count(number(t["bytes"]))
			if n > *left {
				return omittedMedia
			}
			b, err := store.Get(ctx, BlobKey(store.Prefix(), l.orgID, sha))
			if err != nil {
				return omittedMedia
			}
			*left -= len(b)
			kind := str(t["media_type"])
			if kind == "" {
				kind = "application/octet-stream"
			}
			return "data:" + kind + ";base64," + encodeB64(b)
		}
		for k, e := range t {
			t[k] = l.media(ctx, store, e, left)
		}
	}
	return v
}

func number(v any) json.Number {
	n, _ := v.(json.Number)
	return n
}
