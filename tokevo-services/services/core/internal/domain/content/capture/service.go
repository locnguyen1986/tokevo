package capture

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rs/zerolog"
	"golang.org/x/sync/singleflight"
)

type Config struct {
	Enabled               bool
	QueueSize             int
	BatchRows             int
	FlushInterval         time.Duration
	MaxResponseBytes      int
	MemoryBudgetBytes     int64
	PreviewBytes          int
	OutboxMaxBytes        int64
	PolicyTTL             time.Duration
	UploadWorkers         int
	UploadInterval        time.Duration
	MaxAttempts           int
	PlatformQuotaBytes    int64
	DefaultRetentionDays  int
	AllowPrivateEndpoints bool
}

func (c Config) withDefaults() Config {
	def := func(v *int, d int) {
		if *v <= 0 {
			*v = d
		}
	}
	def(&c.QueueSize, 2048)
	def(&c.BatchRows, 50)
	def(&c.MaxResponseBytes, 8<<20)
	def(&c.PreviewBytes, 64<<10)
	def(&c.UploadWorkers, 4)
	def(&c.MaxAttempts, 50)
	def(&c.DefaultRetentionDays, 90)
	if c.MaxResponseBytes > 64<<20 {
		c.MaxResponseBytes = 64 << 20
	}
	if c.FlushInterval <= 0 {
		c.FlushInterval = 250 * time.Millisecond
	}
	if c.MemoryBudgetBytes <= 0 {
		c.MemoryBudgetBytes = 256 << 20
	}
	if c.OutboxMaxBytes <= 0 {
		c.OutboxMaxBytes = 20 << 30
	}
	if c.PolicyTTL <= 0 {
		c.PolicyTTL = 30 * time.Second
	}
	if c.UploadInterval <= 0 {
		c.UploadInterval = 2 * time.Second
	}
	return c
}

type Service struct {
	cfg      Config
	repo     Repository
	features FeatureChecker
	stores   StoreFactory
	cipher   Cipher
	log      zerolog.Logger

	ch     chan Event
	budget atomic.Int64

	polMu       sync.Mutex
	policy      map[uint]policyEntry
	polGen      map[uint]uint64
	policyLoads singleflight.Group
	destMu      sync.Mutex
	dests       map[uint]destEntry

	dropMu sync.Mutex
	drops  map[uint]int64

	metrics Metrics

	outboxFull    atomic.Bool
	stop          chan struct{}
	done          chan struct{}
	started       atomic.Bool
	stopOnce      sync.Once
	drainDeadline time.Duration
	drainIdle     time.Duration
}

type destEntry struct {
	prefix, bucket string
	err            error
	at             time.Time
}

const (
	destLookupTimeout = time.Second
	policyLoadTimeout = 2 * time.Second
	destFailTTL       = 5 * time.Second
)

type policyEntry struct {
	settings Settings
	featOn   bool
	hasDest  bool
	full     bool
	dest     destEntry
	failed   bool
	at       time.Time
}

type Metrics struct {
	Enqueued           atomic.Int64
	DroppedFull        atomic.Int64
	DroppedOutbox      atomic.Int64
	DroppedBuild       atomic.Int64
	DroppedDestination atomic.Int64
	DroppedShutdown    atomic.Int64
	PolicyFailures     atomic.Int64
	Staged             atomic.Int64
	Uploaded           atomic.Int64
	UploadFailures     atomic.Int64
	DeadLettered       atomic.Int64
	BudgetOmitted      atomic.Int64
	RetentionFailures  atomic.Int64
}

func NewService(cfg Config, repo Repository, features FeatureChecker, stores StoreFactory, cipher Cipher, log zerolog.Logger) *Service {
	cfg = cfg.withDefaults()
	s := &Service{cfg: cfg, repo: repo, features: features, stores: stores, cipher: cipher,
		log: log.With().Str("component", "capture").Logger(), ch: make(chan Event, cfg.QueueSize),
		policy: map[uint]policyEntry{}, polGen: map[uint]uint64{}, dests: map[uint]destEntry{}, drops: map[uint]int64{}, stop: make(chan struct{}),
		done: make(chan struct{}), drainDeadline: 5 * time.Second, drainIdle: 200 * time.Millisecond}
	s.budget.Store(cfg.MemoryBudgetBytes)
	return s
}

func (s *Service) Config() Config { return s.cfg }

func (s *Service) MetricsSnapshot() *Metrics { return &s.metrics }

func (s *Service) Available() bool { return s != nil && s.cfg.Enabled && s.repo != nil }

func (s *Service) Decide(ctx context.Context, orgID uint, memberChoice string, tagged bool) Decision {
	if !s.Available() || orgID == 0 {
		return Decision{}
	}
	e, ok := s.cachedPolicy(orgID)
	if !ok {
		ch := s.policyLoads.DoChan(fmt.Sprint(orgID), func() (v any, _ error) {
			if e, ok := s.cachedPolicy(orgID); ok {
				return e, nil
			}
			s.polMu.Lock()
			gen := s.polGen[orgID]
			s.polMu.Unlock()
			e := policyEntry{failed: true, at: time.Now()}
			defer func() {
				if r := recover(); r != nil {
					s.metrics.PolicyFailures.Add(1)
					s.log.Error().Interface("panic", r).Uint("org", orgID).Msg("capture policy load panicked; not capturing")
					s.storePolicy(orgID, gen, e)
					v = e
				}
			}()
			lctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), policyLoadTimeout)
			defer cancel()
			loaded, err := s.loadPolicy(lctx, orgID)
			if err != nil {
				s.metrics.PolicyFailures.Add(1)
				s.log.Warn().Err(err).Uint("org", orgID).Msg("capture policy unavailable; not capturing")
			} else {
				e = loaded
			}
			s.storePolicy(orgID, gen, e)
			return e, nil
		})
		select {
		case r := <-ch:
			e = r.Val.(policyEntry)
		case <-ctx.Done():
			return Decision{}
		}
	}
	if e.failed {
		return Decision{}
	}
	d := Decide(e.featOn, e.settings, e.hasDest, memberChoice, tagged)
	if d.Capture && e.full {
		return d.capped(ModeMetadataOnly)
	}
	return d
}

func (s *Service) cachedPolicy(orgID uint) (policyEntry, bool) {
	s.polMu.Lock()
	defer s.polMu.Unlock()
	e, ok := s.policy[orgID]
	ttl := s.cfg.PolicyTTL
	if e.failed {
		ttl = min(ttl, destFailTTL)
	}
	if !ok || time.Since(e.at) > ttl {
		return policyEntry{}, false
	}
	return e, true
}

func (s *Service) loadPolicy(ctx context.Context, orgID uint) (policyEntry, error) {
	e := policyEntry{at: time.Now()}
	if s.features != nil {
		on, err := s.features.FeatureEnabled(ctx, orgID, FeatureKey)
		if err != nil {
			return e, err
		}
		e.featOn = on
	}
	if e.featOn {
		st, err := s.repo.GetSettings(ctx, orgID)
		switch {
		case errors.Is(err, ErrNotFound):
			st = DefaultSettings(orgID)
		case err != nil:
			return e, err
		}
		e.settings = st
		d, err := s.repo.GetDestination(ctx, orgID)
		switch {
		case err == nil:
			e.hasDest = true
			e.dest = destEntry{prefix: d.Prefix, bucket: d.Bucket, at: e.at}
		case !errors.Is(err, ErrNotFound):
			return e, err
		}
		e.full = s.StorageOf(st, e.hasDest).State == StorageFull
	}
	return e, nil
}

func (s *Service) storePolicy(orgID uint, gen uint64, e policyEntry) {
	s.polMu.Lock()
	defer s.polMu.Unlock()
	if s.polGen[orgID] != gen {
		return
	}
	s.policy[orgID] = e
	if e.hasDest {
		s.storeDest(orgID, e.dest)
	}
}

func (s *Service) Invalidate(orgID uint) {
	if s == nil {
		return
	}
	s.polMu.Lock()
	delete(s.policy, orgID)
	s.polGen[orgID]++
	s.polMu.Unlock()
	s.policyLoads.Forget(fmt.Sprint(orgID))
	s.destMu.Lock()
	delete(s.dests, orgID)
	s.destMu.Unlock()
}

func (s *Service) storeDest(orgID uint, e destEntry) {
	s.destMu.Lock()
	s.dests[orgID] = e
	s.destMu.Unlock()
}

func (s *Service) orgDestination(orgID uint) (prefix, bucket string, err error) {
	s.destMu.Lock()
	e, ok := s.dests[orgID]
	s.destMu.Unlock()
	if ok {
		ttl := s.cfg.PolicyTTL
		if e.err != nil {
			ttl = min(ttl, destFailTTL)
		}
		if time.Since(e.at) <= ttl {
			return e.prefix, e.bucket, e.err
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), destLookupTimeout)
	defer cancel()
	d, err := s.repo.GetDestination(ctx, orgID)
	e = destEntry{at: time.Now()}
	if err != nil {
		e.err = fmt.Errorf("organization destination unavailable: %w", err)
	} else {
		e.prefix, e.bucket = d.Prefix, d.Bucket
	}
	s.storeDest(orgID, e)
	return e.prefix, e.bucket, e.err
}

func (s *Service) ReserveResponse() (bytes int, ok bool) {
	want := int64(s.cfg.MaxResponseBytes)
	for {
		cur := s.budget.Load()
		if cur < want {
			s.metrics.BudgetOmitted.Add(1)
			return s.cfg.PreviewBytes, false
		}
		if s.budget.CompareAndSwap(cur, cur-want) {
			return s.cfg.MaxResponseBytes, true
		}
	}
}

func (s *Service) ReleaseResponse(n int64) {
	if n > 0 {
		s.budget.Add(n)
	}
}

func (s *Service) Enqueue(ev Event) bool {
	if !s.Available() {
		s.ReleaseResponse(ev.ReservedBytes)
		return false
	}
	select {
	case s.ch <- ev:
		s.metrics.Enqueued.Add(1)
		return true
	default:
		s.ReleaseResponse(ev.ReservedBytes)
		n := s.metrics.DroppedFull.Add(1)
		s.countDrop(ev.OrganizationID)
		if n == 1 || n%1000 == 0 {
			s.log.Warn().Int64("dropped_total", n).Uint("org", ev.OrganizationID).Msg("capture queue full; record dropped (counted)")
		}
		return false
	}
}

func (s *Service) countDrop(orgID uint) {
	s.dropMu.Lock()
	s.drops[orgID]++
	s.dropMu.Unlock()
}

func (s *Service) Start() {
	if !s.Available() || !s.started.CompareAndSwap(false, true) {
		return
	}
	go s.run()
	go s.watchStorage()
	s.log.Info().Int("queue", s.cfg.QueueSize).Int("max_response_bytes", s.cfg.MaxResponseBytes).Msg("capture writer started")
}

func (s *Service) Stop() {
	if !s.started.Load() {
		return
	}
	s.stopOnce.Do(func() { close(s.stop) })
	<-s.done
}

func (s *Service) run() {
	defer close(s.done)
	ticker := time.NewTicker(s.cfg.FlushInterval)
	defer ticker.Stop()
	sizeTicker := time.NewTicker(time.Minute)
	defer sizeTicker.Stop()
	s.checkOutboxSize()
	batch := make([]Event, 0, s.cfg.BatchRows)
	flush := func() {
		if len(batch) > 0 {
			s.writeBatch(batch)
			batch = batch[:0]
		}
		s.flushDrops()
	}
	for {
		select {
		case ev := <-s.ch:
			batch = append(batch, ev)
			if len(batch) >= s.cfg.BatchRows {
				flush()
			}
		case <-ticker.C:
			flush()
		case <-sizeTicker.C:
			s.checkOutboxSize()
		case <-s.stop:
			s.drain(&batch, flush)
			return
		}
	}
}

func (s *Service) drain(batch *[]Event, flush func()) {
	deadline := time.NewTimer(s.drainDeadline)
	defer deadline.Stop()
	idle := time.NewTimer(s.drainIdle)
	defer idle.Stop()
drain:
	for {
		select {
		case ev := <-s.ch:
			*batch = append(*batch, ev)
			if len(*batch) >= s.cfg.BatchRows {
				flush()
			}
			idle.Reset(s.drainIdle)
		case <-idle.C:
			break drain
		case <-deadline.C:
			s.dropQueued()
			break drain
		}
	}
	flush()
}

func (s *Service) dropQueued() {
	n := 0
	for {
		select {
		case ev := <-s.ch:
			s.ReleaseResponse(ev.ReservedBytes)
			s.metrics.DroppedShutdown.Add(1)
			s.countDrop(ev.OrganizationID)
			n++
		default:
			if n > 0 {
				s.log.Warn().Int("dropped", n).Msg("capture drain deadline reached; queued records dropped (counted)")
			}
			return
		}
	}
}

func (s *Service) checkOutboxSize() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	n, err := s.repo.OutboxBytes(ctx)
	if err != nil {
		return
	}
	s.outboxFull.Store(n > s.cfg.OutboxMaxBytes)
}

func (s *Service) writeBatch(events []Event) {
	built := make([]Built, 0, len(events))
	for _, ev := range events {
		b, err := s.build(ev)
		s.ReleaseResponse(ev.ReservedBytes)
		if err != nil {
			s.metrics.DroppedBuild.Add(1)
			s.countDrop(ev.OrganizationID)
			s.log.Warn().Err(err).Str("execution_id", ev.ExecutionID).Msg("capture record could not be built; dropped (counted)")
			continue
		}
		built = append(built, b)
	}
	if len(built) == 0 {
		return
	}
	if s.outboxFull.Load() {
		for _, b := range built {
			s.metrics.DroppedOutbox.Add(1)
			s.countDrop(b.OrganizationID)
		}
		s.log.Warn().Int("rows", len(built)).Msg("capture outbox over its byte bound; batch dropped (counted)")
		return
	}
	var err error
	for attempt := 0; attempt < 3; attempt++ {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err = s.repo.InsertOutbox(ctx, built)
		cancel()
		if err == nil {
			s.metrics.Staged.Add(int64(len(built)))
			return
		}
		if attempt < 2 {
			time.Sleep(time.Duration(attempt+1) * 100 * time.Millisecond)
		}
	}
	for _, b := range built {
		s.metrics.DroppedOutbox.Add(1)
		s.countDrop(b.OrganizationID)
	}
	s.log.Warn().Err(err).Int("rows", len(built)).Msg("capture outbox insert failed; batch dropped (counted)")
}

func (s *Service) build(ev Event) (Built, error) {
	prefix, bucket := "", ""
	if s.stores != nil {
		if ev.Decision.Destination == DestinationOrg {
			var err error
			if prefix, bucket, err = s.orgDestination(ev.OrganizationID); err != nil {
				s.metrics.DroppedDestination.Add(1)
				return Built{}, err
			}
		} else if p := s.stores.Platform(); p != nil {
			prefix, bucket = p.Prefix(), p.Bucket()
		}
	}
	return Build(ev, prefix, bucket)
}

func (s *Service) flushDrops() {
	s.dropMu.Lock()
	if len(s.drops) == 0 {
		s.dropMu.Unlock()
		return
	}
	drops := s.drops
	s.drops = map[uint]int64{}
	s.dropMu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.repo.AddDropped(ctx, drops); err != nil {
		s.log.Debug().Err(err).Msg("capture drop counters not persisted")
	}
}

func (s *Service) Settings(ctx context.Context, orgID uint) (Settings, bool, error) {
	if s.repo == nil {
		return Settings{}, false, errors.New("capture is not available on this deployment")
	}
	on := false
	if s.features != nil {
		var err error
		if on, err = s.features.FeatureEnabled(ctx, orgID, FeatureKey); err != nil {
			return Settings{}, false, err
		}
	}
	st, err := s.repo.GetSettings(ctx, orgID)
	if errors.Is(err, ErrNotFound) {
		return DefaultSettings(orgID), on, nil
	}
	return st, on, err
}

func (s *Service) UpdateSettings(ctx context.Context, st Settings) (Settings, error) {
	if s.repo == nil {
		return Settings{}, errors.New("capture is not available on this deployment")
	}
	if st.DefaultTags == nil {
		st.DefaultTags = []string{}
	}
	if err := st.Validate(); err != nil {
		return Settings{}, err
	}
	rules, err := st.Rules.Normalize()
	if err != nil {
		return Settings{}, err
	}
	st.Rules = rules
	out, err := s.repo.UpsertSettings(ctx, st)
	s.Invalidate(st.OrganizationID)
	return out, err
}

func destinationAAD(orgID uint) string { return fmt.Sprintf("org:%d:capture-destination", orgID) }

func (s *Service) Destination(ctx context.Context, orgID uint) (Destination, error) {
	if s.repo == nil {
		return Destination{}, ErrNotFound
	}
	return s.repo.GetDestination(ctx, orgID)
}

func (s *Service) SetDestination(ctx context.Context, d Destination) (Destination, error) {
	if s.repo == nil {
		return Destination{}, errors.New("capture is not available on this deployment")
	}
	existing, err := s.repo.GetDestination(ctx, d.OrganizationID)
	hasExisting := err == nil
	d.Bucket = strings.TrimSpace(d.Bucket)
	d.AccessKeyID = strings.TrimSpace(d.AccessKeyID)
	d.Prefix = strings.Trim(strings.TrimSpace(d.Prefix), "/")
	d.Endpoint = strings.TrimSpace(d.Endpoint)
	d.Region = strings.TrimSpace(d.Region)
	if d.Region == "" {
		d.Region = "us-east-1"
	}
	if d.AccessKeyID == "" && hasExisting {
		d.AccessKeyID = existing.AccessKeyID
	}
	if err := d.Validate(!hasExisting); err != nil {
		return Destination{}, err
	}
	if err := ValidateEndpoint(d.Endpoint, s.cfg.AllowPrivateEndpoints); err != nil {
		return Destination{}, err
	}
	if d.SecretAccessKey != "" {
		if s.cipher == nil {
			return Destination{}, errors.New("no at-rest cipher is configured (TOKEVO_CLAUDE_POOL_TOKEN_ENCRYPTION_KEY); destination secrets cannot be stored")
		}
		ct, keyID, err := s.cipher.Encrypt(d.SecretAccessKey, destinationAAD(d.OrganizationID))
		if err != nil {
			return Destination{}, err
		}
		d.SecretCiphertext, d.KeyID = ct, keyID
	} else {
		d.SecretCiphertext, d.KeyID = existing.SecretCiphertext, existing.KeyID
	}
	d.SecretAccessKey = ""
	d.VerifiedAt, d.LastError = nil, nil
	if err := s.repo.UpsertDestination(ctx, d); err != nil {
		return Destination{}, err
	}
	s.Invalidate(d.OrganizationID)
	return s.repo.GetDestination(ctx, d.OrganizationID)
}

func (s *Service) DeleteDestination(ctx context.Context, orgID uint) error {
	if s.repo == nil {
		return ErrNotFound
	}
	err := s.repo.DeleteDestination(ctx, orgID)
	s.Invalidate(orgID)
	return err
}

func (s *Service) Decrypted(d Destination) (Destination, error) {
	if s.cipher == nil {
		return d, errors.New("no at-rest cipher is configured")
	}
	secret, err := s.cipher.Decrypt(d.KeyID, d.SecretCiphertext, destinationAAD(d.OrganizationID))
	if err != nil {
		return d, fmt.Errorf("decrypt destination secret: %w", err)
	}
	d.SecretAccessKey = secret
	return d, nil
}

func (s *Service) VerifyDestination(ctx context.Context, orgID uint) (Destination, error) {
	d, err := s.repo.GetDestination(ctx, orgID)
	if err != nil {
		return Destination{}, err
	}
	probeErr := s.probe(ctx, d)
	now := time.Now().UTC()
	var lastErr *string
	var verified time.Time
	if probeErr != nil {
		s.log.Warn().Err(probeErr).Uint("org", orgID).Str("code", ProbeErrorCode(probeErr)).Msg("capture destination probe failed")
		probeErr = newProbeError(probeErr)
		msg := probeErr.Error()
		lastErr = &msg
	} else {
		verified = now
	}
	if err := s.repo.MarkDestinationVerified(ctx, orgID, verified, lastErr); err != nil {
		return Destination{}, err
	}
	out, err := s.repo.GetDestination(ctx, orgID)
	if err != nil {
		return Destination{}, err
	}
	if probeErr != nil {
		return out, probeErr
	}
	return out, nil
}

func (s *Service) probe(ctx context.Context, d Destination) error {
	if s.stores == nil {
		return probeStage{"setup", errors.New("object storage is not available")}
	}
	dd, err := s.Decrypted(d)
	if err != nil {
		return probeStage{"setup", err}
	}
	store, err := s.stores.ForDestination(ctx, dd)
	if err != nil {
		return probeStage{"setup", err}
	}
	key := joinKey(store.Prefix(), fmt.Sprintf("org=%d/_tokevo_probe_%d", d.OrganizationID, time.Now().UnixNano()))
	pctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := store.Put(pctx, key, []byte("tokevo capture probe"), "text/plain", ""); err != nil {
		return probeStage{"put", err}
	}
	if _, err := store.Get(pctx, key); err != nil {
		return probeStage{"get", err}
	}
	if err := store.Delete(pctx, key); err != nil {
		return probeStage{"delete", err}
	}
	return nil
}

type probeStage struct {
	stage string
	err   error
}

func (p probeStage) Error() string { return p.stage + ": " + p.err.Error() }
func (p probeStage) Unwrap() error { return p.err }

type ProbeError struct {
	Stage string
	Code  string
}

func (e *ProbeError) Error() string {
	return fmt.Sprintf("destination probe failed at %s (%s): check bucket, region, credentials and endpoint", e.Stage, e.Code)
}

func newProbeError(err error) error {
	stage := "setup"
	var ps probeStage
	if errors.As(err, &ps) {
		stage = ps.stage
	}
	return &ProbeError{Stage: stage, Code: ProbeErrorCode(err)}
}

var errorCodeShape = regexp.MustCompile(`^[A-Za-z0-9._\-]{1,64}$`)

func ProbeErrorCode(err error) string {
	var coded interface{ ErrorCode() string }
	switch {
	case errors.Is(err, ErrEndpointBlocked):
		return "endpoint_blocked"
	case errors.Is(err, ErrInvalid):
		return "invalid_destination"
	case errors.As(err, &coded) && errorCodeShape.MatchString(coded.ErrorCode()):
		return coded.ErrorCode()
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case strings.Contains(err.Error(), "decrypt destination secret"), strings.Contains(err.Error(), "no at-rest cipher"):
		return "secret_unavailable"
	}
	return "network"
}

func (s *Service) StoreFor(ctx context.Context, orgID uint, provider string) (ObjectStore, error) {
	if s.stores == nil {
		return nil, errors.New("object storage is not available")
	}
	if provider == DestinationOrg {
		d, err := s.repo.GetDestination(ctx, orgID)
		if err != nil {
			return nil, err
		}
		dd, err := s.Decrypted(d)
		if err != nil {
			return nil, err
		}
		return s.stores.ForDestination(ctx, dd)
	}
	p := s.stores.Platform()
	if p == nil {
		return nil, errors.New("the platform capture bucket is not configured")
	}
	return p, nil
}

func (s *Service) Stats(ctx context.Context, orgID uint) (Stats, error) {
	if s.repo == nil {
		return Stats{}, nil
	}
	return s.repo.Stats(ctx, orgID)
}

func (s *Service) RetryDeadLetters(ctx context.Context, orgID uint) (int64, error) {
	if s.repo == nil {
		return 0, nil
	}
	return s.repo.RetryDeadLetters(ctx, orgID)
}

func (s *Service) Repo() Repository { return s.repo }

func (s *Service) CipherAvailable() bool { return s != nil && s.cipher != nil }
